import type { Layer, Node, Opening, P3, Roof, Room, Slab, SolarField, Solid, Surface } from '../contract.ts';
import { featureEdges, objectEdges } from '../geometry/edges.ts';
import { add, boxSolid, clampSolid, cylinderSolid, dot, emptyMesh, type Mesh, piecesOf, placeSolids, pushPrism, pushRing, pushShaft, pushTriangle, ringNormal, scale, type Shaft, shaft, sub, triangulate, uncoveredSides, unit } from '../geometry/mesh.ts';
import { behind, BURIED, facesOf, linesOff, uncovered } from '../geometry/flush.ts';
import { openingParts } from '../geometry/opening.ts';
import { dashes, pushGutter, pushTube } from '../geometry/tube.ts';
import { foundShape, pieces } from './found.ts';
import { type Entity, inGarden, inRing, type Model } from '../model.ts';
import { above, type Cover, coverOf, heightOn, onRim, part as partGround, partLine, splits } from '../geometry/cover.ts';
import { bentRing, closedSides, groundAndStrip, groundBeside, groundEnds, outwards, runsOf, terrainAt } from '../ground.ts';
import { battensUnder } from '../battens.ts';
import { raftersUnder } from '../rafters.ts';
import { GUTTER, hangsOnRoof, RAIN_PIPE } from '../water.ts';
import type { PartInput, Role } from './batch.ts';
import { BELOW_FLOOR, Covered } from './covered.ts';
import { type FixturePart, fixtureParts } from './fixtures.ts';
import { wallOutline } from './front.ts';
import { bars, tree } from './garden.ts';
import { Eaves, roofParts } from './roofs.ts';
import { coveringColor, edgeLook, glazed, rafterDepth } from '../rooflook.ts';
import { UNDER } from './styles.ts';

/** Tops of cut walls are drawn darker, which makes a storey seen from above read like a plan. */
export const CUT_SHADE = 0.34;

/**
 * Lets a wall face overlap its neighbours by a hair. Pieces of different height meet along one line without sharing
 * vertices; without the overlap single pixels of the background shine through there.
 */
function overlap(q: [P3, P3, P3, P3]): [P3, P3, P3, P3] {
  const HAIR = 0.5;
  const [dx, dy] = [q[1][0] - q[0][0], q[1][1] - q[0][1]];
  const k = HAIR / (Math.hypot(dx, dy) || 1);
  const at = (p: P3, side: number, up: number): P3 => [p[0] + side * dx * k, p[1] + side * dy * k, p[2] + up * HAIR];
  return [at(q[0], -1, -1), at(q[1], 1, -1), at(q[2], 1, 1), at(q[3], -1, 1)];
}

const ringEdges = (ring: P3[]): [P3, P3][] => ring.map((p, i) => [p, ring[(i + 1) % ring.length]]);

/** Visible surface of a layered build-up: the first existing layer, else what was measured. */
export function finishColor(model: Model, surface: Surface, fallback: string): string {
  const layer = surface.layers.find((l) => (l.state ?? 'existing') === 'existing' && l.function !== 'insulation');
  return layer ? materialColor(model, layer.material, fallback) : fallback;
}

/** What a slab is made of, when its floor names it. */
export const slabMaterial = (model: Model, s: Slab): string | undefined => model.geo.rooms.find((r) => r.id === s.room)?.floor.layers.find((l) => l.function === 'structure')?.material;

/** What is only drawn in addition never keeps the building from opening. */
function attempt<T>(work: () => T): T | null {
  try {
    return work();
  } catch (error) {
    console.warn('left out of the 3D view:', error);
    return null;
  }
}

const slabColor = (model: Model, s: Slab): string => {
  const material = slabMaterial(model, s);
  return material ? materialColor(model, material, 'concrete') : 'concrete';
};

const CATEGORY_COLORS: Record<string, string> = { wood: 'wood', ceramic: 'tile', stone: 'tile', textile: 'carpet', concrete: 'concrete', glass: 'glass', metal: 'metal', masonry: 'brick', roof_tile: 'roof', gravel: 'gravel', planting: 'planting', photovoltaics: 'solar' };

export function materialColor(model: Model, material: string, fallback: string): string {
  const known = model.geo.materials[material];
  if (known?.registered) return CATEGORY_COLORS[known.category] ?? fallback;
  const m = material.toLowerCase();
  const table: [RegExp, string][] = [
    [/oak|wood|timber|parquet|spruce|pine|larch|board|beech|osb|laminate|cork/, 'wood'],
    [/tile|ceramic|porcelain|stone|slate|terrazzo|marble|granite/, 'tile'],
    [/carpet|textile|linoleum|vinyl|rubber/, 'carpet'],
    [/concrete|screed|cement/, 'concrete'],
    [/glass/, 'glass'],
    [/steel|metal|zinc|alumin/, 'metal'],
    [/clay|brick/, 'brick'],
  ];
  return table.find(([re]) => re.test(m))?.[1] ?? fallback;
}

/** Colour of something that carries: wood has that of its own kind from the materials file, all else a token. */
export function memberColor(model: Model, material: string, fallback: string): string {
  const known = model.geo.materials[material];
  return (known?.registered && known.category === 'wood' && known.color) || materialColor(model, material, fallback);
}

function shift(ring: P3[], dz: number): P3[] {
  return ring.map((p) => [p[0], p[1], p[2] + dz]);
}

/** Colour of a device as it looks in the room; the colour of its system is used when that layer is on. */
function deviceColor(type: string): string {
  if (/luminaire|spotlight/.test(type)) return 'lamp';
  if (/gutter|downpipe/.test(type)) return 'metal';
  if (/wc|basin|bathtub|shower|urinal|sink|radiator|socket|switch|push_button|outlet|blank_box|presence|access_point|diffuser|room_controller/.test(type)) return 'ceramic';
  return 'device';
}

/** Shapes of a node in the room by colour: discs for lamps, fixtures as they look, else its proxy box. */
export function nodeParts(n: Node): FixturePart[] {
  const [w = 80, d = 40, h = 80] = n.size;
  const forward = n.mount && n.mount !== 'wall' ? -d / 2 : 0;
  const low: P3 = [n.position[0] - n.direction[1] * forward, n.position[1] + n.direction[0] * forward, n.position[2] - h / 2];
  return fixtureParts(n.type, low, n.direction, [w, d, h], n.props) ?? [{ color: deviceColor(n.type), solids: nodeSolids(n) }];
}

function nodeSolids(n: Node): Solid[] {
  const [w = 80, d = 40, h = 80] = n.size;
  if (/gutter_(end|outlet)$/.test(n.type)) {
    // hangs below the rim of the gutter, which is its place
    if (w !== d) return [boxSolid([n.position[0] + (n.direction[1] * d) / 2, n.position[1] - (n.direction[0] * d) / 2, n.position[2] - h], n.direction, w, d, h)];
    return [cylinderSolid([n.position[0], n.position[1], n.position[2] - 70 - h], w / 2, h, 14)];
  }
  const round = /luminaire|spotlight|access_point|presence|smoke|detector/.test(n.type) && w === d;
  // Up to version 1.0 nothing said how a device is mounted; only round ones were taken by their middle.
  const forward = n.mount && n.mount !== 'wall' && !round && !/junction$/.test(n.type) ? -d / 2 : 0;
  const low: P3 = [n.position[0] - n.direction[1] * forward, n.position[1] + n.direction[0] * forward, n.position[2] - h / 2];
  if (round || (n.ground && w === d && /sprinkler|cistern|soakaway|downpipe|pump|rain_filter/.test(n.type))) return [cylinderSolid(n.ground ? [n.position[0], n.position[1], low[2]] : low, w / 2, h, 24)];
  if (/junction$/.test(n.type)) return [cylinderSolid(low, Math.min(w, 70) / 2, Math.min(h, 70), 12)];
  const back = (depth: number, up = 0): P3 => [low[0] - n.direction[1] * depth, low[1] + n.direction[0] * depth, low[2] + up];
  if (/storage|tank/.test(n.type) && w === d) return [cylinderSolid(back(d / 2), w / 2, h, 28)];
  return [boxSolid(low, n.direction, w, d, h)];
}

/**
 * Slabs in the file end at the walls of their room. What is missing under a wall that stands on no other wall is filled
 * here, so that a section shows one floor and not a row of plates.
 */
export function wallBases(model: Model): { wall: string; storey: string; solids: Solid[] }[] {
  const { geo } = model;
  if (geo.slabs.some((s) => s.solids.some((x) => x.role === 'under_wall'))) return []; // since 1.1 the file has them
  const heights = (solids: Solid[], side: 'bottom' | 'top') => solids.flatMap((s) => s[side].map((p) => p[2]));
  return geo.walls.flatMap((w) => {
    const slabs = geo.slabs.filter((s) => s.storey === w.storey && s.state !== 'planned' && w.faces.some((f) => f.room === s.room));
    if (!slabs.length || !w.solids.length) return [];
    const base = Math.min(...heights(w.solids, 'bottom'));
    const low = Math.min(...slabs.flatMap((s) => heights(s.solids, 'bottom')));
    if (low > base - 20) return [];
    const below = geo.walls.filter((x) => x.storey !== w.storey && x.solids.length && Math.min(...heights(x.solids, 'bottom')) < low && Math.max(...heights(x.solids, 'top')) > base - 60);
    const carried = (x: number, y: number) => below.some((b) => b.footprint.some((ring) => inRing(ring, x, y)));
    const solids = w.footprint
      .filter((ring) => {
        const c = [0, 1].map((k) => ring.reduce((n, p) => n + p[k], 0) / ring.length);
        return ![c, ...ring.map((p) => [c[0] + (p[0] - c[0]) * 0.9, c[1] + (p[1] - c[1]) * 0.9])].every((p) => carried(p[0], p[1]));
      })
      .map((ring): Solid => ({ role: 'body', bottom: ring.map((p): P3 => [p[0], p[1], low]), top: ring.map((p): P3 => [p[0], p[1], base]) }));
    return solids.length ? [{ wall: w.id, storey: w.storey, solids }] : [];
  });
}

/** What lies in a raised bed or a sandpit, and how far below the rim, mm. Above it, so that it is seen, when negative. */
const fillings: Record<string, { color: string; below: number }> = {
  'site:raised_bed': { color: 'planting', below: -60 }, 'site:sandbox': { color: 'sand', below: -4 }, 'site:compost': { color: 'dark_wood', below: -40 },
};
/** Colour of the ground of parking spaces that are kept for somebody. */
const reserved: Record<string, string> = { charging: 'road_green', accessible: 'road_blue', visitors: 'road_grey', delivery: 'road_grey' };

/** A line painted on the ground, a little above it. */
function paintedLine(p: P3, q: P3, width: number, up: number): P3[][] {
  const length = Math.hypot(q[0] - p[0], q[1] - p[1]);
  if (length < 1) return [];
  const [x, y] = [(-(q[1] - p[1]) / length) * (width / 2), ((q[0] - p[0]) / length) * (width / 2)];
  return [[[p[0] - x, p[1] - y, p[2] + up], [q[0] - x, q[1] - y, q[2] + up], [q[0] + x, q[1] + y, q[2] + up], [p[0] + x, p[1] + y, p[2] + up]]];
}
function filling(solids: Solid[], below: number): Solid[] {
  return solids.map((s) => {
    const c = [0, 1].map((k) => s.top.reduce((n, p) => n + p[k], 0) / s.top.length);
    const inner = s.top.map((p): P3 => {
      const reach = Math.hypot(p[0] - c[0], p[1] - c[1]);
      const k = Math.max(0.5, 1 - 130 / (reach || 1));
      return [c[0] + (p[0] - c[0]) * k, c[1] + (p[1] - c[1]) * k, p[2]];
    });
    return { role: 'body', bottom: inner, top: shift(inner, -below) };
  });
}

const shaftsOf = (p: Roof['planes'][number]): Shaft[] => (p.holes ?? []).map((h) => shaft(p.ring, h, p.thickness.value ?? 0));

/** A roof window seen through a slope below the roof: from the lower side of the roof on to the slope. */
function through(window: Shaft, facet: P3[]): Shaft[] {
  const n = unit(ringNormal(facet));
  const along = sub(window.bottom[0], window.top[0]);
  const steep = dot(n, unit(along));
  if (Math.abs(steep) < 0.9) return []; // another slope, or a level ceiling
  const bottom = window.bottom.map((p) => add(p, scale(unit(along), dot(sub(facet[0], p), n) / steep)));
  const gap = dot(sub(bottom[0], window.bottom[0]), unit(along));
  if (gap < -20 || gap > 1000 || !bottom.every((p) => inRing(facet, p[0], p[1]))) return [];
  return [{ top: window.bottom, bottom }];
}

/** A thin body between the jambs, just behind the outer face of the wall. */
function curtainSolid(curtain: P3[], inside: P3[], outside: P3[]): Solid {
  const [a, b, c, d] = curtain;
  const other = Math.hypot(a[0] - inside[0][0], a[1] - inside[0][1]) < Math.hypot(a[0] - outside[0][0], a[1] - outside[0][1]) ? outside[0] : inside[0];
  const deep = Math.hypot(other[0] - a[0], other[1] - a[1]) || 1;
  const back = (p: P3, by: number): P3 => [p[0] + ((other[0] - a[0]) / deep) * by, p[1] + ((other[1] - a[1]) / deep) * by, p[2]];
  const slab = (p: P3, q: P3) => [back(p, 10), back(q, 10), back(q, 30), back(p, 30)];
  const bottom = slab(a, b);
  const top = slab(d, c);
  const area = bottom.reduce((sum, p, i) => sum + p[0] * bottom[(i + 1) % 4][1] - bottom[(i + 1) % 4][0] * p[1], 0);
  return area < 0 ? { role: 'body', bottom: bottom.reverse(), top: top.reverse() } : { role: 'body', bottom, top };
}

/** Its outline and a few lines that tell slats from leaves; their number means nothing. */
function curtainLines([a, b, c, d]: P3[], kind: string): [P3, P3][] {
  const at = (p: P3, q: P3, t: number): P3 => [p[0] + (q[0] - p[0]) * t, p[1] + (q[1] - p[1]) * t, p[2] + (q[2] - p[2]) * t];
  const lines = ringEdges([a, b, c, d]);
  if (kind === 'roller' || kind === 'blind') for (let i = 1; i < 10; i++) lines.push([at(a, d, i / 10), at(b, c, i / 10)]);
  if (kind === 'hinged' || kind === 'sliding') lines.push([at(a, b, 0.5), at(d, c, 0.5)]);
  return lines;
}

export interface OverRoof { side: string; off: number }
/** Whether the drawn height of panels is in the length between two places: not where both are as far off the same side of a roof. */
export const drawnHeight = (a?: OverRoof, b?: OverRoof): boolean => (a && b ? a.side !== b.side || Math.abs(a.off - b.off) > 5 : !!(a || b));
/** On which side of the roof a place on a panel is, and how far off it, at right angles. */
export function heightOver(model: Model, field: SolarField, p: P3): OverRoof {
  const ring = model.geo.roofs.find((r) => r.id === field.roof)?.planes.find((x) => x.id === field.plane)?.ring;
  return { side: `${field.roof} ${field.plane}`, off: ring ? dot(sub(p, ring[0]), unit(ringNormal(ring))) : 0 };
}
/**
 * How far solar panels are drawn off their plane, at right angles to it, mm. geometry.json puts them there, but nobody
 * has entered it: the card says so.
 */
export function panelGap(model: Model, field: SolarField): number | null {
  const ring = model.geo.roofs.find((r) => r.id === field.roof)?.planes.find((x) => x.id === field.plane)?.ring;
  const corners = field.panels.flatMap((p) => p.solid.bottom);
  if (!ring || !corners.length) return null;
  const n = unit(ringNormal(ring));
  const mean = (points: P3[]) => points.reduce((sum, p) => sum + dot(p, n), 0) / points.length;
  return Math.abs(mean(corners) - mean(ring));
}
/** Width of a frame, and about the size of a cell, mm. */
const [FRAME, CELL] = [32, 182];

/** A panel where geometry.json has it, with a frame around its glass. */
function pushPanel(panel: Solid, frame: Mesh, glass: Mesh, cells: number[]) {
  const { top } = panel;
  pushPrism(frame, panel, { noTop: true });
  const [a, b, , d] = top;
  const [along, up] = [sub(b, a), sub(d, a)];
  const [wide, high] = [Math.hypot(...along), Math.hypot(...up)];
  const [u, v] = [Math.min(FRAME / wide, 0.2), Math.min(FRAME / high, 0.2)];
  const at = (s: number, t: number): P3 => add(a, add(scale(along, s), scale(up, t)));
  const inner = [at(u, v), at(1 - u, v), at(1 - u, 1 - v), at(u, 1 - v)];
  top.forEach((p, i) => pushRing(frame, [p, top[(i + 1) % 4], inner[(i + 1) % 4], inner[i]]));
  const from = glass.position.length;
  pushRing(glass, inner);
  const count = [wide, high].map((l) => Math.max(1, Math.round((l - 2 * FRAME) / CELL)));
  for (let i = from; i < glass.position.length; i += 3) {
    const p = sub([glass.position[i], glass.position[i + 1], glass.position[i + 2]], inner[0]);
    cells.push(Math.round(dot(p, unit(along)) / (wide * (1 - 2 * u))) * count[0], Math.round(dot(p, unit(up)) / (high * (1 - 2 * v))) * count[1]);
  }
}

/** Two thin strips from corner to corner on the upper side of a panel. */
export function crossOn(panel: Solid): Solid[] {
  const [wide, high] = [70, 12]; // mm
  const [a, b, c, d] = panel.top;
  return [[a, c, b], [b, d, c]].map(([from, to, beside]) => {
    const along = [0, 1, 2].map((k) => to[k] - from[k]);
    const length = Math.hypot(...along) || 1;
    // at right angles to the diagonal, within the panel
    const side = [0, 1, 2].map((k) => beside[k] - from[k]);
    const share = (side[0] * along[0] + side[1] * along[1] + side[2] * along[2]) / length ** 2;
    const out = side.map((v, k) => v - along[k] * share);
    const n = Math.hypot(...out) || 1;
    const inset = (wide * 1.2) / length;
    const at = (t: number, s: number, up: number): P3 => [0, 1, 2].map((k) => from[k] + along[k] * t + (out[k] / n) * s * (wide / 2) + (k === 2 ? up : 0)) as P3;
    const ring = (up: number) => [at(inset, -1, up), at(1 - inset, -1, up), at(1 - inset, 1, up), at(inset, 1, up)];
    return { role: 'body', bottom: ring(1), top: ring(high) };
  });
}

/** Carries something: a beam, a joist, a column. */
export function isMember(model: Model, x: { type: string }): boolean {
  return model.geo.types[x.type]?.group === 'structure' || /beam|joist|column/.test(x.type.split(':')[1] ?? '');
}

/** Colour of the cut face of a member: what it is made of, if somebody recorded it. Everything else has none of its own. */
export function cutColor(model: Model, entity: Entity): string | null {
  const material = entity.kind === 'element' && isMember(model, entity.data) ? entity.data.props['core.material'] : undefined;
  return typeof material === 'string' ? memberColor(model, material, '') : null;
}

/** Turns the building into drawable parts. Pure: no renderer, so tests can look at the result. */
export function buildParts(model: Model): PartInput[] {
  const { geo } = model;
  const parts: PartInput[] = [];
  const level = (id: string | null) => (id === null ? 0 : (model.order.get(id) ?? 0));
  const dashedOf = (e: Entity) => e.status.state === 'removed' || (!model.isFurniture(e) && (!e.status.determined || (e.status.state === 'planned' && e.kind !== 'solar' && e.kind !== 'roof')));
  const entity = (id: string) => model.entities.get(id)!;
  const covered = new Covered(geo);

  const solidsPart = (e: Entity, role: Role, color: string, solids: (Solid & { shafts?: Shaft[] })[], levels: number[], extra: Partial<PartInput> = {}, underside?: string) => {
    const mesh = emptyMesh();
    const side = solids.length > 1 ? uncoveredSides(solids) : undefined;
    const holes = (s: { shafts?: Shaft[] }, end: 'top' | 'bottom') => (s.shafts ?? []).map((x) => x[end]);
    for (const s of solids) {
      pushPrism(mesh, s, { side, noBottom: !!underside, noTop: !!s.shafts });
      if (s.shafts) pushRing(mesh, s.top, 1, false, holes(s, 'top'));
    }
    const edges = [...objectEdges(solids), ...solids.flatMap((s) => holes(s, 'top').flatMap(ringEdges))];
    parts.push({ entity: e, role, color, mesh, edges, levels, solids: solids.flatMap((s) => (s.shafts ? piecesOf(s, s.shafts) : [s])), dashed: dashedOf(e), ...extra });
    if (!underside) return;
    const below = emptyMesh();
    for (const s of solids) {
      pushRing(below, s.bottom, 1, true, holes(s, 'bottom'));
      for (const x of s.shafts ?? []) pushShaft(below, x);
    }
    parts.push({ entity: e, role, color: underside, mesh: below, edges: [], levels, dashed: false, ...extra });
  };

  /**
   * A member that ends in the surface of a roof, such as a rafter at the verge: two faces in one plane flicker. As long as
   * the roof is solid it is drawn without them and ends a little behind them, and without outlines just below its surface,
   * else whole. False when it touches none.
   */
  const flushPart = (e: Entity, color: string, solids: Solid[], levels: number[]): boolean => {
    const covering = new Set<ReturnType<typeof facesOf>[number]>();
    const all = slopes.flatMap((s) => s.faces);
    const pieces = storeyPieces(solids, levels).map(([l, piece]) => {
      const mesh = emptyMesh();
      const open = piece.length > 1 ? uncoveredSides(piece) : (_: number, q: [P3, P3, P3, P3]) => [q];
      const face = (ring: P3[]) => {
        const rest = ring.length > 4 ? triangulate(ring).map((t) => t.map((i) => ring[i])).flatMap((t) => uncovered(t, all, covering) ?? [t]) : (uncovered(ring, all, covering) ?? [ring]);
        for (const r of rest) pushRing(mesh, r);
      };
      for (const s of piece) {
        face([...s.bottom].reverse());
        face(s.top);
        s.bottom.forEach((a, i) => {
          const j = (i + 1) % s.bottom.length;
          for (const q of open(i, [a, s.bottom[j], s.top[j], s.top[i]])) face(q);
        });
      }
      return { l, piece, mesh };
    });
    const hiding = new Set(covering);
    const shown = pieces.map(({ piece }) => objectEdges(piece).flatMap((x) => linesOff(x, all, BURIED, hiding)));
    if (!hiding.size) return false;
    const by = slopes.filter((s) => s.faces.some((f) => hiding.has(f))).map((s) => s.by);
    for (const [k, { l, piece, mesh }] of pieces.entries()) {
      solidsPart(e, 'element', color, piece, [l], { flush: { by, as: 'whole' } });
      for (let i = 0; i < mesh.position.length; i += 3) mesh.position.splice(i, 3, ...behind([mesh.position[i], mesh.position[i + 1], mesh.position[i + 2]], covering));
      parts.push({ entity: e, role: 'element', color, mesh, edges: shown[k].flatMap((x) => linesOff(x, covering)).map(([a, b]): [P3, P3] => [behind(a, covering), behind(b, covering)]), levels: [l], solids: piece, dashed: dashedOf(e), flush: { by, as: 'covered' } });
    }
    return true;
  };

  /** What passes several storeys is cut at their floors, so that each storey shows its own piece. */
  const storeyPieces = (solids: Solid[], levels: number[]): [number, Solid[]][] => {
    // Where a storey without a height would begin nobody knows: its piece stays with the storey below.
    const sorted = [...levels].sort((a, b) => a - b).filter((l, i) => i === 0 || model.floorOf(l) !== null);
    return sorted
      .map((l, i): [number, Solid[]] => {
        const low = i === 0 ? -Infinity : model.floorOf(l)!;
        const high = i === sorted.length - 1 ? Infinity : model.floorAbove(l);
        return [l, sorted.length === 1 ? solids : solids.map((s) => clampSolid(s, low, high)).filter((s) => s !== null)];
      })
      .filter(([, piece]) => piece.length > 0);
  };

  // Edges of all walls are found together, so corners, junctions and storeys show no seams.
  const wallEdges = featureEdges(geo.walls.flatMap((w, owner) => w.solids.map((solid) => ({ owner, group: level(w.storey), solid }))));
  const openingsOf = new Map<string, Opening[]>();
  for (const o of geo.openings) for (const w of o.walls ?? [o.wall]) openingsOf.set(w, [...(openingsOf.get(w) ?? []), o]);
  for (const storey of geo.storeys) {
    const open = uncoveredSides(geo.walls.filter((w) => w.storey === storey.id).flatMap((w) => w.solids));
    const under = ([a, b, c, d]: [P3, P3, P3, P3]): [P3, P3, P3, P3] => [a, b, covered.lowered(storey.id, c), covered.lowered(storey.id, d)];
    geo.walls.forEach((w, i) => {
      if (w.storey !== storey.id) return;
      const e = entity(w.id);
      const look = geo.types[w.type]?.appearance ?? (/glass|curtain/.test(w.type) ? 'glass' : /railing/.test(w.type) ? 'bars' : 'opaque');
      const kind = look === 'glass' ? 'glass' : 'wall';
      const color = kind === 'glass' ? 'glass' : look === 'bars' ? 'metal' : w.external ? 'facade' : 'wall';
      const base = { entity: e, role: kind as Role, color, levels: [level(w.storey)], dashed: dashedOf(e) };
      const mesh = emptyMesh();
      const inner = emptyMesh();
      const own = uncoveredSides(w.solids);
      for (const s of w.solids) {
        pushPrism(mesh, s, { side: (k, q) => open(k, q).map(under).map(overlap), noTop: true });
        pushRing(mesh, covered.top(w.storey, s.top) ? shift(s.top, -BELOW_FLOOR) : s.top, s.role === 'below_opening' ? 1 : CUT_SHADE);
        // Faces towards other walls: needed only when the neighbour is faded or hidden.
        s.bottom.forEach((a, k) => {
          const j = (k + 1) % s.bottom.length;
          const quad: [P3, P3, P3, P3] = [a, s.bottom[j], s.top[j], s.top[k]];
          if (open(k, quad)[0] === quad) return;
          const free = open(k, quad).reduce((n, q) => n + q[3][2] - q[0][2], 0);
          const mine = own(k, quad);
          if (mine.reduce((n, q) => n + q[3][2] - q[0][2], 0) - free < 1) return;
          for (const [p, q, r, t] of mine) {
            pushTriangle(inner, p, q, r);
            pushTriangle(inner, p, r, t);
          }
        });
      }
      const lines = covered.split(w.storey, wallEdges.get(i)?.plain ?? []);
      parts.push({ ...base, mesh, edges: lines.open, solids: w.solids });
      if (lines.under.length) parts.push({ ...base, mesh: emptyMesh(), edges: lines.under, when: 'storey' });
      if (inner.position.length) parts.push({ ...base, mesh: inner, when: 'apart' });
      const joint = wallEdges.get(i)?.joint;
      if (joint) parts.push({ ...base, mesh: emptyMesh(), edges: joint, when: 'storey' });
      if (w.faces.some((f) => f.room)) parts.push({ ...base, mesh: emptyMesh(), edges: wallOutline(w.solids, openingsOf.get(w.id) ?? []), when: 'front' });
    });
  }

  for (const o of geo.openings) {
    const e = entity(o.id);
    const p = openingParts(o);
    const at = (o.storeys ?? [o.storey]).map(level);
    const door = /door/.test(o.type);
    const perStorey = (role: Role, color: string, solids: Solid[], extra: Partial<PartInput> = {}) => {
      for (const [l, piece] of storeyPieces(solids, at)) solidsPart(e, role, color, piece, [l], extra);
    };
    perStorey('frame', 'frame', p.frame);
    perStorey('leaf-open', 'leaf', p.leafOpen);
    perStorey('leaf-closed', 'leaf', p.leafClosed);
    perStorey('leaf-open', 'glass', p.paneOpen);
    perStorey('leaf-closed', 'glass', p.paneClosed);
    perStorey('glass', 'glass', p.glass, { edges: [] });
    if (o.shutter) {
      const { curtain, box_solid, kind, state } = o.shutter;
      const extra = { state, dashed: state === 'planned' };
      if (box_solid) perStorey('shutter', 'shutter', [box_solid], extra);
      if (curtain) {
        const solid = curtainSolid(curtain, o.quad_inside, o.quad_outside);
        perStorey('curtain', 'shutter', [solid], { ...extra, edges: curtainLines(curtain, kind) });
      }
    }
    if (!p.frame.length && !door) {
      // A passage has no body: a thin threshold makes it selectable.
      const mesh = emptyMesh();
      const [a, b] = o.quad_inside;
      const [c, d] = o.quad_outside;
      const ring = [a, b, d, c].map((q): P3 => [q[0], q[1], q[2] + 2]);
      const flip = (b[0] - a[0]) * (c[1] - a[1]) - (b[1] - a[1]) * (c[0] - a[0]) < 0;
      pushRing(mesh, ring, 1, flip);
      parts.push({ entity: e, role: 'floor', color: 'threshold', mesh, levels: [level(o.storey)] });
    } else if (o.quad_inside[0][2] - (model.storey(o.storey)?.elevation.value ?? 0) < 30) {
      const mesh = emptyMesh();
      const [a, b] = o.quad_inside;
      const [c, d] = o.quad_outside;
      const flip = (b[0] - a[0]) * (c[1] - a[1]) - (b[1] - a[1]) * (c[0] - a[0]) < 0;
      pushRing(mesh, [a, b, d, c].map((q): P3 => [q[0], q[1], q[2] + 2]), 1, flip);
      parts.push({ entity: e, role: 'floor', color: 'threshold', mesh, levels: [level(o.storey)] });
    }
  }

  const paved: { by: NonNullable<PartInput['paved']>['by']; cover: Cover }[] = [];
  for (const r of geo.rooms) roomParts(r);
  function roomParts(r: Room) {
    const e = entity(r.id);
    const at = [level(r.storey)];
    if (r.floor.facets.length) {
      const mesh = emptyMesh();
      for (const f of r.floor.facets) pushRing(mesh, f);
      const floor = { entity: e, role: 'floor' as const, color: finishColor(model, r.floor, 'floor'), levels: at, state: r.state === 'planned' ? 'planned' : r.floor.state };
      parts.push({ ...floor, mesh });
      if (geo.site && geo.types[r.type]?.outdoor) paved.push({ by: { ...floor, outside: false }, cover: coverOf(r.floor.facets) });
    }
    if (!r.ceiling.facets.length) return;
    // The room looks out through its roof windows; the shaft is drawn with the roof, as far as that is thick.
    const windows = geo.roofs.flatMap((x) => x.planes).flatMap((p) => (p.holes?.length ? shaftsOf(p) : []));
    const seen = (facet: P3[]): Shaft[] => (windows.length ? windows.flatMap((x) => through(x, facet)) : []);
    const ceiling = (dz: number, state: string, color: string) => {
      const mesh = emptyMesh();
      for (const f of r.ceiling.facets) {
        const open = seen(shift(f, dz - 3)); // clear of the slab above
        pushRing(mesh, shift(f, dz - 3), 1, true, open.map((x) => x.bottom));
        for (const x of open) pushShaft(mesh, x);
      }
      parts.push({ entity: e, role: 'ceiling', color, mesh, edges: state === 'planned' ? r.ceiling.facets.flatMap((f) => ringEdges(shift(f, dz))) : [], levels: at, state, dashed: state === 'planned' });
    };
    ceiling(0, r.state === 'planned' ? 'planned' : r.ceiling.state, finishColor(model, r.ceiling, 'ceiling'));
    const hung: Layer[] = r.ceiling.layers.filter((l) => (l.drop?.value ?? 0) > 0);
    for (const l of hung) ceiling(-l.drop!.value!, l.state ?? 'existing', 'ceiling');
    // Seen from above, for who wants to see the ceiling of a storey shown alone. Where stairs go up, the slab has the hole that the ceiling does not know of.
    if (geo.stairs.some((s) => s.from === r.storey && s.solids.some((x) => inRing(r.polygon, x.top[0][0], x.top[0][1])))) return;
    const lid = emptyMesh();
    for (const f of r.ceiling.facets) pushRing(lid, shift(f, 2), 1, false, seen(shift(f, 2)).map((x) => x.bottom));
    parts.push({ entity: e, role: 'ceiling', color: finishColor(model, r.ceiling, 'ceiling'), mesh: lid, edges: r.ceiling.facets.flatMap((f) => ringEdges(shift(f, 2))), levels: at, state: r.state === 'planned' ? 'planned' : r.ceiling.state, when: 'lid' });
  }

  /** Does the storey below reach under this piece? */
  const carried = (storey: string, x: Solid) => {
    const below = geo.storeys[level(storey) - 1];
    const c = [0, 1].map((k) => x.bottom.reduce((n, p) => n + p[k], 0) / x.bottom.length);
    return !!below && [below.outline, ...(below.outline_parts ?? [])].some((ring) => ring && inRing(ring, c[0], c[1]));
  };
  for (const s of geo.slabs) {
    const e = entity(s.id);
    const mesh = emptyMesh();
    // The floor of the room is the top of the slab; drawing both would flicker.
    const finished = (geo.rooms.find((r) => r.id === s.room)?.floor.facets.length ?? 0) > 0;
    const plates = s.solids.filter((x) => x.role !== 'under_wall');
    const onWall = emptyMesh();
    for (const x of plates) {
      const side = (_: number, q: [P3, P3, P3, P3]) => {
        if (!covered.onWall(s.storey, q[0], q[1], q[2][2])) return [q];
        pushTriangle(onWall, q[0], q[1], q[2]);
        pushTriangle(onWall, q[0], q[2], q[3]);
        return [];
      };
      pushPrism(mesh, x, { noTop: finished, side });
    }
    const top = Math.max(...plates.flatMap((x) => x.top.map((p) => p[2])));
    const base = { entity: e, role: 'slab' as Role, color: 'concrete', levels: [level(s.storey)], dashed: dashedOf(e) };
    const inFace = ([a, b]: [P3, P3]) => (a[2] + b[2]) / 2 < top - 1 && covered.onWall(s.storey, a, b, top);
    const lines = objectEdges(plates);
    parts.push({ ...base, mesh, edges: lines.filter((l) => !inFace(l)), solids: plates });
    if (onWall.position.length) parts.push({ ...base, mesh: onWall, edges: lines.filter(inFace), when: 'storey' });
    const bones = s.solids.filter((x) => x.role !== 'build_up');
    solidsPart(e, 'slab', 'concrete', bones, [level(s.storey)], { when: 'bones' });
    // The same slab as the ceiling of the storey below it, in the colour of what somebody recorded it is made of.
    // Below a wall it goes up to the floor as well: that wall is not there to fill the gap.
    const over = s.solids.filter((x) => carried(s.storey, x)).map((x) => (x.role === 'under_wall' ? { ...x, top: x.top.map((p): P3 => [p[0], p[1], Math.max(p[2], top)]) } : x));
    if (over.length) solidsPart(e, 'slab', slabColor(model, s), over, [level(s.storey) - 1], { when: 'lid' });
    const hidden = s.solids.filter((x) => x.role === 'under_wall');
    if (!hidden.length) continue;
    // Those over a storey below show only in a section, those on the ground also from outside.
    for (const [solids, when] of [[hidden.filter((x) => carried(s.storey, x)), 'cut'], [hidden.filter((x) => !carried(s.storey, x)), undefined]] as const) {
      if (!solids.length) continue;
      const below = emptyMesh();
      for (const x of solids) pushPrism(below, x);
      parts.push({ entity: e, role: 'slab', color: 'concrete', mesh: below, levels: [level(s.storey)], solids, when });
    }
  }

  // The slab of a room that is only planned is planned too.
  for (const x of parts) if (x.entity.kind === 'slab' && model.entities.get(x.entity.data.room)?.status.state === 'planned') x.state = 'planned';

  for (const f of wallBases(model)) {
    const mesh = emptyMesh();
    for (const s of f.solids) pushPrism(mesh, s);
    parts.push({ entity: entity(f.wall), role: 'slab', color: 'concrete', mesh, levels: [level(f.storey)], solids: f.solids, when: 'cut' });
  }

  const slopes: { by: NonNullable<PartInput['flush']>['by'][number]; faces: ReturnType<typeof facesOf> }[] = [];
  const eaves = new Eaves(model);
  /** A roof with its tiles, boards and edges. Should they fail, the roof is there without them. */
  const dressed = (r: Roof, e: Entity, plan: boolean): ReturnType<typeof roofParts> | null => {
    try {
      return roofParts({ model, eaves, roof: r, entity: e, levels: [level(e.storey)], dashed: dashedOf(e), plan });
    } catch (error) {
      console.error(`The look of roof ${r.id} is left out:`, error);
      return null;
    }
  };
  const newRafters = geo.elements.some((x) => x.state === 'planned' && /rafter/.test(x.type));
  for (const r of geo.roofs) {
    const e = entity(r.id);
    const glass = glazed(r);
    const byColor = new Map<string, (Solid & { shafts?: Shaft[] })[]>();
    for (const p of r.planes.filter((p) => p.ring.length === p.underside.length)) {
      const color = glass ? (p.material && geo.materials[p.material]?.registered ? materialColor(model, p.material, 'glass') : 'glass') : coveringColor(model, r, p);
      byColor.set(color, [...(byColor.get(color) ?? []), { role: 'body', bottom: p.underside, top: p.ring, ...(p.holes?.length && !glass ? { shafts: shaftsOf(p) } : {}) }]);
    }
    const look = glass ? null : dressed(r, e, false);
    // Planned rafters change how deep the boards reach and are seen below open eaves: one look with the plan and one without.
    const planned = look && newRafters && r.planes.some((p) => p.ring.some((_, k) => edgeLook(r, p, k).below === 'open') || rafterDepth(model, r, p, true) !== rafterDepth(model, r, p, false)) ? dressed(r, e, true) : null;
    if (!glass) for (const [color, solids] of byColor) {
      const below = look?.below.get(color); // rafters that can be seen keep their faces but for those in the ceiling
      const faces = below ? below.flatMap((ring) => facesOf({ role: 'body', bottom: ring, top: ring })) : solids.flatMap((s) => facesOf(s, s.shafts, uncoveredSides(solids)));
      slopes.push({ by: { entity: e, role: 'roof', color, levels: [level(e.storey)], state: r.state, outside: false }, faces });
    }
    if (look && planned) for (const [plan, x] of [['without', look], ['with', planned]] as const) parts.push(...x.parts.map((p) => ({ ...p, plan })));
    else if (look) parts.push(...look.parts);
    else for (const [color, solids] of byColor) solidsPart(e, 'roof', color, solids, [level(e.storey)], {}, glass ? undefined : 'ceiling'); // plaster seen from below
    if (r.cheeks?.length) solidsPart(e, 'roof', 'facade', r.cheeks, [level(e.storey)], r.cheeks_planned && { plan: 'without' });
    if (r.cheeks_planned?.length) solidsPart(e, 'roof', 'facade', r.cheeks_planned, [level(e.storey)], { plan: 'with' });
  }

  for (const f of geo.solar ?? []) {
    const e = entity(f.id);
    const common = { entity: e, role: 'element' as const, levels: [level(e.storey)] };
    const [frame, glass]: [Mesh, Mesh] = [emptyMesh(), emptyMesh()];
    const cells: number[] = [];
    const single = f.state === 'planned'; // one by one, so that those in the shade can be told apart
    for (const p of f.panels) {
      const [own, place] = single ? [emptyMesh(), [] as number[]] : [glass, cells];
      const { solid } = p;
      pushPanel(solid, frame, own, place);
      if (single) {
        const panel = `${p.row},${p.column}`;
        parts.push({ ...common, color: 'solar', mesh: own, cells: place, solids: [solid], panel });
        const cross = emptyMesh();
        const out = ringNormal(solid.top);
        for (const s of crossOn(solid)) pushRing(cross, s.top, 1, dot(ringNormal(s.top), out) < 0); // too thin for sides
        parts.push({ ...common, color: 'solar', mesh: cross, solids: [], panel, cross: true });
      }
    }
    const rafters = attempt(() => raftersUnder(model, f));
    const laths = rafters && attempt(() => battensUnder(model, f, rafters));
    const below = { rafters: rafters?.under.flatMap((r) => r.solids), counter: laths?.counter?.solids, battens: laths?.battens?.solids };
    for (const kind of ['rafters', 'counter', 'battens'] as const) { // the outer ones are drawn over the others
      if (!below[kind]?.length) continue;
      const mesh = emptyMesh();
      for (const s of below[kind]) pushPrism(mesh, s);
      parts.push({ ...common, color: UNDER[kind], mesh, solids: [], below: kind });
    }
    if (!single) parts.push({ ...common, color: 'solar', mesh: glass, cells, solids: f.panels.map((p) => p.solid) });
    parts.push({ ...common, color: 'solar_frame', mesh: frame, edges: f.panels.flatMap((p) => ringEdges(p.solid.top)), dashed: dashedOf(e) });
  }

  for (const s of geo.stairs) solidsPart(entity(s.id), 'stair', 'stair', s.solids, [level(s.from)]);

  for (const x of geo.elements) {
    const e = entity(x.id);
    const [w = 300, d = 300, h = 300] = x.size;
    const solids = x.solids.length ? x.solids : [boxSolid(x.position, x.direction, w, d, h)];
    const levels = (x.storeys.length ? x.storeys : [x.storey]).map(level);
    const free = x.object === undefined ? undefined : geo.objects[x.object];
    if (free) {
      for (const p of free.parts) solidsPart(e, p.color === 'glass' ? 'glass' : 'element', p.color, placeSolids(p.solids, x.position, x.direction), levels);
      continue;
    }
    const shape = fixtureParts(x.type, x.position, x.direction, [w, d, h]);
    if (shape) {
      for (const p of shape) solidsPart(e, 'element', p.color, p.solids, levels);
      continue;
    }
    const kind = x.type.split(':')[1] ?? '';
    const hollow = /void/.test(kind);
    const color = hollow ? 'void' : /boxed/.test(kind) ? 'wall' : isMember(model, x) ? memberColor(model, String(x.props['core.material'] ?? (/ring|lintel|upstand/.test(kind) ? 'concrete' : 'timber')), 'wood') : /chimney/.test(kind) ? 'brick' : /window|skylight/.test(kind) ? 'glass' : /lift/.test(kind) ? 'metal' : geo.types[x.type]?.appearance === 'glass' ? 'glass' : typeof x.props['core.material'] === 'string' ? materialColor(model, x.props['core.material'], 'element') : 'element';
    if (isMember(model, x) && flushPart(e, color, solids, levels)) continue;
    for (const [l, piece] of storeyPieces(solids, levels)) solidsPart(e, hollow ? 'void' : color === 'glass' ? 'glass' : 'element', color, piece, [l]);
  }

  const hanging = hangsOnRoof(model);
  const roofed = (id: string): Pick<PartInput, 'roof'> => (hanging.whole.has(id) ? { roof: 'with' } : {});
  const systemColor = (type: string) => geo.types[type]?.color ?? 'system';
  for (const system of geo.systems) {
    const color = systemColor(system.type);
    for (const n of system.nodes) {
      const e = entity(n.id);
      const at = [level(n.storey)];
      if (n.surface) {
        const mesh = emptyMesh();
        const up = n.surface.on === 'ceiling' ? -4 : 4;
        pushRing(mesh, shift(n.surface.polygon, up), 1, up < 0);
        parts.push({ entity: e, role: 'heated', color, mesh, edges: ringEdges(shift(n.surface.polygon, up)), levels: at, dashed: true });
        if (n.surface.pattern) {
          const tube = emptyMesh();
          pushTube(tube, shift(n.surface.pattern, up * 3), [18], 5);
          parts.push({ entity: e, role: 'pattern', color, mesh: tube, levels: at });
        }
        continue;
      }
      for (const p of nodeParts(n)) solidsPart(e, 'node', p.color, p.solids, at, { layerColor: color, outside: !!n.ground, ...roofed(n.id) });
      if (n.ground && /intercom$/.test(n.type) && n.mounting_height - n.size[2]! / 2 > 100) {
        // Stands free: a post carries it.
        const foot: P3 = [n.position[0], n.position[1], n.ground.terrain];
        solidsPart(e, 'node', 'metal', [boxSolid(foot, n.direction, 70, 70, n.position[2] - n.size[2]! / 2 - n.ground.terrain, true)], at, { layerColor: color, outside: true, edges: [] });
      }
      if (n.coverage && geo.site) {
        const ring = n.coverage.map((p): P3 => [p[0], p[1], (terrainAt(geo.site!, p) ?? n.ground?.terrain ?? n.position[2]) + 40]);
        parts.push({ entity: e, role: 'coverage', color, mesh: emptyMesh(), edges: ringEdges(ring), levels: at, dashed: true, outside: true });
      }
    }
    for (const g of system.segments) {
      const pointLevels = model.levelsOf(g);
      if (g.type === GUTTER || g.type === RAIN_PIPE) {
        // Part of the house: there without its lines being switched on.
        const e = entity(g.id);
        const mesh = emptyMesh();
        const width = g.size?.[0] ?? (g.type === GUTTER ? 150 : 100);
        const levels = [...new Set(pointLevels)].sort((a, b) => a - b);
        const metal = typeof g.props['core.material'] === 'string' ? materialColor(model, g.props['core.material'], 'metal') : 'metal';
        const common = { entity: e, role: 'gutter' as const, color: metal, layerColor: color, levels, dashed: dashedOf(e) };
        const heights = g.type === GUTTER ? pushGutter(mesh, g.polyline, width) : pushTube(mesh, g.polyline, [width], 10);
        const vertexLevels = (of: number[]) => of.map((z) => model.levelBeside(g.polyline, pointLevels, z));
        const rest = hanging.rest.get(g.id);
        parts.push({ ...common, mesh, vertexLevels: vertexLevels(heights), ...(rest ? { roof: 'with' } : roofed(g.id)) });
        if (!rest) continue;
        const wall = emptyMesh();
        const below = pushTube(wall, g.polyline.slice(rest[0], rest[1] + 1), [width], 10);
        parts.push({ ...common, mesh: wall, vertexLevels: vertexLevels(below), levels: [...new Set(pointLevels.slice(rest[0], rest[1] + 1))].sort((a, b) => a - b), roof: 'without' });
        continue;
      }
      // Thin runs are drawn thicker than they are: at 1:1 they would vanish at building scale.
      const flue = (g.size?.length ?? 0) > 1;
      const least = g.state === 'planned' ? 55 : system.type.startsWith('elec') || system.type.startsWith('net') ? 22 : 30;
      const size = flue ? g.size! : [Math.max(least, g.size?.[0] ?? 0)];
      const runs = runsOf(g).flatMap(({ outside, line }): { outside: boolean; line: P3[]; lineLevels: number[]; knobs: P3[] }[] => {
        const lineLevels = line.map((p) => pointLevels[g.polyline.indexOf(p)]);
        return outside ? [{ outside, line, lineLevels, knobs: [] }] : model.comparable(line, lineLevels).map((piece) => ({ outside, ...piece }));
      });
      for (const { outside, line, lineLevels, knobs } of runs) {
        const mesh: Mesh = emptyMesh();
        // The garden is seen from further away.
        const heights = (g.state === 'planned' ? dashes(line) : [line]).flatMap((piece) => pushTube(mesh, piece, outside && !flue ? [Math.max(45, size[0])] : size, size[0] > 60 ? 12 : 6));
        for (const [x, y, z] of knobs) heights.push(...pushTube(mesh, [[x, y, z - 45], [x, y, z + 45]], [90], 8));
        const levels = outside ? [0] : [...new Set(lineLevels)].sort((a, b) => a - b);
        const all = Array.from({ length: levels.at(-1)! - levels[0] + 1 }, (_, i) => levels[0] + i);
        parts.push({ entity: entity(g.id), role: 'tube', color, mesh, levels: all, vertexLevels: heights.map((z) => (outside ? 0 : model.levelBeside(line, lineLevels, z))), line, lineLevels, outside });
      }
    }
  }
  if (geo.site) siteParts();
  /** The plot: terrain, what covers it, what stands on it and the trenches below. */
  function siteParts() {
    const site = geo.site!;
    const outside = { levels: [0], outside: true };
    const typeColor = (type: string) => geo.types[type]?.color ?? 'element';
    const whole = entity(site.id);
    // The lowest first; one high above the ground, such as a deck on a roof, covers nothing.
    const low = (c: Cover) => Math.min(...c.triangles.flat().map((p) => p[2]));
    const highest = Math.max(...site.terrain.facets.flat().map((p) => p[2]));
    const near = paved.filter((x) => low(x.cover) < highest + 500).sort((a, b) => low(a.cover) - low(b.cover));
    const covers = near.map((x) => x.cover);
    /**
     * Ground, and what lies on it. Below a terrace or a yard of the building it steps down far enough that it does not
     * show through; `gap` is how far below the surface it stays. Where the surface lies deeper than the ground around it,
     * the ground ends in a side.
     */
    // Along a side the ground beside it changes where another surface begins or ends.
    const borders = [...covers.flatMap((c) => c.triangles), ...site.terrain.facets].flatMap(ringEdges);
    const onGround = (base: Omit<PartInput, 'mesh'>, facets: P3[][], gap: number, lines: [P3, P3][] = [], sides = false) => {
      const { free, under } = partGround(facets, covers);
      const edges = lines.map((l) => partLine(l, covers));
      const mesh = emptyMesh();
      for (const f of free) pushRing(mesh, f);
      parts.push({ ...base, mesh, edges: edges.flatMap((x) => x.free) });
      near.forEach(({ by, cover }, i) => {
        const [lowered, without] = [emptyMesh(), emptyMesh()];
        const hidden = edges.flatMap((x) => x.under.filter((u) => u.cover === i).map((u) => u.line));
        for (const { ring, over } of under.filter((u) => u.cover === i)) {
          pushRing(without, ring);
          const down = ring.map((p): P3 => [p[0], p[1], Math.min(p[2], heightOn(over, p[0], p[1]) - gap)]);
          pushRing(lowered, down);
          if (!sides) continue;
          ring.forEach((a, k) => {
            const n = (k + 1) % ring.length;
            const b = ring[n];
            const long = Math.hypot(b[0] - a[0], b[1] - a[1]);
            if (long < 1 || (a[2] - down[k][2] < 1 && b[2] - down[n][2] < 1) || !onRim(cover, a, b)) return;
            // Only as high as what lies beside it, piece by piece: more ground, or the next surface.
            const [ox, oy] = [((b[1] - a[1]) / long) * 10, (-(b[0] - a[0]) / long) * 10];
            const cuts = splits([a[0] + ox, a[1] + oy], [b[0] + ox, b[1] + oy], borders).filter((t) => t * long > 1 && (1 - t) * long > 1);
            const ends = [0, ...cuts, 1];
            const on = (p: P3, q: P3, t: number): P3 => [p[0] + (q[0] - p[0]) * t, p[1] + (q[1] - p[1]) * t, p[2] + (q[2] - p[2]) * t];
            for (let i = 1; i < ends.length; i++) {
              const [s, t] = [ends[i - 1], ends[i]];
              const [x, y] = on(a, b, (s + t) / 2);
              if (!site.terrain.facets.some((f) => inRing(f, x + ox, y + oy))) continue;
              const next = covers.flatMap((c) => above(c, x + ox, y + oy) ?? []) as P3[];
              const top = [on(a, b, s), on(a, b, t)].map((p): P3 => [p[0], p[1], next.length ? Math.min(p[2], heightOn(next, p[0], p[1]) - gap) : p[2]]);
              const foot = [on(down[k], down[n], s), on(down[k], down[n], t)];
              if (top[0][2] - foot[0][2] < 1 && top[1][2] - foot[1][2] < 1) continue;
              pushRing(lowered, [foot[1], foot[0], top[0], top[1]], 0.85);
            }
          });
        }
        if (lowered.position.length) parts.push({ ...base, mesh: lowered, edges: [], paved: { by, ground: 'under' } });
        if (without.position.length || hidden.length) parts.push({ ...base, mesh: without, edges: hidden, paved: { by, ground: 'without' } });
      });
    };
    const { own, strip } = groundAndStrip(site);
    onGround({ entity: whole, role: 'ground', color: 'terrain', dashed: !!site.boundary && !site.boundary.determined, ...outside }, own, 45, site.boundary ? ringEdges(shift(site.boundary.edge ?? site.boundary.ring, 25)) : [], true);

    if (strip.length) onGround({ entity: whole, role: 'beyond', color: 'beyond', ...outside }, strip, 45, [], true);
    // A cellar next to where the ground ends would hang in the air below it: the ground is closed at its sides.
    const ends = groundEnds(site);
    const closed = closedSides(model, ends);
    if (closed) {
      const { down } = closed;
      const sides = emptyMesh();
      const apart = strip.length ? 0 : closed.apart; // the strip itself is far enough out
      ends.forEach(([p, q], i) => {
        const [a, b] = [outwards(ends[(i + ends.length - 1) % ends.length][0], p, q, apart), outwards(p, q, ends[(i + 1) % ends.length][1], apart)];
        pushRing(sides, [[a[0], a[1], down], [b[0], b[1], down], b, a], 0.88); // darker, so that the strip above stays to be seen in a shadow
        if (apart) pushRing(sides, [a, b, q, p]);
      });
      parts.push({ entity: whole, role: 'beyond', color: 'beyond', mesh: sides, when: 'whole', ...outside });
    }

    // Where the house stands, for the plot shown alone.
    const ground = geo.building.ground?.value ?? 0;
    const storey = geo.storeys.find((s) => model.order.get(s.id) === model.levelAt(ground + 1000));
    const plan = [storey?.outline, ...(storey?.outline_parts ?? [])].filter((r) => r !== undefined && r !== null).map((r) => r.map((p): P3 => [p[0], p[1], ground]));
    const print = emptyMesh();
    for (const r of plan) pushRing(print, r);
    parts.push({ entity: whole, role: 'footprint', color: 'concrete', mesh: print, edges: plan.flatMap(ringEdges), ...outside });
    // Where the ground lies deeper than the walls that are recorded, nobody knows what the wall looks like: dashed.
    const below = emptyMesh();
    const edges: [P3, P3][] = [];
    const bottom = storey ? Math.min(...geo.slabs.filter((s) => s.storey === storey.id).flatMap((s) => s.solids.flatMap((x) => x.bottom.map((p) => p[2])))) : Infinity;
    for (const r of Number.isFinite(bottom) ? plan : []) {
      const deep = r.map((p) => groundBeside(site, p));
      r.forEach((p, i) => {
        const j = (i + 1) % r.length;
        const [q, a, b] = [r[j], deep[i], deep[j]];
        if (a === null || b === null || (a > bottom - 20 && b > bottom - 20)) return;
        const [low, low2] = [Math.min(a, bottom), Math.min(b, bottom)];
        const foot: P3[] = [[p[0], p[1], low], [q[0], q[1], low2], [q[0], q[1], bottom], [p[0], p[1], bottom]];
        pushRing(below, foot);
        edges.push([foot[0], foot[1]], [foot[0], foot[3]]);
      });
    }
    if (edges.length) parts.push({ entity: whole, role: 'ground', color: 'concrete', mesh: below, edges, dashed: true, ...outside });

    for (const a of site.areas) {
      const e = entity(a.id);
      onGround({ entity: e, role: 'area', color: typeColor(a.type), dashed: dashedOf(e), ...outside }, a.facets.map((f) => shift(f, 15)), 30, ringEdges(shift(bentRing(a.ring, a.facets), 20))); // clear of the terrain
      if (a.solids?.length) solidsPart(e, 'object', typeColor(a.type), a.solids, a.solids.map(() => 0), outside);
      if (!a.marks || a.solids?.length) continue;
      const paint = a.marks.flatMap(([p, q]) => paintedLine(p, q, 100, 45));
      // A bar across every space that is kept for somebody.
      const kept = reserved[String(a.props['site.reserved_for'])];
      if (kept) {
        const bars = a.marks.slice(1).map(([q, q2], i) => {
          const [p, p2] = a.marks![i];
          const at = (from: P3, to: P3, k: number): P3 => [from[0] + (to[0] - from[0]) * k, from[1] + (to[1] - from[1]) * k, from[2] + (to[2] - from[2]) * k];
          return shift([at(at(p, p2, 0.05), at(q, q2, 0.05), 0.06), at(at(p, p2, 0.05), at(q, q2, 0.05), 0.94), at(at(p, p2, 0.97), at(q, q2, 0.97), 0.94), at(at(p, p2, 0.97), at(q, q2, 0.97), 0.06)], 30);
        });
        onGround({ entity: e, role: 'area', color: kept, ...outside }, bars, 20);
      }
      onGround({ entity: e, role: 'area', color: 'road_paint', ...outside }, paint, 15);
    }
    for (const b of site.barriers) {
      const e = entity(b.id);
      if (geo.types[b.type]?.appearance !== 'bars') {
        solidsPart(e, 'barrier', typeColor(b.type), b.solids, [0], outside);
        continue;
      }
      const mesh = emptyMesh();
      const solids = bars(b);
      for (const s of solids) pushPrism(mesh, s);
      parts.push({ entity: e, role: 'barrier', color: typeColor(b.type), mesh, edges: [], solids, ...outside });
    }
    for (const o of site.objects) {
      const e = entity(o.id);
      const free = o.object === undefined ? undefined : geo.objects?.[o.object];
      if (free) {
        for (const p of free.parts) solidsPart(e, p.color === 'glass' ? 'glass' : 'object', p.color, placeSolids(p.solids, o.position, o.direction!), [0], outside);
        continue;
      }
      if (o.type !== 'site:tree') {
        const top = fillings[o.type];
        if (top) solidsPart(e, 'object', top.color, filling(o.solids, top.below), [0], { ...outside, edges: [] });
        if (typeof o.props['core.material'] === 'string') {
          solidsPart(e, 'object', materialColor(model, o.props['core.material'], typeColor(o.type)), o.solids, [0], outside);
          continue;
        }
        solidsPart(e, 'object', typeColor(o.type), o.solids, [0], outside);
        continue;
      }
      const { trunk, crown } = tree(o);
      solidsPart(e, 'object', 'dark_wood', [trunk], [0], { ...outside, edges: [] });
      parts.push({ entity: e, role: 'object', color: typeColor(o.type), mesh: crown, edges: [], ...outside });
    }
    for (const x of site.banks ?? []) {
      const edges = [x.top, x.foot].flatMap((l) => l.slice(1).map((q, i): [P3, P3] => [shift([l[i]], 30)[0], shift([q], 30)[0]]));
      const e = entity(x.id);
      onGround({ entity: e, role: 'area', color: typeColor(x.type), dashed: dashedOf(e), ...outside }, x.facets.map((f) => shift(f, 10)), 35, edges); // clear of the terrain, below steps and paths
    }
    for (const x of site.trenches) {
      const mesh = emptyMesh();
      // Only as deep as somebody knows.
      x.line.slice(1).forEach((q, i) => {
        const [p, a, b] = [x.line[i], x.ground[i].depth, x.ground[i + 1].depth];
        if (a === null || b === null || Math.max(a, b) < 1) return;
        const width = x.width.value ?? 200;
        const depth = (a + b) / 2;
        pushTube(mesh, [[p[0], p[1], p[2] - a / 2], [q[0], q[1], q[2] - b / 2]], [width, depth]);
      });
      parts.push({ entity: entity(x.id), role: 'trench', color: typeColor(x.type), mesh, edges: x.line.slice(1).map((q, i): [P3, P3] => [[...shift([x.line[i]], 25)[0]], [...shift([q], 25)[0]]]), dashed: true, ...outside });
    }
  }
  for (const x of geo.around ?? []) {
    const e = entity(x.id);
    const outside = { levels: [0], outside: true };
    if (x.type !== 'site:tree') {
      solidsPart(e, 'object', 'next_door', x.solids, [0], outside);
      continue;
    }
    const { trunk, crown } = tree(x);
    solidsPart(e, 'object', 'dark_wood', [trunk], [0], { ...outside, edges: [] });
    parts.push({ entity: e, role: 'object', color: geo.types[x.type]?.color ?? 'object', mesh: crown, edges: [], ...outside });
  }
  for (const f of geo.found ?? []) {
    const { strokes, open } = foundShape(f);
    const mesh: Mesh = emptyMesh();
    for (const s of strokes) for (const line of s.broken ? pieces(s.line) : [s.line]) pushTube(mesh, line, [s.broken ? 26 : 34], 6);
    // a knob where the line goes on into the unknown
    for (const [x, y, z] of open) pushTube(mesh, [[x, y, z - 45], [x, y, z + 45]], [90], 8);
    const levels = [...new Set(f.points.map((p) => model.floating(p.storey) ?? model.levelAt(p.p[2])))].sort((a, b) => a - b);
    parts.push({ entity: entity(f.id), role: 'found', color: f.live === 'dead' ? '#8b8b94' : '#e11d9a', mesh, levels: levels.length ? levels : [0], outside: f.points.every(inGarden) });
  }
  return parts;
}
