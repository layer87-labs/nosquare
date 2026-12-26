import type { P2, P3, Provenance, SolarField, Solid } from './contract.ts';
import type { Model } from './model.ts';

export interface Rafter {
  element: string;
  /** Its middle, mm from the end of the roof side where counting starts. */
  at: number;
  provenance: Provenance;
  solids: Solid[];
}
export interface Rafters {
  /** Somebody has entered rafters on this side of the roof. */
  recorded: boolean;
  /** Counted from the lower edge, because they run along the roof. */
  upwards: boolean;
  under: Rafter[];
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
  /** Close below the covering, along all of the part that is on this side. */
  const carries = (s: Solid): boolean => {
    if (s.bottom.length !== 4 || s.top.length !== 4) return false;
    const end = (i: number, j: number) => [0, 1, 2].map((k) => (s.bottom[i][k] + s.bottom[j][k] + s.top[i][k] + s.top[j][k]) / 4);
    const [a, c] = [end(0, 1), end(2, 3)];
    let inside = 0;
    for (let i = 0; i < 20; i++) {
      const t = (i + 0.5) / 20;
      const [x, y, z] = a.map((v, k) => v + t * (c[k] - v));
      if (!within(ring, x, y)) continue;
      inside++;
      const deep = (top(x, y) - z) / slant;
      if (deep < -50 || deep > 1200) return false;
    }
    return inside > 1;
  };
  let recorded = false;
  const found: [Rafter[], Rafter[]] = [[], []];
  for (const e of model.geo.elements) {
    if (!e.type.endsWith(':rafter') || e.state === 'removed' || !e.solids.length) continue;
    const pieces = Math.max(1, Math.floor(e.solids.length / Math.max(1, e.count ?? 0)));
    for (let k = 0; k + pieces <= e.solids.length; k += pieces) {
      const solids = e.solids.slice(k, k + pieces);
      if (!carries(solids[0])) continue;
      recorded = true;
      const [a, b] = box(solids.flatMap((s) => [...s.bottom, ...s.top]));
      if (!panels.some(([p, q]) => a[0] < q[0] && b[0] > p[0] && a[1] < q[1] && b[1] > p[1])) continue;
      const runs = (d: P2) => Math.abs(e.direction[0] * d[0] + e.direction[1] * d[1]) > 0.999;
      const axis = runs(up) ? 0 : runs(along) ? 1 : null;
      if (axis !== null) found[axis].push({ element: e.id, at: (a[axis] + b[axis]) / 2, provenance: source(e), solids });
    }
  }
  const upwards = found[1].length > found[0].length;
  const under: Rafter[] = [];
  for (const x of found[upwards ? 1 : 0].sort((a, b) => a.at - b.at)) {
    const last = under.at(-1);
    if (last && x.at - last.at < 10) { // it goes on above a window
      last.provenance = weakest(last.provenance, x.provenance);
      last.solids = [...last.solids, ...x.solids];
    } else under.push({ ...x });
  }
  return { recorded, upwards, under };
}

const bounds = (points: P2[]): [P2, P2] => [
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
function slope(ring: P3[]) {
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
    top: (x: number, y: number) => middle[2] + ga * (x - middle[0]) + gb * (y - middle[1]),
  };
}
