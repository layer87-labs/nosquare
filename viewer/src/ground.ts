import type { Ground, Node, P2, P3, Provenance, Segment, Site, Status } from './contract.ts';
import { inRing, type Model } from './model.ts';

/** The heights of a bank at its two ends, the lower one first: it can be higher at one end. */
export function bankHeights({ top, foot }: { top: P3[]; foot: P3[] }): [number, number] {
  const [a, b] = [top[0][2] - foot[0][2], top.at(-1)![2] - foot.at(-1)![2]];
  return [Math.min(a, b), Math.max(a, b)];
}

/** How far around a place lines are listed, mm. */
export const AROUND = 1000;

export interface Buried {
  id: string;
  /** In plan, mm. */
  distance: number;
  /** Of its top below the ground; null when nobody knows. */
  depth: number | null;
  depthSigma: number | null;
  /** Who says so: between two points the weaker source. Only 'survey' was measured on site. */
  source: Provenance | null;
  /** How far its place in plan may be off. */
  sigma: number;
  /** False when the measurements allow another place too. */
  certain: boolean;
  state: Status['state'];
  /** Somebody came across it: only spots of it are known. */
  found?: boolean;
  /** Only a part of it has a place: this one. The rest may lie anywhere. */
  partly?: boolean;
  /** A wall or bank lies between the place and it: its depth counts from the ground above it. */
  behindStep?: boolean;
  /** Its depth is unknown because the ground does not run straight there, or nobody can tell. */
  step?: boolean;
  /** A trench in which no line is recorded. */
  empty?: boolean;
}

const TRUST: Provenance[] = ['survey', 'plan', 'assumed'];
const weaker = (a?: Provenance, b?: Provenance): Provenance | null => {
  const all = [a, b].filter((x): x is Provenance => x !== undefined);
  return all.length ? TRUST[Math.max(...all.map((x) => TRUST.indexOf(x)))] : null;
};
/** Somebody saw it on site, so that its number needs no ~. */
export const onSite = (source: Provenance | null | undefined): boolean => source === 'survey';

type Line = Pick<Segment, 'id' | 'polyline' | 'state'> & { ground?: (Ground | null)[] };

/** Legs of a line that run outside: at least one end is a point of the plot. */
export const outsideLeg = (s: Line, i: number): boolean => !!s.ground && !!(s.ground[i] ?? s.ground[i + 1]);

/** Cuts a line where it leaves the house: runs of points, inside and outside by turns. */
export function runsOf(s: Segment): { outside: boolean; line: P3[] }[] {
  const runs: { outside: boolean; line: P3[] }[] = [];
  for (let i = 0; i + 1 < s.polyline.length; i++) {
    const outside = outsideLeg(s, i);
    const last = runs.at(-1);
    if (last?.outside === outside) last.line.push(s.polyline[i + 1]);
    else runs.push({ outside, line: [s.polyline[i], s.polyline[i + 1]] });
  }
  return runs;
}

/**
 * Where a line passes a place in the garden, and how deep it lies there: the nearest of the legs that may lie within the
 * distance, which a leg further away does when its place is uncertain. Null when none does.
 */
export function closest(model: Model, s: Line, at: ArrayLike<number>, within = Infinity): Buried | null {
  let best: Buried | null = null;
  let on: P2 = [at[0], at[1]];
  for (let i = 0; i + 1 < s.polyline.length; i++) {
    if (!outsideLeg(s, i)) continue;
    const [a, b] = [s.polyline[i], s.polyline[i + 1]];
    const [dx, dy] = [b[0] - a[0], b[1] - a[1]];
    const length = dx * dx + dy * dy;
    const t = length ? Math.min(1, Math.max(0, ((at[0] - a[0]) * dx + (at[1] - a[1]) * dy) / length)) : 0;
    const distance = Math.hypot(a[0] + dx * t - at[0], a[1] + dy * t - at[1]);
    // At a device the line has no depth of its own: that of the only other end of the leg holds there when both share a place.
    const [p, q] = [s.ground![i], s.ground![i + 1]];
    const sigma = Math.max(p?.sigma ?? 0, q?.sigma ?? 0);
    if (distance - 2 * sigma > within) continue;
    const same = length < 1;
    const one = p ?? q!;
    // Behind a wall or bank the ground is at another height: only at the points themselves a depth is known.
    const step = !!p?.step_after && t > 0 && t < 1;
    const known = p && q ? p.depth !== null && q.depth !== null && !step : same && one.depth !== null;
    if (best && (distance > best.distance || (distance === best.distance && !(known && best.depth === null)))) continue;
    on = [a[0] + dx * t, a[1] + dy * t];
    const between = (x: number, y: number) => x + (y - x) * t;
    best = {
      id: s.id, distance, sigma,
      depth: !known ? null : p && q ? between(p.depth!, q.depth!) : one.depth,
      depthSigma: !known ? null : Math.max(p?.depth_sigma ?? 0, q?.depth_sigma ?? 0) || null,
      source: known ? (weaker(p?.depth_provenance, q?.depth_provenance) ?? 'assumed') : null,
      ...(step && p.depth !== null && q?.depth != null ? { step } : {}),
      certain: model.placed(p?.point) && model.placed(q?.point), state: s.state,
    };
  }
  if (best && best.depth !== null && behindStep(model.geo.site, at, on)) best.behindStep = true;
  return best;
}

/** A line lies between two places, or touches the way from one to the other. */
function between(p: ArrayLike<number>, q: ArrayLike<number>, line: P3[]): boolean {
  const side = (a: ArrayLike<number>, b: ArrayLike<number>, c: ArrayLike<number>) => (b[0] - a[0]) * (c[1] - a[1]) - (b[1] - a[1]) * (c[0] - a[0]);
  if (Math.hypot(p[0] - q[0], p[1] - q[1]) < 1) return false;
  return line.some((b, i) => i > 0 && side(line[i - 1], b, p) * side(line[i - 1], b, q) <= 0 && side(p, q, line[i - 1]) * side(p, q, b) <= 0 && side(p, q, line[i - 1]) !== side(p, q, b));
}

/** The ground may be higher or lower there: a garden wall or bank lies in between, and nobody said that it stands on level ground. */
function behindStep(site: Site | null | undefined, at: ArrayLike<number>, on: P2): boolean {
  const walls = (site?.barriers ?? []).filter((b) => b.state !== 'planned' && (b.foot || (b.type === 'site:garden_wall' && !b.props?.['site.level'])));
  const banks = (site?.banks ?? []).filter((b) => b.state !== 'planned');
  return [...walls.flatMap((b) => [b.closed ? [...b.line, b.line[0]] : b.line, b.foot ?? []]), ...banks.flatMap((b) => [b.top, b.foot])].some((line) => between(at, on, line));
}

/** A single point as a line. */
const twice = <T>(line: T[]): T[] => (line.length === 1 ? [line[0], line[0]] : line);

/** Lines and devices in the ground around a place, the nearest first. What is only roughly placed is listed from further away. */
export function around(model: Model, at: ArrayLike<number>, within = AROUND): Buried[] {
  const found: Buried[] = [];
  for (const system of model.geo.systems) {
    for (const s of system.segments) {
      const x = s.state === 'removed' ? null : closest(model, s, at, within);
      if (x) found.push(x);
    }
    for (const n of system.nodes) {
      if (!n.ground || n.state === 'removed' || !underground(n)) continue;
      // To its corners, however it is turned: rather a little too near than too far.
      const distance = Math.max(0, Math.hypot(n.position[0] - at[0], n.position[1] - at[1]) - Math.hypot(n.size[0] ?? 0, n.size[1] ?? 0) / 2);
      if (distance - 2 * n.ground.sigma <= within) found.push({ id: n.id, distance, ...(n.ground.depth !== null && behindStep(model.geo.site, at, [n.position[0], n.position[1]]) ? { behindStep: true } : {}), depth: n.ground.depth, depthSigma: n.ground.depth_sigma ?? null, source: n.ground.depth === null ? null : (weaker(n.ground.depth_provenance) ?? 'assumed'),
        sigma: n.ground.sigma, certain: model.placed(n.ground.point), state: n.state });
    }
  }
  for (const f of model.geo.site?.found ?? []) {
    const hit = closest(model, { id: f.id, polyline: twice(f.spots), ground: twice(f.ground), state: 'existing' }, at, within);
    if (hit) found.push({ ...hit, found: true });
  }
  const parts: Buried[] = []; // they do not silence their trench, which may be known where the line is not
  for (const x of model.geo.site?.unplaced ?? []) {
    if (x.state === 'removed') continue;
    const hits = (x.runs ?? []).map((r) => closest(model, { id: x.id, polyline: twice(r.line), ground: twice(r.ground), state: x.state }, at, within)).filter((hit) => hit !== null);
    if (hits.length) parts.push({ ...hits.reduce((a, b) => (b.distance < a.distance ? b : a)), partly: true });
  }
  for (const x of model.geo.site?.trenches ?? []) {
    const hit = closest(model, { id: x.id, polyline: x.line, ground: x.ground, state: x.state }, at, within);
    // One whose lines are listed says nothing new, unless only the trench has a depth.
    const told = hit && x.segments.some((id) => found.some((f) => f.id === id && (f.depth !== null || hit.depth === null)));
    if (hit && !told && x.state !== 'removed') found.push({ ...hit, empty: x.segments.length === 0 });
  }
  return [...found, ...parts].sort((a, b) => a.distance - b.distance);
}

/** Found lines seen within 10 m but not around the place: nobody knows where they lead, maybe through here. */
export function passing(model: Model, at: ArrayLike<number>, listed: Buried[], reach = 10_000): { id: string; distance: number }[] {
  const seen = new Map<string, number>();
  for (const f of model.geo.site?.found ?? []) {
    if (listed.some((x) => x.id === f.id)) continue;
    // Listed by the way it probably takes between the spots, but told by where it was seen.
    const way = closest(model, { id: f.id, polyline: [f.spots[0], ...f.spots], ground: [f.ground[0], ...f.ground], state: 'existing' }, at)!.distance;
    const distance = Math.min(...f.spots.map((p) => Math.hypot(p[0] - at[0], p[1] - at[1])));
    if (way <= reach) seen.set(f.id, Math.min(distance, seen.get(f.id) ?? Infinity));
  }
  return [...seen].map(([id, distance]) => ({ id, distance })).sort((a, b) => a.distance - b.distance);
}

/** At least a part of the device lies in the ground, or nobody knows. */
const underground = (n: Node) => (n.ground!.depth === null && n.mounting_height <= 0) || n.position[2] - (n.size[2] ?? 0) / 2 < n.ground!.terrain - 20;
/** Nothing of the device shows above the ground. */
export const covered = (n: Node) => !!n.ground && n.position[2] + (n.size[2] ?? 0) / 2 < n.ground.terrain - 20;

/** What an inspection shaft is drawn with where nobody has entered a size; the same as in registry/types/plumb.yaml. */
export const USUAL_SHAFT = [600, 600, 1000];

/** Which of width, depth and height of a shaft somebody must have entered. The file does not say it, so only what differs counts. */
export const enteredSizes = (size: number[]) => USUAL_SHAFT.map((usual, i) => size[i] !== usual);

/** Smallest and largest known depth along a line or trench; `gaps`: somewhere nobody knows. */
export function depthRange(ground: (Ground | null)[]): { min: number; max: number; gaps: boolean; onSite: boolean } | null {
  const points = ground.filter((g): g is Ground => g !== null);
  const known = points.map((g) => g.depth).filter((d): d is number => d !== null);
  return known.length ? { min: Math.min(...known), max: Math.max(...known), gaps: known.length < points.length || points.some((g) => g.step_after), onSite: points.every((g) => g.depth === null || onSite(g.depth_provenance)) } : null;
}

/** Where a line of sight meets the terrain first, all in mm; null beside the plot and below the house. */
export function seenOnTerrain(facets: P3[][], from: P3, direction: P3): P3 | null {
  let best = Infinity;
  for (const [a, ...rest] of facets) {
    for (let i = 0; i + 1 < rest.length; i++) {
      const [u, v] = [rest[i], rest[i + 1]].map((p): P3 => [p[0] - a[0], p[1] - a[1], p[2] - a[2]]);
      const n: P3 = [u[1] * v[2] - u[2] * v[1], u[2] * v[0] - u[0] * v[2], u[0] * v[1] - u[1] * v[0]];
      const slope = n[0] * direction[0] + n[1] * direction[1] + n[2] * direction[2];
      if (Math.abs(slope) < 1e-9 || Math.abs(n[2]) < 1e-9) continue;
      const t = (n[0] * (a[0] - from[0]) + n[1] * (a[1] - from[1]) + n[2] * (a[2] - from[2])) / slope;
      if (t <= 0 || t >= best) continue;
      const [x, y] = [from[0] + t * direction[0] - a[0], from[1] + t * direction[1] - a[1]];
      const p = (x * v[1] - y * v[0]) / n[2];
      const q = (y * u[0] - x * u[1]) / n[2];
      if (p >= -1e-6 && q >= -1e-6 && p + q <= 1 + 1e-6) best = t;
    }
  }
  return best < Infinity ? [0, 1, 2].map((k) => from[k] + best * direction[k]) as P3 : null;
}

/** Height of the terrain at a place, null where there is none, e.g. below the house. */
export function terrainAt(site: Site, at: P2): number | null {
  for (const [a, b, c, ...rest] of site.terrain.facets) {
    for (const [p, q, r] of [[a, b, c], ...rest.map((d, i) => [a, i ? rest[i - 1] : c, d])]) {
      const turn = (q[0] - p[0]) * (r[1] - p[1]) - (q[1] - p[1]) * (r[0] - p[0]);
      if (Math.abs(turn) < 1) continue;
      const u = ((at[0] - p[0]) * (r[1] - p[1]) - (at[1] - p[1]) * (r[0] - p[0])) / turn;
      const v = ((q[0] - p[0]) * (at[1] - p[1]) - (q[1] - p[1]) * (at[0] - p[0])) / turn;
      if (u >= -1e-6 && v >= -1e-6 && u + v <= 1 + 1e-6) return p[2] + u * (q[2] - p[2]) + v * (r[2] - p[2]);
    }
  }
  return null;
}

/** The ground of the plot, and the strip around it that is drawn while nobody has entered the boundary. */
export function groundAndStrip(site: Site): { own: P3[][]; strip: P3[][] } {
  const { facets, outline } = site.terrain;
  if (!outline) return { own: facets, strip: [] };
  const own: P3[][] = [];
  const strip: P3[][] = [];
  for (const f of facets) {
    const [x, y] = [0, 1].map((k) => f.reduce((sum, p) => sum + p[k], 0) / f.length);
    (inRing(outline, x, y) ? own : strip).push(f);
  }
  return { own, strip };
}

/** Where the drawn ground ends, with its height, counter-clockwise: at the boundary, or on the far side of the strip. */
export function groundEnds(site: Site): [P3, P3][] {
  const { outline } = site.terrain;
  const ring = site.boundary ? site.boundary.edge ?? site.boundary.ring : [];
  if (!outline) return ring.map((p, i) => [p, ring[(i + 1) % ring.length]]);
  const onEdge = (p: P3) => outline.some((a, i) => toSegment(p, a, outline[(i + 1) % outline.length]) < 1);
  return groundAndStrip(site).strip.flatMap((f) => f.map((p, i): [P3, P3] => [p, f[(i + 1) % f.length]])).filter(([p, q]) => !onEdge(p) && !onEdge(q));
}

const LEAST_BEND = 100; // mm

/** The outline of an area with the places where the ground below it bends, so that it does not cut across a bank. */
export function bentRing(ring: P3[], facets: P3[][]): P3[] {
  const corners = facets.flat();
  return ring.flatMap((a, i) => {
    const b = ring[(i + 1) % ring.length];
    const [dx, dy] = [b[0] - a[0], b[1] - a[1]];
    const along = (p: P3) => ((p[0] - a[0]) * dx + (p[1] - a[1]) * dy) / (dx * dx + dy * dy || 1);
    const on = corners.map((p) => ({ p, t: along(p) })).filter(({ p, t }) => t > 0.001 && t < 0.999 && toSegment(p, a, b) < 1).sort((p, q) => p.t - q.t);
    const line: P3[] = [a, ...on.map(({ p }) => p), b];
    // Only bends that show; a line cut into pieces would begin its dashes anew.
    const kept = [a];
    for (let k = 1; k + 1 < line.length; k++) {
      const [from, to] = [kept[kept.length - 1], line[k + 1]];
      const [whole, part] = [Math.hypot(to[0] - from[0], to[1] - from[1]), Math.hypot(line[k][0] - from[0], line[k][1] - from[1])];
      if (part > 1 && Math.abs(line[k][2] - from[2] - ((to[2] - from[2]) * part) / (whole || 1)) > LEAST_BEND) kept.push(line[k]);
    }
    return kept;
  });
}

/** A corner of a ring that runs counter-clockwise, moved out by a distance from both of its sides. */
export function outwards(before: P3, at: P3, after: P3, distance: number): P3 {
  const normal = (a: P3, b: P3) => {
    const length = Math.hypot(b[0] - a[0], b[1] - a[1]) || 1;
    return [(b[1] - a[1]) / length, (a[0] - b[0]) / length];
  };
  const [m, n] = [normal(before, at), normal(at, after)];
  const far = distance / Math.max(1 + m[0] * n[0] + m[1] * n[1], 0.2);
  return [at[0] + (m[0] + n[0]) * far, at[1] + (m[1] + n[1]) * far, at[2]];
}

function toSegment(p: P3, a: P3, b: P3): number {
  const [dx, dy] = [b[0] - a[0], b[1] - a[1]];
  const t = Math.min(Math.max(((p[0] - a[0]) * dx + (p[1] - a[1]) * dy) / (dx * dx + dy * dy || 1), 0), 1);
  return Math.hypot(a[0] + dx * t - p[0], a[1] + dy * t - p[1]);
}

const LEAST_DEPTH = 500; // mm; a slab on the ground is no cellar
/** The first view looks down at 24 degrees: past an edge it shows what lies within this many times its depth behind it. */
const SEEN = 2.3;
const CLEAR = 60; // mm between a wall and the closed side in front of it
const FURTHEST_OUT = 1000; // mm; a house further across the boundary stands through it, for everybody to see

/**
 * How deep the ground has to be closed at its sides so that no cellar is seen hanging below it, null where none would be.
 * apart is how far outside the boundary the sides stand: in front of the wall that reaches furthest across it.
 */
export function closedSides(model: Model, ends: [P3, P3][]): { down: number; apart: number } | null {
  const unknown = new Set(model.geo.storeys.filter((s) => s.elevation.value === null).map((s) => s.id));
  const top = Math.max(...ends.map(([p]) => p[2]));
  const ring = ends.map(([p]) => p);
  let lowest = Infinity;
  let near = false;
  let across = 0;
  for (const x of [...model.geo.walls, ...model.geo.slabs]) {
    if (unknown.has(x.storey)) continue;
    for (const p of x.solids.flatMap((s) => s.bottom)) {
      if (p[2] >= top) continue;
      let distance = Infinity;
      for (const [a, b] of ends) {
        const away = toSegment(p, a, b);
        distance = Math.min(distance, away);
        const depth = Math.min(a[2], b[2]) - p[2];
        near ||= depth > LEAST_DEPTH && away < depth * SEEN;
      }
      if (p[2] <= top - LEAST_DEPTH) lowest = Math.min(lowest, p[2]);
      if (distance <= FURTHEST_OUT && distance > across && !inRing(ring, p[0], p[1])) across = distance;
    }
  }
  return near ? { down: Math.min(lowest, ...ends.map(([p]) => p[2])), apart: across + CLEAR } : null;
}

/** Height of the ground at a corner of the house: that of the closest corner of the terrain, null when none is near. */
export function groundBeside(site: Site, at: ArrayLike<number>): number | null {
  let best: number | null = null;
  let distance = 50;
  for (const p of site.terrain.facets.flat()) {
    const away = Math.hypot(p[0] - at[0], p[1] - at[1]);
    if (away < distance) [best, distance] = [p[2], away];
  }
  return best;
}
