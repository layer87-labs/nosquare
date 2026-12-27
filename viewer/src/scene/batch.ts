import { BufferAttribute, BufferGeometry, DynamicDrawUsage } from 'three';
import type { P3, Solid } from '../contract.ts';
import type { Cover } from '../geometry/cover.ts';
import type { Mesh } from '../geometry/mesh.ts';
import type { Plane } from '../geometry/slice.ts';
import type { Entity } from '../model.ts';
import type { Lath } from '../state.ts';

export type Role =
  | 'wall' | 'slab' | 'floor' | 'ceiling' | 'roof' | 'stair' | 'element' | 'frame' | 'leaf-open' | 'leaf-closed' | 'glass' | 'node' | 'tube' | 'heated' | 'pattern' | 'void' | 'gutter' | 'shutter' | 'curtain'
  | 'ground' | 'beyond' | 'area' | 'barrier' | 'object' | 'trench' | 'coverage' | 'footprint' | 'found';

export type Box = [number, number, number, number, number, number];
/** Vertices in a block: 32 triangles. */
export const BLOCK = 96;

/** One drawable piece of an object. All parts share one vertex buffer; colour and visibility change per part. */
export interface Part {
  entity: Entity;
  role: Role;
  /** Colour token or hex colour. */
  color: string;
  /** Colour of the system, used when its layer is on. */
  layerColor?: string;
  /** Storeys it touches, as indices. */
  levels: number[];
  /** Construction state of this part; a planned ceiling layer differs from its room. */
  state: string;
  solids: Solid[];
  /** In front of the house a section shows of these bodies only what lies above this plane. */
  front?: { above: Plane; house: Cover[] };
  /** Drawn only when its neighbours are faded or hidden ('apart') a storey stands alone ('storey') or the building is cut ('cut') or only the structure is shown ('bones'), or as long as nothing is cut ('whole'), or while the wall has stepped back in front of the focused room ('front'), or as the ceiling of what is looked at from above ('lid'). */
  when?: 'apart' | 'storey' | 'cut' | 'bones' | 'whole' | 'front' | 'lid';
  /** Hangs on the roof: 'with' is drawn as long as the roof is there, 'without' in its place when it is not. */
  roof?: 'with' | 'without';
  /** Closes a roof only with the plan or only without it: a planned wall takes its place. */
  plan?: 'with' | 'without';
  /** Ground below a paved surface of the building: 'under' makes room for it, 'without' is the ground as it is when that surface is not drawn. */
  paved?: { by: Pick<Part, 'entity' | 'role' | 'color' | 'levels' | 'state' | 'outside'>; ground: 'under' | 'without' };
  /** A member whose faces lie in the surface of a roof: 'covered' leaves them to the roof as long as that is solid, 'whole' is the member without it. */
  flush?: { by: Pick<Part, 'entity' | 'role' | 'color' | 'levels' | 'state' | 'outside'>[]; as: 'covered' | 'whole' };
  /** Belongs to how a roof looks: 'on' is drawn only while things have their natural looks, 'off' in its place when not. */
  look?: 'on' | 'off';
  /** Colour in the views where things have not their natural looks. */
  bare?: string;
  /** Row and column of one planned solar panel. */
  panel?: string;
  /** The cross on a panel that loses much sun. */
  cross?: boolean;
  /** Rafters or battens below a field of solar panels, seen through it as long as it is selected. */
  below?: 'rafters' | Lath;
  line?: P3[];
  /** Storey index per point of the line. */
  lineLevels?: number[];
  /** Lies outside the house. */
  outside: boolean;
  vStart: number;
  vCount: number;
  eStart: number;
  eCount: number;
  /** min x, y, z, max x, y, z in metres, storeys not pulled apart. */
  box: Box;
  /** The same for every BLOCK vertices of a large part, so that a look at one place need not go through all of it. */
  blocks?: Box[];
  style: Style;
}

export interface Style {
  visible: boolean;
  /** Linear RGB 0..1 and opacity of the faces; opacity 0 leaves only the edges. */
  color: [number, number, number];
  alpha: number;
  edge: [number, number, number];
  edgeAlpha: number;
  /** Also drawn through everything in front of it. */
  highlight: boolean;
  /** Clicks prefer what lies behind it. */
  seeThrough: boolean;
}

/** Places on a patterned surface are kept in steps of so many mm, which reaches 130 m. */
export const LOOK_UNIT = 4;

export const HIDDEN: Style = { visible: false, color: [0, 0, 0], alpha: 0, edge: [0, 0, 0], edgeAlpha: 0, highlight: false, seeThrough: true };

export interface PartInput {
  entity: Entity;
  role: Role;
  color: string;
  layerColor?: string;
  mesh: Mesh;
  edges?: [P3, P3][];
  levels: number[];
  /** Storey index per vertex, for runs through several storeys. */
  vertexLevels?: number[];
  state?: string;
  solids?: Solid[];
  front?: Part['front'];
  line?: P3[];
  lineLevels?: number[];
  when?: Part['when'];
  roof?: Part['roof'];
  plan?: Part['plan'];
  paved?: Part['paved'];
  flush?: Part['flush'];
  look?: Part['look'];
  bare?: string;
  panel?: string;
  cross?: boolean;
  below?: Part['below'];
  outside?: boolean;
  dashed?: boolean;
  /** Place in a pattern of cells, two numbers per vertex: a fine line is drawn at every whole one when near enough. */
  cells?: number[];
}

/**
 * Merged geometry of a whole building. Parts are switched between the opaque, transparent and highlight pass by
 * rebuilding index lists, and recoloured in the vertex colours: three to six draw calls however large the building is.
 */
export class Batch {
  readonly parts: Part[] = [];
  readonly faces = new BufferGeometry();
  readonly edges = new BufferGeometry();
  readonly opaque = new BufferGeometry();
  readonly clear = new BufferGeometry();
  readonly ghost = new BufferGeometry();
  readonly lines = new BufferGeometry();
  readonly ghostLines = new BufferGeometry();
  /** Rafters below a selected field of panels: in their own colour, before everything else. */
  readonly through = new BufferGeometry();
  position!: Float32Array;
  level!: Float32Array;
  private shade!: Float32Array;
  private color!: Uint8Array;
  private edgeColor!: Uint8Array;

  constructor(inputs: PartInput[], readonly origin: P3) {
    let v = 0;
    let e = 0;
    for (const i of inputs) {
      v += i.mesh.position.length / 3;
      e += (i.edges?.length ?? 0) * 2;
    }
    const position = new Float32Array(v * 3);
    const normal = new Int8Array(v * 4);
    const level = new Float32Array(v);
    const shade = new Float32Array(v);
    const look = new Int16Array(v * 4);
    const linePosition = new Float32Array(e * 3);
    const lineLevel = new Float32Array(e);
    const outside = new Uint8Array(v);
    const cell = new Uint8Array(v * 2);
    const lineOutside = new Uint8Array(e);
    const dash = new Float32Array(e);
    let vAt = 0;
    let eAt = 0;
    const local = (p: ArrayLike<number>, i: number, out: Float32Array, at: number) => {
      for (let k = 0; k < 3; k++) out[at * 3 + k] = (p[i + k] - origin[k]) / 1000;
    };
    for (const input of inputs) {
      const { mesh, edges = [], levels, vertexLevels } = input;
      const count = mesh.position.length / 3;
      const part: Part = {
        entity: input.entity, role: input.role, color: input.color, layerColor: input.layerColor, levels, state: input.state ?? input.entity.status.state,
        solids: input.solids ?? [], front: input.front, line: input.line, lineLevels: input.lineLevels, when: input.when, outside: input.outside ?? false, vStart: vAt, vCount: count, eStart: eAt, eCount: edges.length * 2,
        roof: input.roof, plan: input.plan, paved: input.paved, flush: input.flush, look: input.look, bare: input.bare, panel: input.panel, cross: input.cross, below: input.below,
        box: [Infinity, Infinity, Infinity, -Infinity, -Infinity, -Infinity], style: HIDDEN,
      };
      for (let i = 0; i < count; i++, vAt++) {
        local(mesh.position, i * 3, position, vAt);
        for (let k = 0; k < 3; k++) {
          normal[vAt * 4 + k] = Math.round(mesh.normal[i * 3 + k] * 127);
          part.box[k] = Math.min(part.box[k], position[vAt * 3 + k]);
          part.box[k + 3] = Math.max(part.box[k + 3], position[vAt * 3 + k]);
        }
        level[vAt] = vertexLevels ? vertexLevels[i] : levels[0];
        shade[vAt] = mesh.shade[i];
        if (mesh.look && i * 3 < mesh.look.length) {
          for (let k = 0; k < 2; k++) look[vAt * 4 + k] = Math.max(-32767, Math.min(32767, Math.round(mesh.look[i * 3 + k] / LOOK_UNIT)));
          look[vAt * 4 + 2] = mesh.look[i * 3 + 2];
        }
        outside[vAt] = Number(part.outside);
        if (input.cells) cell.set([input.cells[i * 2], input.cells[i * 2 + 1]], vAt * 2);
      }
      for (const [a, b] of edges) {
        const run = Math.hypot(b[0] - a[0], b[1] - a[1], b[2] - a[2]) / 1000;
        for (const [p, d] of [[a, 0], [b, run]] as const) {
          local(p, 0, linePosition, eAt);
          lineLevel[eAt] = levels[0];
          lineOutside[eAt] = Number(part.outside);
          dash[eAt] = input.dashed ? d : -1;
          eAt++;
        }
      }
      if (!count) part.box = [0, 0, 0, 0, 0, 0];
      if (count > 6 * BLOCK) {
        part.blocks = [];
        for (let from = part.vStart; from < vAt; from += BLOCK) {
          const box: Box = [Infinity, Infinity, Infinity, -Infinity, -Infinity, -Infinity];
          for (let i = from * 3; i < Math.min(from + BLOCK, vAt) * 3; i++) {
            box[i % 3] = Math.min(box[i % 3], position[i]);
            box[(i % 3) + 3] = Math.max(box[(i % 3) + 3], position[i]);
          }
          part.blocks.push(box);
        }
      }
      this.parts.push(part);
    }
    this.position = position;
    this.level = level;
    this.shade = shade;
    this.color = new Uint8Array(v * 4);
    this.edgeColor = new Uint8Array(e * 4);
    this.faces.setAttribute('position', new BufferAttribute(position, 3));
    this.faces.setAttribute('normal', new BufferAttribute(normal, 4, true));
    this.faces.setAttribute('level', new BufferAttribute(level, 1));
    this.faces.setAttribute('look', new BufferAttribute(look, 4));
    this.faces.setAttribute('outside', new BufferAttribute(outside, 1));
    this.faces.setAttribute('cell', new BufferAttribute(cell, 2));
    this.faces.setAttribute('color', new BufferAttribute(this.color, 4, true).setUsage(DynamicDrawUsage));
    this.edges.setAttribute('position', new BufferAttribute(linePosition, 3));
    this.edges.setAttribute('level', new BufferAttribute(lineLevel, 1));
    this.edges.setAttribute('outside', new BufferAttribute(lineOutside, 1));
    this.edges.setAttribute('dash', new BufferAttribute(dash, 1));
    this.edges.setAttribute('color', new BufferAttribute(this.edgeColor, 4, true).setUsage(DynamicDrawUsage));
    for (const g of [this.opaque, this.clear, this.ghost, this.through]) for (const [k, a] of Object.entries(this.faces.attributes)) g.setAttribute(k, a);
    for (const g of [this.lines, this.ghostLines]) for (const [k, a] of Object.entries(this.edges.attributes)) g.setAttribute(k, a);
    // Full size from the start: disposing a geometry to grow its index would also delete the shared vertex buffers.
    for (const g of [this.opaque, this.clear, this.ghost]) g.setIndex(new BufferAttribute(new Uint32Array(v), 1).setUsage(DynamicDrawUsage));
    this.through.setIndex(new BufferAttribute(new Uint32Array(this.parts.reduce((n, p) => n + (p.below ? p.vCount : 0), 0)), 1).setUsage(DynamicDrawUsage));
    for (const g of [this.lines, this.ghostLines]) g.setIndex(new BufferAttribute(new Uint32Array(e), 1).setUsage(DynamicDrawUsage));
  }

  get triangles() {
    return this.position.length / 9;
  }

  apply(styleOf: (part: Part) => Style) {
    const lists = { opaque: [] as Part[], clear: [] as Part[], ghost: [] as Part[], through: [] as Part[], lines: [] as Part[], ghostLines: [] as Part[] };
    for (const part of this.parts) {
      const s = (part.style = styleOf(part));
      if (!s.visible) continue;
      if (s.alpha > 0) {
        (part.below ? lists.through : s.alpha >= 1 ? lists.opaque : lists.clear).push(part);
        if (s.highlight) lists.ghost.push(part);
        for (let i = part.vStart; i < part.vStart + part.vCount; i++) {
          for (let k = 0; k < 3; k++) this.color[i * 4 + k] = Math.min(255, Math.round(s.color[k] * this.shade[i] * 255));
          this.color[i * 4 + 3] = Math.round(s.alpha * 255);
        }
      }
      if (s.edgeAlpha > 0 && part.eCount) {
        lists.lines.push(part);
        if (s.highlight) lists.ghostLines.push(part);
        for (let i = part.eStart; i < part.eStart + part.eCount; i++) {
          for (let k = 0; k < 3; k++) this.edgeColor[i * 4 + k] = Math.round(s.edge[k] * 255);
          this.edgeColor[i * 4 + 3] = Math.round(s.edgeAlpha * 255);
        }
      }
    }
    // Glass last, so that what is behind it blends first.
    lists.clear.sort((a, b) => Number(a.role === 'glass') - Number(b.role === 'glass'));
    this.faces.attributes.color.needsUpdate = true;
    this.edges.attributes.color.needsUpdate = true;
    for (const key of ['opaque', 'clear', 'ghost', 'through'] as const) index(this[key], lists[key], 'vStart', 'vCount');
    for (const key of ['lines', 'ghostLines'] as const) index(this[key], lists[key], 'eStart', 'eCount');
  }

  dispose() {
    for (const g of [this.faces, this.edges, this.opaque, this.clear, this.ghost, this.through, this.lines, this.ghostLines]) g.dispose();
  }
}

/** Replaces the index list of a geometry. */
function index(geometry: BufferGeometry, parts: Part[], start: 'vStart' | 'eStart', count: 'vCount' | 'eCount') {
  const attribute = geometry.index!;
  const list = attribute.array as Uint32Array;
  let at = 0;
  for (const p of parts) for (let i = 0; i < p[count]; i++) list[at++] = p[start] + i;
  attribute.clearUpdateRanges();
  attribute.addUpdateRange(0, at);
  attribute.needsUpdate = true;
  geometry.setDrawRange(0, at);
}
