import type { P2, P3, Provenance, SolarField, Solid } from './contract.ts';
import type { Model } from './model.ts';

/** One rafter, or one piece of it: what goes on above a window has the same number. */
export interface Rafter {
  number: number;
  element: string;
  /** Its middle halfway between its ends, mm from the end of the roof side where counting starts. */
  at: number;
  /** Where it begins and ends in its direction. */
  from: number;
  to: number;
  /** The places of its middle at both ends, when it does not run quite straight. */
  ends?: [number, number];
  provenance: Provenance;
  planned: boolean;
  solids: Solid[];
}
/** `between` counts recorded rafters in between that lie below no panel. */
export interface Step { length: number; basis: Provenance; between: number }
export interface Rafters {
  /** Somebody has entered rafters on this side of the roof. */
  recorded: boolean;
  /** Counted from the lower edge, because they run along the roof. */
  upwards: boolean;
  under: Rafter[];
  /** The elements of those below the panels that run at an angle and have no distance. */
  askew: string[];
  /** Those that lie beside each other, with the steps from the edge of the panels over their middles to the other edge. */
  rows: { numbers: number[]; steps: Step[] }[];
}

const ORDER: Provenance[] = ['survey', 'plan', 'assumed'];
export const weakest = (...all: Provenance[]): Provenance => ORDER[Math.max(...all.map((p) => ORDER.indexOf(p)))] ?? 'assumed';
const source = (x: { provenance: Provenance; determined: boolean }): Provenance => (x.determined ? x.provenance : 'assumed');

/** The recorded rafters below a field of solar panels. The same rules as RaftersUnder in geometry/underpanels.go, which feeds the drawing. */
export function raftersUnder(model: Model, field: SolarField): Rafters | null {
  const ring = model.geo.roofs.find((r) => r.id === field.roof)?.planes.find((x) => x.id === field.plane)?.ring;
  if (!ring || ring.length < 3 || !field.panels.length) return null;
  const grid = slope(ring);
  if (!grid) return null;
  const { of, up, along, top, slant } = grid;
  const low = bounds(ring.map(of))[0];
  const box = (points: P3[]) => bounds(points.map(of)).map((p) => [p[0] - low[0], p[1] - low[1]]);
  const panels = field.panels.map((p) => box(p.solid.bottom));
  const edges = bounds(panels.flat() as P2[]);
  /** Close below the covering and with its pitch, along all of the part that is on this side. */
  const carries = (s: Solid): boolean => {
    if (s.bottom.length !== 4 || s.top.length !== 4) return false;
    const end = (i: number, j: number) => [0, 1, 2].map((k) => (s.bottom[i][k] + s.bottom[j][k] + s.top[i][k] + s.top[j][k]) / 4);
    const [a, c] = [end(0, 1), end(2, 3)];
    let [inside, least, most] = [0, Infinity, -Infinity];
    for (let i = 0; i < 20; i++) {
      const t = (i + 0.5) / 20;
      const [x, y, z] = a.map((v, k) => v + t * (c[k] - v));
      if (!within(ring, x, y)) continue;
      inside++;
      const deep = (top(x, y) - z) / slant;
      if (deep < -50 || deep > 1200) return false;
      [least, most] = [Math.min(least, deep), Math.max(most, deep)];
    }
    const length = (Math.hypot(...a.map((v, k) => c[k] - v)) * inside) / 20;
    return inside > 1 && most - least <= 0.1 * length + SAME;
  };
  let recorded = false;
  const found: [Rafter[], Rafter[]] = [[], []];
  const apart: [Span[], Span[]] = [[], []];
  const askew = new Set<string>();
  for (const e of model.geo.elements) {
    if (!e.type.endsWith(':rafter') || e.state === 'removed' || !e.solids.length) continue;
    const pieces = Math.max(1, Math.floor(e.solids.length / Math.max(1, e.count ?? 0)));
    for (let k = 0; k + pieces <= e.solids.length; k += pieces) {
      const solids = e.solids.slice(k, k + pieces);
      if (!carries(solids[0])) continue;
      recorded = true;
      const [a, b] = box(solids.flatMap((s) => [...s.bottom, ...s.top]));
      const run: P2 = [e.direction[0] * along[0] + e.direction[1] * along[1], e.direction[0] * up[0] + e.direction[1] * up[1]];
      const axis = Math.abs(run[1]) > 0.999 ? 0 : Math.abs(run[0]) > 0.999 ? 1 : null;
      const under = panels.some(([p, q]) => a[0] < q[0] && b[0] > p[0] && a[1] < q[1] && b[1] > p[1]);
      if (axis === null) {
        if (under) askew.add(e.id);
        continue;
      }
      const span = { at: (a[axis] + b[axis]) / 2, from: a[1 - axis], to: b[1 - axis] };
      if (!under) {
        apart[axis].push(span);
        continue;
      }
      const real: P2 = [run[0], run[1] * slant];
      const off = ((real[axis] / real[1 - axis]) * (span.to - span.from)) / 2;
      found[axis].push({ number: 0, element: e.id, ...span, ...(2 * Math.abs(off) >= 5 ? { ends: [span.at - off, span.at + off] as [number, number] } : {}), provenance: source(e), planned: e.state === 'planned', solids });
    }
  }
  const upwards = found[1].length > found[0].length;
  const axis = upwards ? 1 : 0;
  for (const x of found[1 - axis]) askew.add(x.element);
  const under = found[axis].sort((a, b) => a.at - b.at);
  let first = -Infinity;
  let number = 0;
  for (const x of under) {
    if (x.at - first >= SAME) [first, number] = [x.at, number + 1];
    x.number = number;
  }
  under.sort((a, b) => a.number - b.number || a.from - b.from);
  const roof = model.geo.roofs.find((r) => r.id === field.roof)!;
  return { recorded, upwards, under, askew: [...askew], rows: rowsOf(under, apart[axis], [edges[0][axis], edges[1][axis]], [edges[0][1 - axis], edges[1][1 - axis]], source(roof)) };
}

interface Span { at: number; from: number; to: number }
/** mm between the middles of two pieces of one rafter. */
const SAME = 10;
/** mm of the length of two rafters for which they are beside each other. */
const TOGETHER = 100;

/** Rafters by their numbers, each with the middle of its pieces and their weakest source. */
export function linesOf(under: Rafter[]): { number: number; at: number; basis: Provenance; planned: boolean; pieces: Rafter[] }[] {
  const lines = new Map<number, Rafter[]>();
  for (const x of under) lines.set(x.number, [...(lines.get(x.number) ?? []), x]);
  return [...lines].map(([number, pieces]) => {
    const places = pieces.map((p) => p.at);
    return { number, pieces, at: (Math.min(...places) + Math.max(...places)) / 2, basis: weakest(...pieces.map((p) => p.provenance)), planned: pieces.some((p) => p.planned) };
  });
}

function rowsOf(under: Rafter[], apart: Span[], [left, right]: P2, [low, high]: P2, roof: Provenance): Rafters['rows'] {
  const lines = linesOf(under);
  const clamp = (v: number) => Math.min(Math.max(v, low), high);
  const cuts = [low, high, ...under.flatMap((x) => [clamp(x.from), clamp(x.to)])].sort((a, b) => a - b);
  const bands = cuts.slice(1).map((to, i) => ({ height: to - cuts[i], middle: (cuts[i] + to) / 2 })).filter((b) => b.height > 0)
    .map((b) => ({ ...b, lines: lines.filter((l) => l.pieces.some((x) => x.from <= b.middle && b.middle <= x.to)) }));
  type Band = (typeof bands)[number];
  const within = (a: Band, b: Band) => a.lines.every((l) => b.lines.includes(l));
  let rows: Band[] = [];
  const take = (b: Band) => {
    if (b.lines.length && !rows.some((x) => within(b, x))) rows = [...rows.filter((x) => !within(x, b)), b];
  };
  for (const b of bands) if (b.height >= TOGETHER) take(b);
  for (const b of bands) if (b.lines.some((l) => !rows.some((x) => x.lines.includes(l)))) take(b); // a short piece belongs to a row all the same
  return rows.sort((a, b) => a.middle - b.middle).map((b) => {
    const points = [{ at: left, basis: roof }, ...b.lines, { at: right, basis: roof }];
    const steps = points.slice(1).map((p, i): Step => ({
      length: p.at - points[i].at, basis: weakest(points[i].basis, p.basis),
      between: apart.filter((x) => x.at > points[i].at + SAME && x.at < p.at - SAME && x.from <= b.middle && b.middle <= x.to).length,
    }));
    return { numbers: b.lines.map((l) => l.number), steps };
  });
}

export const bounds = (points: P2[]): [P2, P2] => [
  [Math.min(...points.map((p) => p[0])), Math.min(...points.map((p) => p[1]))],
  [Math.max(...points.map((p) => p[0])), Math.max(...points.map((p) => p[1]))],
];

function within(ring: P3[], x: number, y: number): boolean {
  let inside = false;
  ring.forEach((a, i) => {
    const b = ring[(i + 1) % ring.length];
    if (a[1] > y !== b[1] > y && x < ((b[0] - a[0]) * (y - a[1])) / (b[1] - a[1]) + a[0]) inside = !inside;
  });
  return inside;
}

/** A grid on a side of a roof: to the right along it, and straight up the slope in true length. */
export function slope(ring: P3[]) {
  const n = [0, 0, 0];
  ring.forEach((a, i) => {
    const b = ring[(i + 1) % ring.length];
    for (let k = 0; k < 3; k++) n[k] += (a[(k + 1) % 3] - b[(k + 1) % 3]) * (a[(k + 2) % 3] + b[(k + 2) % 3]);
  });
  if (Math.abs(n[2]) < 1e-6) return null;
  const [ga, gb] = [-n[0] / n[2], -n[1] / n[2]];
  const gradient = Math.hypot(ga, gb);
  let up: P2 = [ga / gradient, gb / gradient];
  if (gradient < 1e-3) { // flat: along its longest edge
    let longest = 0;
    ring.forEach((a, i) => {
      const b = ring[(i + 1) % ring.length];
      const l = Math.hypot(b[0] - a[0], b[1] - a[1]);
      if (l > longest + 0.1) [longest, up] = [l, [-(b[1] - a[1]) / l, (b[0] - a[0]) / l]];
    });
  }
  const along: P2 = [up[1], -up[0]];
  const slant = Math.hypot(1, gradient);
  const middle = [0, 1, 2].map((k) => ring.reduce((sum, p) => sum + p[k], 0) / ring.length);
  return {
    up, along, slant,
    of: (p: P3): P2 => [p[0] * along[0] + p[1] * along[1], (p[0] * up[0] + p[1] * up[1]) * slant],
    /** A place of the grid, a true distance below the covering. */
    at: ([a, b]: P2, deep: number): P3 => {
      const [x, y] = [0, 1].map((k) => a * along[k] + (b / slant) * up[k]);
      return [x, y, middle[2] + ga * (x - middle[0]) + gb * (y - middle[1]) - deep * slant];
    },
    top: (x: number, y: number) => middle[2] + ga * (x - middle[0]) + gb * (y - middle[1]),
  };
}
