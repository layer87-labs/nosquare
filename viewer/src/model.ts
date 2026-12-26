import type {
  Around, Bank, Barrier, BuildingElement, Control, Found, FoundPoint, Geometry, Named, Node, Opening, P2, P3, Roof, Room, Segment, Site, SiteArea, SiteObject, Slab, SolarField, Solid, Stair, Status, System, Trench, Wall,
} from './contract.ts';
import type { Lang } from './i18n.ts';
import { dict } from './i18n.ts';

interface Base {
  id: string;
  type: string;
  storey: string | null;
  /** Rooms the object belongs to or touches. */
  rooms: string[];
  status: Status;
  /** Largest known 1-sigma of the position or main dimension, mm. */
  sigma: number | null;
  system?: System;
  /** Ids of further systems it is connected to: a basin belongs to the cold water and also ends the hot water. */
  joined?: string[];
}
export type Entity = Base &
  (
    | { kind: 'room'; data: Room }
    | { kind: 'wall'; data: Wall }
    | { kind: 'opening'; data: Opening }
    | { kind: 'slab'; data: Slab }
    | { kind: 'roof'; data: Roof }
    | { kind: 'solar'; data: SolarField }
    | { kind: 'around'; data: Around }
    | { kind: 'stair'; data: Stair }
    | { kind: 'element'; data: BuildingElement }
    | { kind: 'node'; data: Node }
    | { kind: 'segment'; data: Segment }
    | { kind: 'found'; data: Found }
    | { kind: 'plot'; data: Site }
    | { kind: 'area'; data: SiteArea }
    | { kind: 'barrier'; data: Barrier }
    | { kind: 'object'; data: SiteObject }
    | { kind: 'trench'; data: Trench }
    | { kind: 'bank'; data: Bank }
  );

/** Around the house: the plot, what is on it, and lines and devices with a part outside. */
export const isOutside = (e: Entity): boolean => SITE_KINDS.has(e.kind) || ((e.kind === 'node' || e.kind === 'segment') && !!e.data.ground) || (e.kind === 'found' && e.data.points.some(inGarden));
/** A found line was seen there outside the house. */
export const inGarden = (p: FoundPoint): boolean => !p.room && !p.storey;
const SITE_KINDS = new Set<Entity['kind']>(['plot', 'area', 'barrier', 'object', 'trench', 'bank', 'around']);

export interface Trace {
  /** Everything connected within the system, including the nodes of other systems it ends at. */
  run: string[];
  /** Shortest way from the source: node, segment, node, … */
  path: string[];
  system: System;
}

/** A post or a column: every corner goes up further than it is wide. A rafter is thin at every place it covers. */
function stands(s: Solid): boolean {
  const wide = (k: number) => Math.max(...s.bottom.map((p) => p[k])) - Math.min(...s.bottom.map((p) => p[k]));
  return s.bottom.every((p, i) => s.top[i][2] - p[2] > Math.hypot(wide(0), wide(1)));
}

const isLevel = (s: Solid): boolean => [s.bottom, s.top].every((ring) => ring.every((p) => Math.abs(p[2] - ring[0][2]) < 50));

export const nodeOf = (port: string) => port.split('/')[0];

export function inRing(ring: ArrayLike<number>[], x: number, y: number): boolean {
  let hit = false;
  for (let i = 0, j = ring.length - 1; i < ring.length; j = i++) {
    const [a, b] = [ring[i], ring[j]];
    if (a[1] > y !== b[1] > y && x < ((b[0] - a[0]) * (y - a[1])) / (b[1] - a[1]) + a[0]) hit = !hit;
  }
  return hit;
}

interface Grouped {
  object?: string;
  fixed?: boolean;
}

const builtInType = (type: string, group: string): boolean => group === 'stair' || group === 'fixed' || type === 'core:terrace_roof';

export class Model {
  readonly entities = new Map<string, Entity>();
  readonly order = new Map<string, number>();
  readonly storeyIds: string[];
  readonly controls: Control[];
  private readonly uncertain: Set<string>;
  /** Storeys of the devices and points in a room; the height of others does not count from a floor. */
  private readonly roomed = new Map<string, string | null>();

  /** The measurements leave only one place for a point. */
  placed(point: string | undefined): boolean {
    return !this.uncertain.has(point ?? '');
  }

  constructor(readonly geo: Geometry) {
    this.storeyIds = [...geo.storeys].sort((a, b) => a.order - b.order).map((s) => s.id);
    this.storeyIds.forEach((id, i) => this.order.set(id, i));
    this.controls = geo.systems.flatMap((s) => s.controls);

    this.uncertain = new Set(geo.points.filter((p) => p.determined === false).map((p) => p.id));
    for (const p of [...geo.points, ...geo.systems.flatMap((s) => s.nodes)]) if (p.room) this.roomed.set(p.id, p.storey);
    const pointSigma = new Map(geo.points.map((p) => [p.id, p.sigma_xy]));
    const max = (values: (number | null | undefined)[]) => {
      const known = values.filter((v): v is number => typeof v === 'number');
      return known.length ? Math.max(...known) : null;
    };
    const put = (e: Entity) => this.entities.set(e.id, e);
    const known = (list: (string | null)[]) => [...new Set(list.filter((r): r is string => r !== null))];

    for (const d of geo.rooms) {
      const sigma = max(d.points.map((p) => pointSigma.get(p)));
      put({ kind: 'room', id: d.id, type: d.type, storey: d.storey, rooms: [d.id], status: d, sigma, data: d });
    }
    for (const d of geo.walls) {
      put({ kind: 'wall', id: d.id, type: d.type, storey: d.storey, rooms: known(d.faces.map((f) => f.room)), status: d, sigma: d.thickness.sigma, data: d });
    }
    for (const d of geo.openings) {
      put({ kind: 'opening', id: d.id, type: d.type, storey: d.storey, rooms: known([...d.rooms, ...this.roomsAbove(d)]), status: d, sigma: max([d.width.sigma, d.height.sigma]), data: d });
    }
    for (const d of geo.slabs) put({ kind: 'slab', id: d.id, type: 'core:slab', storey: d.storey, rooms: [d.room], status: d, sigma: null, data: d });
    const topStorey = this.storeyIds.at(-1) ?? null;
    for (const d of geo.roofs) {
      put({ kind: 'roof', id: d.id, type: d.type, storey: topStorey, rooms: [], status: d, sigma: max(d.planes.map((p) => p.thickness.sigma)), data: d });
    }
    for (const d of geo.solar ?? []) put({ kind: 'solar', id: d.id, type: d.type, storey: topStorey, rooms: [], status: d, sigma: null, data: d });
    // Nobody surveys the house next door, so it counts as assumed.
    for (const d of geo.around ?? []) put({ kind: 'around', id: d.id, type: d.type, storey: null, rooms: [], status: { state: d.state as Status['state'], provenance: 'assumed', determined: true }, sigma: null, data: d });
    for (const d of geo.stairs) put({ kind: 'stair', id: d.id, type: d.type, storey: d.from, rooms: [], status: d, sigma: max([d.going.sigma, d.width.sigma]), data: d });
    for (const d of geo.elements) put({ kind: 'element', id: d.id, type: d.type, storey: d.storey, rooms: known([d.room, ...this.roomsWith(d)]), status: d, sigma: d.sigma, data: d });
    for (const d of geo.elements) {
      if (d.section === undefined) continue;
      const above = new Set(d.storeys.filter((id) => this.isOverhead(d, id)).map((id) => this.order.get(id)!));
      if (above.size) this.overhead.set(d.id, above);
      for (const l of this.order.values()) if (this.isInCeiling(d, l)) this.ceilingBeams.set(d.id, (this.ceilingBeams.get(d.id) ?? new Set()).add(l));
    }
    for (const system of geo.systems) {
      for (const d of system.nodes) put({ kind: 'node', id: d.id, type: d.type, storey: d.storey || null, rooms: d.ground || d.room === '' ? [] : known([d.room ?? this.roomBefore(d)]), status: d, sigma: d.sigma, system, data: d });
    }
    for (const system of geo.systems) {
      for (const d of system.segments) {
        put({ kind: 'segment', id: d.id, type: d.type, storey: null, rooms: this.roomsAlong(d), status: d, sigma: d.sigma, system, data: d });
      }
    }
    for (const d of geo.found ?? []) {
      const status: Status = { state: 'existing', provenance: 'survey', determined: true };
      const rooms = known(d.points.map((p) => p.room ?? null));
      put({ kind: 'found', id: d.id, type: 'core:found', storey: d.points[0]?.storey ?? null, rooms, status, sigma: null, data: d });
    }
    this.site(put);
    for (const system of geo.systems) {
      for (const id of system.foreign_nodes) {
        const e = this.entities.get(id);
        if (e) e.joined = [...(e.joined ?? []), system.id];
      }
    }
  }

  /** Things on the plot in the order of the lists, the plot itself first. */
  private site(put: (e: Entity) => void) {
    const { site } = this.geo;
    if (!site) return;
    const { boundary, terrain } = site;
    const status: Status = { state: 'existing', provenance: boundary?.provenance ?? 'assumed', determined: terrain.determined && (boundary?.determined ?? true) };
    const base = (d: SiteArea | Barrier | SiteObject | Trench | Bank) => ({ id: d.id, type: d.type, storey: null, rooms: [], status: d, sigma: d.sigma });
    put({ kind: 'plot', id: site.id, type: 'core:plot', storey: null, rooms: [], status, sigma: boundary?.sigma ?? null, data: site });
    for (const d of site.areas) put({ kind: 'area', ...base(d), data: d });
    for (const d of site.barriers) put({ kind: 'barrier', ...base(d), data: d });
    for (const d of site.objects) put({ kind: 'object', ...base(d), data: d });
    for (const d of site.trenches) put({ kind: 'trench', ...base(d), data: d });
    for (const d of site.banks ?? []) put({ kind: 'bank', ...base(d), data: d });
  }

  /** The room of a building that has just one. */
  get onlyRoom(): Room | null {
    const { rooms } = this.geo;
    return rooms.length === 1 && rooms[0].polygon.length > 2 ? rooms[0] : null;
  }

  /** Group an element is switched with; up to version 1.1 there is only one. */
  groupOf(e: Entity): string {
    return this.groupOfData(e.data as Grouped, e.type);
  }

  /** What somebody said, built in or to be carried away, counts more than the type. As Group in geometry/builtin.go. */
  private groupOfData(d: Grouped, type: string): string {
    const group = this.geo.types[type]?.group ?? 'other';
    if (!d.object || d.fixed === undefined) return group;
    if (!d.fixed) return 'furniture';
    return builtInType(type, group) ? group : 'fixed';
  }

  /** An object made from a template that is part of the house. As BuiltIn in geometry/builtin.go. */
  isBuiltIn(e: BuildingElement): boolean {
    return !!e.object && (e.fixed ?? builtInType(e.type, this.geo.types[e.type]?.group ?? ''));
  }

  /** Furniture need not be measured: the size somebody told is enough, so it never looks unfinished, also not when it is planned. */
  isFurniture(e: Entity): boolean {
    return this.groupOf(e) === 'furniture';
  }

  /** Groups of the elements in this building, structure first. */
  get groups(): string[] {
    const found = new Set(this.geo.elements.map((x) => this.groupOfData(x, x.type)));
    return [...found].filter((g) => g !== 'void').sort((a, b) => Number(b === 'structure') - Number(a === 'structure') || a.localeCompare(b));
  }

  /** Carries loads: recorded on the object, else an element of the structure. Chimneys do not. */
  isStructure(e: Entity): boolean {
    if (e.kind === 'slab') return true;
    if (e.kind === 'wall') return e.data.load_bearing === true;
    return e.kind === 'element' && (e.data.load_bearing ?? this.groupOf(e) === 'structure');
  }

  /** Members with the storeys, as indices, whose rooms they lie above: rafters would hide the rooms of a storey shown alone. */
  readonly overhead = new Map<string, Set<number>>();

  /** Level members between the ceiling of a storey and the floor above it, by the storeys as indices. What slopes belongs to the roof. */
  readonly ceilingBeams = new Map<string, Set<number>>();
  /** Below a roof nobody walks: a member that lies higher above the ceiling carries the roof. */
  private isInCeiling(d: BuildingElement, level: number): boolean {
    const ceiling = this.highestCeiling([this.storeyIds[level]]);
    if (ceiling === -Infinity || d.solids.some((s) => stands(s) || !isLevel(s))) return false;
    // A ring beam or a lintel lies on the walls, not above a room.
    const rooms = this.geo.rooms.filter((r) => r.storey === this.storeyIds[level]);
    const inside = (s: Solid) => s.bottom.some((p, i) => {
      const q = s.bottom[(i + 1) % s.bottom.length];
      return [0.25, 0.5, 0.75].some((k) => rooms.some((r) => inRing(r.polygon, p[0] + (q[0] - p[0]) * k, p[1] + (q[1] - p[1]) * k)));
    });
    if (!d.solids.some(inside)) return false;
    const above = this.floorAbove(level);
    const zs = d.solids.flatMap((s) => [...s.bottom, ...s.top].map((p) => p[2]));
    return Math.max(...zs) > ceiling + 1 && Math.min(...zs) >= (this.floorOf(level) ?? Infinity) + 1000 && Math.max(...zs) <= (above === Infinity ? ceiling + 600 : above + 5);
  }
  /** The storey whose floor lies at the ground around the building, as an index. */
  get groundLevel(): number {
    const { building } = this.geo;
    return this.levelAt((building.ground?.value ?? 0) + 1000);
  }

  private readonly ceilings = new Map<string, number>();
  private highestCeiling(storeys: string[]): number {
    const key = storeys.join();
    const known = this.ceilings.get(key) ?? Math.max(...this.geo.rooms.filter((r) => storeys.includes(r.storey)).flatMap((r) => r.ceiling.facets.flat().map((p) => p[2])));
    this.ceilings.set(key, known);
    return known;
  }
  /** Reaches above the ceilings of a storey without being a part of its rooms. */
  private isOverhead(d: BuildingElement, storey: string): boolean {
    const own = this.highestCeiling([storey]);
    const ceiling = own === -Infinity ? this.highestCeiling(d.storeys) : own;
    const tops = d.solids.flatMap((s) => s.top.map((p) => p[2]));
    if (Math.max(...tops) <= ceiling + 1) return false;
    // A column stands in the room, a level beam below its ceiling hangs in it.
    return !d.solids.some((s) => (stands(s) || isLevel(s)) && Math.min(...s.bottom.map((p) => p[2])) < ceiling - 1);
  }

  get hasStructure(): boolean {
    return [...this.entities.values()].some((e) => e.kind !== 'slab' && this.isStructure(e));
  }

  /** Belongs to one of the systems or ends one of them. */
  isPartOf(e: Entity, systems: Set<string>): boolean {
    return (!!e.system && systems.has(e.system.id)) || !!e.joined?.some((id) => systems.has(id));
  }

  /** Storey index of a height; what runs in the floor build-up or the ceiling void belongs to the storey below. */
  levelAt(z: number): number {
    let level = 0;
    this.storeyIds.forEach((_, i) => {
      if (z >= (this.floorOf(i) ?? Infinity) - 130) level = i;
    });
    return level;
  }

  /** Storey whose height nobody knows, as an index: heights there count from its own floor and fit nothing else. */
  floating(storey: string | null | undefined): number | null {
    const level = this.order.get(storey ?? '');
    return level !== undefined && this.floorOf(level) === null ? level : null;
  }

  /** Storeys that the whole building is shown without, because nobody knows how high they lie. */
  get leftOut(): string[] {
    const unknown = this.storeyIds.filter((id) => this.floating(id) !== null);
    return unknown.length < this.storeyIds.length ? unknown : [];
  }

  /** Names of what could not be computed and is missing, or simpler than it is; each once. */
  broken(lang: Lang): string[] {
    const found = (this.geo.broken ?? []).map((x) => x.names?.[lang] ?? x.name ?? (this.entities.has(x.id) ? this.label(x.id, lang) : x.type ? `${this.typeName(x.type, lang)} (${x.id})` : x.id));
    return [...new Set(found)];
  }

  /** Storey from whose floor the heights of an object count, as an index, when nobody knows how high it lies. Roofs have heights of their own. */
  adriftOn(e: Entity): number | null {
    switch (e.kind) {
      case 'room': case 'wall': case 'opening': case 'slab': case 'stair':
        return this.floating(e.storey);
      case 'node':
        return this.floating(this.roomed.get(e.id));
      case 'element': { // a member lies between points, a roof window in its slope
        const over = e.data.opening ? this.entities.get(e.data.opening) : undefined;
        if (over) return this.adriftOn(over);
        const room = e.data.room && !e.data.section && !e.data.on ? this.entities.get(e.data.room) : undefined;
        return room ? this.floating(room.storey) : null;
      }
      default:
        return null;
    }
  }
  adrift(e: Entity): boolean {
    return this.adriftOn(e) !== null;
  }

  /** The room a walk begins in: the chosen one, else the largest of the chosen storey, else of the lowest above ground. */
  walkStart(room: string | null, storey: string | null): Room | undefined {
    const largest = (id: string) => this.geo.rooms.filter((r) => r.storey === id).sort((a, b) => (b.area.value ?? 0) - (a.area.value ?? 0))[0];
    const chosen = room ? this.geo.rooms.find((r) => r.id === room) : storey ? largest(storey) : undefined;
    if (chosen || room || storey) return chosen;
    const height = (id: string) => this.storey(id)?.elevation.value ?? null;
    const known = this.storeyIds.filter((id) => height(id) !== null && largest(id));
    const first = known.find((id) => height(id)! >= -100) ?? known[0] ?? this.storeyIds.find((id) => largest(id));
    return first === undefined ? undefined : largest(first);
  }

  /** Storey that a walk stays on, as an index: nobody knows how it lies to the others. null when the building is walked. */
  walkAlone(room: string | null, storey: string | null): number | null {
    return this.storeyIds.length > 1 ? this.floating(this.walkStart(room, storey)?.storey) : null;
  }

  /** Storey index of every point of a line: by its height, or by its room when nobody knows how high that lies. */
  levelsOf(g: Segment): number[] {
    const last = g.polyline.length - 1;
    const storey = (i: number) => {
      const id = i === 0 ? nodeOf(g.from) : i === last ? nodeOf(g.to) : g.points?.[i];
      return id ? this.roomed.get(id) : null;
    };
    return g.polyline.map((p, i) => this.floating(storey(i)) ?? this.levelAt(p[2]));
  }

  /** Storey index of a place on a leg of a line, `t` from 0 to 1. */
  levelOn(levels: number[], leg: number, t: number, z: number): number {
    const nearest = levels[t < 0.5 ? leg : leg + 1];
    return this.floorOf(levels[leg]) === null || this.floorOf(levels[leg + 1]) === null ? nearest : this.levelAt(z);
  }

  /** Storey index of a height on a line whose points have these levels. */
  levelBeside(line: P3[], levels: number[], z: number): number {
    if (levels.every((l) => this.floorOf(l) !== null)) return this.levelAt(z);
    const nearest = line.reduce((best, p, i) => (Math.abs(p[2] - z) < Math.abs(line[best][2] - z) ? i : best), 0);
    return this.floorOf(levels[nearest]) === null ? levels[nearest] : this.levelAt(z);
  }

  /** A line in pieces, without the ways up or down that nobody has measured. Such a way goes on from the knobs. */
  comparable(line: P3[], lineLevels: number[]): { line: P3[]; lineLevels: number[]; knobs: P3[] }[] {
    const pieces = [{ line: [] as P3[], lineLevels: [] as number[], knobs: [] as P3[] }];
    line.forEach((p, i) => {
      if (i > 0 && lineLevels[i] !== lineLevels[i - 1] && (this.floorOf(lineLevels[i]) === null || this.floorOf(lineLevels[i - 1]) === null)) {
        pieces.at(-1)!.knobs.push(line[i - 1]);
        pieces.push({ line: [], lineLevels: [], knobs: [p] });
      }
      pieces.at(-1)!.line.push(p);
      pieces.at(-1)!.lineLevels.push(lineLevels[i]);
    });
    return pieces;
  }

  /** How far apart two points of a line are; without the way up or down when nobody knows how high one of them lies. */
  legLength(g: Segment, levels: number[], leg: number): number {
    const [a, b] = [g.polyline[leg], g.polyline[leg + 1]];
    return Math.hypot(b[0] - a[0], b[1] - a[1], this.legOpen(levels, leg) ? 0 : b[2] - a[2]);
  }

  /** Whether a leg goes up or down to where nobody knows how high it is, so that its length lacks that way. */
  legOpen(levels: number[], leg: number): boolean {
    const [k, l] = [levels[leg], levels[leg + 1]];
    return k !== l && (this.floorOf(k) === null || this.floorOf(l) === null);
  }

  /** Whether the length of a line is known. Otherwise the number in the file lacks the way up or down. */
  lengthKnown(g: Segment): boolean {
    const levels = this.levelsOf(g);
    return !levels.some((_, i) => i + 1 < levels.length && this.legOpen(levels, i));
  }

  /** Height of the floor of a storey, null when nobody knows it. */
  floorOf(level: number): number | null {
    return this.storey(this.storeyIds[level] ?? null)?.elevation.value ?? null;
  }

  /** Height of the next floor above a storey that is known, Infinity when there is none. */
  floorAbove(level: number): number {
    for (let i = level + 1; i < this.storeyIds.length; i++) {
      const floor = this.floorOf(i);
      if (floor !== null) return floor;
    }
    return Infinity;
  }

  /**
   * How far down a storey shown alone goes: below its floors, also below those of rooms that lie deeper than the others,
   * and below their slabs as long as that does not reach the floor of the storey beneath. mm; -Infinity when nobody knows its height.
   */
  bottomOf(level: number): number {
    const floor = this.floorOf(level);
    if (floor === null) return -Infinity;
    const id = this.storeyIds[level];
    const lowest = (points: P3[]) => points.reduce((z, p) => Math.min(z, p[2]), Infinity);
    const floors = lowest(this.geo.rooms.filter((r) => r.storey === id).flatMap((r) => r.floor.facets.flat()));
    const slabs = lowest(this.geo.slabs.filter((s) => s.storey === id).flatMap((s) => s.solids.flatMap((x) => x.bottom)));
    const beneath = Math.max(-Infinity, ...this.storeyIds.slice(0, level).map((_, i) => this.floorOf(i) ?? -Infinity).filter((z) => z < floor));
    return Math.min(floor - 400, floors - 50, Math.max(slabs - 20, beneath));
  }

  storey(id: string | null) {
    return this.geo.storeys.find((s) => s.id === id);
  }

  roomAt(p: P3, level = this.levelAt(p[2])): Room | undefined {
    return this.geo.rooms.find((r) => this.order.get(r.storey) === level && inRing(r.polygon, p[0], p[1]));
  }

  /** Rooms of the upper storeys that a window over several storeys lights. */
  private roomsAbove(d: Opening): (string | null)[] {
    const walls = d.walls?.slice(1) ?? [];
    return this.geo.walls.filter((w) => walls.includes(w.id)).flatMap((w) => w.faces.map((f) => f.room));
  }

  /** Rooms in whose plan an element stands; a chimney is in one room per storey. */
  private roomsWith(d: BuildingElement): string[] {
    const storeys = d.storeys?.length ? d.storeys : [d.storey];
    const rings = d.solids.length ? d.solids.map((s) => s.bottom) : [[d.position]];
    const spots = rings.flatMap((ring) => {
      const c = [0, 1].map((k) => ring.reduce((n, p) => n + p[k], 0) / ring.length);
      // Corners are taken a little inwards: ends resting in a wall do not count for the room behind it.
      return [c, ...ring.map((p) => [c[0] + (p[0] - c[0]) * 0.6, c[1] + (p[1] - c[1]) * 0.6])];
    });
    return this.geo.rooms.filter((r) => storeys.includes(r.storey) && spots.some((p) => inRing(r.polygon, p[0], p[1]))).map((r) => r.id);
  }
  /** Room in front of a device that names none; `direction` runs along its width, the room is to the left of it. */
  private roomBefore(d: Node): string | null {
    const [x, y] = [d.position[0] - d.direction[1] * 60, d.position[1] + d.direction[0] * 60];
    return this.geo.rooms.find((r) => r.storey === d.storey && inRing(r.polygon, x, y))?.id ?? null;
  }

  private roomsAlong(g: Segment): string[] {
    const found = new Set<string>();
    const line = g.polyline;
    const levels = this.levelsOf(g);
    for (let i = 0; i + 1 < line.length; i++) {
      const [a, b] = [line[i], line[i + 1]];
      const steps = Math.max(1, Math.ceil(Math.hypot(b[0] - a[0], b[1] - a[1], b[2] - a[2]) / 700));
      for (let k = 0; k <= steps; k++) {
        const t = k / steps;
        const p: P3 = [a[0] + (b[0] - a[0]) * t, a[1] + (b[1] - a[1]) * t, a[2] + (b[2] - a[2]) * t];
        const room = this.roomAt(p, this.levelOn(levels, i, t, p[2]));
        if (room) found.add(room.id);
      }
    }
    return [...found];
  }

  /** The system to trace an object in: its own, or the first one it is connected to as a foreign node. */
  systemsOf(id: string): System[] {
    const own = this.entities.get(id)?.system;
    const others = this.geo.systems.filter((s) => s !== own && s.foreign_nodes.includes(id));
    return own ? [own, ...others] : others;
  }

  trace(id: string, system = this.systemsOf(id)[0]): Trace | null {
    if (!system) return null;
    const links = new Map<string, { node: string; segment: string }[]>();
    const link = (a: string, b: string, segment: string) => links.set(a, [...(links.get(a) ?? []), { node: b, segment }]);
    for (const s of system.segments) {
      link(nodeOf(s.from), nodeOf(s.to), s.id);
      link(nodeOf(s.to), nodeOf(s.from), s.id);
    }
    const segment = system.segments.find((s) => s.id === id);
    const walk = (start: string) => {
      const back = new Map<string, { node: string; segment: string } | null>([[start, null]]);
      const queue = [start];
      for (let here = queue.shift(); here !== undefined; here = queue.shift()) {
        for (const next of links.get(here) ?? []) {
          if (back.has(next.node)) continue;
          back.set(next.node, { node: here, segment: next.segment });
          queue.push(next.node);
        }
      }
      return back;
    };
    const start = segment ? nodeOf(segment.from) : id;
    const reached = walk(start);
    const run = [...reached.keys()];
    for (const s of system.segments) if (reached.has(nodeOf(s.from))) run.push(s.id);

    const path: string[] = [];
    if (system.source && reached.has(system.source)) {
      const back = walk(system.source);
      // Of the two ends of a segment the farther one gives the path that contains the segment itself.
      const depth = (n: string) => {
        let d = 0;
        for (let at = back.get(n); at; at = back.get(at.node)) d++;
        return d;
      };
      let end = segment ? [nodeOf(segment.from), nodeOf(segment.to)].sort((a, b) => depth(b) - depth(a))[0] : id;
      if (segment) {
        const last = back.get(end);
        if (last && last.segment !== id) {
          path.unshift(end, id);
          end = nodeOf(segment.from) === end ? nodeOf(segment.to) : nodeOf(segment.from);
        }
      }
      path.unshift(end);
      for (let at = back.get(end); at; at = back.get(at.node)) path.unshift(at.node, at.segment);
    }
    return { run, path, system };
  }

  /** Storeys a run passes, from bottom to top. */
  storeysOf(ids: string[]): string[] {
    const found = new Set<number>();
    for (const id of ids) {
      const e = this.entities.get(id);
      if (e?.kind === 'segment') {
        const { ground, polyline } = e.data;
        const levels = this.levelsOf(e.data).filter((_, i) => !ground?.[i] && (!ground || (i > 0 && i < polyline.length - 1)));
        if (!levels.length) continue;
        for (let i = Math.min(...levels); i <= Math.max(...levels); i++) found.add(i);
      } else if (e?.storey) found.add(this.order.get(e.storey) ?? 0);
    }
    return this.storeyIds.filter((_, i) => found.has(i));
  }

  /** Control relations that start or end at a node, following actuator channels to the load. */
  controlsOf(id: string): { acts: Control[]; actedBy: Control[] } {
    const acts: Control[] = [];
    const actedBy: Control[] = [];
    const seen = new Set<Control>();
    const forward = (from: string, channel: string | null) => {
      for (const c of this.controls) {
        if (c.from !== from || seen.has(c) || (channel !== null && c.channel !== null && c.channel !== channel)) continue;
        seen.add(c);
        acts.push(c);
        forward(c.to, c.channel);
      }
    };
    forward(id, null);
    seen.clear();
    const backward = (to: string, channel: string | null) => {
      for (const c of this.controls) {
        if (c.to !== to || seen.has(c) || (channel !== null && c.channel !== null && c.channel !== channel)) continue;
        seen.add(c);
        actedBy.push(c);
        backward(c.from, c.channel);
      }
    };
    backward(id, null);
    return { acts, actedBy };
  }

  /** Luminaires an object switches: itself, or those at the end of its control relations. */
  lampsOf(id: string): string[] {
    if (this.isLamp(id)) return [id];
    return [...new Set(this.controlsOf(id).acts.map((c) => c.to))].filter((n) => this.isLamp(n));
  }
  isLamp(id: string): boolean {
    const e = this.entities.get(id);
    return e?.kind === 'node' && /luminaire|spotlight|lamp|light/.test(e.type);
  }

  /** Windows and doors with a shutter that can be drawn. */
  get shutters(): string[] {
    return this.geo.openings.filter((o) => o.shutter?.curtain).map((o) => o.id);
  }

  typeName(type: string, lang: Lang): string {
    const names = this.geo.types[type]?.names;
    return names?.[lang] ?? names?.en ?? dict[lang].types[type] ?? type.replace(/^.*:/, '').replaceAll('_', ' ');
  }

  /** The type of one object: several steps are no single step. */
  typeOf(e: Entity, lang: Lang): string {
    return (e.kind === 'element' || e.kind === 'object') && e.data.steps ? dict[lang].steps : this.typeName(e.type, lang);
  }

  materialName(material: string, lang: Lang): string {
    const names = this.geo.materials[material]?.names;
    return names?.[lang] ?? names?.en ?? material;
  }

  /** The name in the language of the interface, if the file has one, else the name as written. */
  name(x: Named, lang: Lang): string {
    return x.names?.[lang] ?? x.name ?? '';
  }
  storeyName(id: string | null, lang: Lang): string {
    const s = this.storey(id);
    return s ? this.name(s, lang) : '';
  }
  roomName(id: string | null, lang: Lang): string {
    if (!id) return dict[lang].outside;
    const room = this.geo.rooms.find((r) => r.id === id);
    return room ? this.name(room, lang) : id;
  }

  /** A readable name for every object; the file only names some of them. */
  label(id: string, lang: Lang): string {
    const e = this.entities.get(id);
    if (!e) return id;
    const type = this.typeOf(e, lang);
    const own = 'name' in e.data ? this.name(e.data, lang) || null : null;
    switch (e.kind) {
      case 'room':
        return own ?? e.id;
      case 'wall':
        return own ?? `${type} ${e.data.faces.map((f) => this.roomName(f.room, lang)).join(' / ')}`;
      case 'opening':
        return own ?? `${type} ${e.data.rooms.map((r) => this.roomName(r, lang)).join(' / ')}`;
      case 'slab':
        return `${type} ${this.roomName(e.data.room, lang)}`;
      case 'node':
        return own ?? `${type} ${this.roomName(e.data.room, lang)}`;
      case 'found':
        return [`${type} ${e.data.number}`, e.data.look, e.data.size].filter(Boolean).join(' · ');
      case 'segment':
        return own ?? `${type} ${this.name(e.system!, lang)}`;
      case 'element':
        return own ?? (e.data.room ? `${type} ${this.roomName(e.data.room, lang)}` : type);
      default:
        return own ?? type;
    }
  }

  /** Corners of a ring without the points on straight runs (opening jambs), for dimension lines. */
  static corners(ring: P2[]): P2[] {
    return ring.filter((p, i) => {
      const a = ring[(i + ring.length - 1) % ring.length];
      const b = ring[(i + 1) % ring.length];
      const [ux, uy, vx, vy] = [p[0] - a[0], p[1] - a[1], b[0] - p[0], b[1] - p[1]];
      return Math.abs(ux * vy - uy * vx) / (Math.hypot(ux, uy) * Math.hypot(vx, vy) || 1) > 0.002;
    });
  }
}
