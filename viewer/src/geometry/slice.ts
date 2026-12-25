import type { P3, Solid } from '../contract.ts';
import { dot, lerp, ringNormal, triangulate } from './mesh.ts';

/** Plane n·p = d; the side n·p > d is cut away. */
export interface Plane {
  normal: P3;
  d: number;
}

/**
 * Outlines of several cut faces taken as one shape: lines between pieces of the same material are left out, whether the
 * pieces touch or overlap. All rings lie in one plane; `up` is its normal.
 */
export function mergedOutline(rings: P3[][], up: P3): [P3, P3][] {
  const axis = [0, 1, 2].sort((a, b) => Math.abs(up[b]) - Math.abs(up[a]))[0];
  const [u, v] = [0, 1, 2].filter((k) => k !== axis);
  const flat = rings.map((r) => r.map((p) => [p[u], p[v]]));
  const boxes = flat.map((r) => [Math.min(...r.map((p) => p[0])), Math.min(...r.map((p) => p[1])), Math.max(...r.map((p) => p[0])), Math.max(...r.map((p) => p[1]))]);
  const NEAR = 2;
  const out: [P3, P3][] = [];
  rings.forEach((ring, n) => {
    const near = flat.filter((_, m) => boxes[m][0] < boxes[n][2] + NEAR && boxes[m][2] > boxes[n][0] - NEAR && boxes[m][1] < boxes[n][3] + NEAR && boxes[m][3] > boxes[n][1] - NEAR);
    ring.forEach((p, i) => {
      const q = ring[(i + 1) % ring.length];
      const [ax, ay] = [p[u], p[v]];
      const [dx, dy] = [q[u] - ax, q[v] - ay];
      const len = Math.hypot(dx, dy);
      if (len < 0.01) return;
      const away = (c: number[]) => (dx * (c[1] - ay) - dy * (c[0] - ax)) / len;
      const cuts = [0, 1];
      for (const other of near) {
        other.forEach((c, k) => {
          const e = other[(k + 1) % other.length];
          const [sc, se] = [away(c), away(e)];
          if (Math.abs(sc) < NEAR) cuts.push(((c[0] - ax) * dx + (c[1] - ay) * dy) / len ** 2);
          else if (sc > 0 !== se > 0 && Math.abs(se) >= NEAR) {
            const t = sc / (sc - se);
            cuts.push(((c[0] + (e[0] - c[0]) * t - ax) * dx + (c[1] + (e[1] - c[1]) * t - ay) * dy) / len ** 2);
          }
        });
      }
      const at = [...new Set(cuts.filter((t) => t >= 0 && t <= 1))].sort((a, b) => a - b);
      const inside = (x: number, y: number) => near.some((r) => inFlat(r, x, y));
      for (let k = 0; k + 1 < at.length; k++) {
        if ((at[k + 1] - at[k]) * len < 0.5) continue;
        const m = (at[k] + at[k + 1]) / 2;
        const [x, y, ox, oy] = [ax + dx * m, ay + dy * m, (-dy / len) * NEAR, (dx / len) * NEAR];
        if (inside(x + ox, y + oy) && inside(x - ox, y - oy)) continue;
        // Two pieces with a common outer edge: draw it once.
        if (flat.slice(0, n).some((r) => near.includes(r) && r.some((c, w) => onLine(c, r[(w + 1) % r.length], x, y)))) continue;
        out.push([lerp(p, q, at[k]), lerp(p, q, at[k + 1])]);
      }
    });
  });
  return out;
}
function onLine(a: number[], b: number[], x: number, y: number): boolean {
  const [dx, dy] = [b[0] - a[0], b[1] - a[1]];
  const t = Math.min(1, Math.max(0, ((x - a[0]) * dx + (y - a[1]) * dy) / (dx * dx + dy * dy || 1)));
  return Math.hypot(a[0] + dx * t - x, a[1] + dy * t - y) < 0.5;
}
function inFlat(ring: number[][], x: number, y: number): boolean {
  let hit = false;
  ring.forEach((a, i) => {
    const b = ring[(i + 1) % ring.length];
    if (a[1] > y !== b[1] > y && x < ((b[0] - a[0]) * (y - a[1])) / (b[1] - a[1]) + a[0]) hit = !hit;
  });
  return hit;
}

const FACES = new WeakMap<Solid, P3[][]>();

/** Triangles of a prism with outward orientation. */
function faces(solid: Solid): P3[][] {
  let out = FACES.get(solid);
  if (!out) {
    const { bottom, top } = solid;
    out = [];
    for (const [a, b, c] of triangulate(bottom)) out.push([bottom[a], bottom[c], bottom[b]]);
    for (const [a, b, c] of triangulate(top)) out.push([top[a], top[b], top[c]]);
    bottom.forEach((a, i) => {
      const j = (i + 1) % bottom.length;
      // The side of a piece next to a slanted hole is not flat. Both neighbours must fold it along the same diagonal.
      const b = bottom[j];
      const swap = a[0] !== b[0] ? a[0] > b[0] : a[1] !== b[1] ? a[1] > b[1] : a[2] > b[2];
      if (swap) out!.push([a, b, top[i]], [b, top[j], top[i]]);
      else out!.push([a, b, top[j]], [a, top[j], top[i]]);
    });
    FACES.set(solid, out);
  }
  return out;
}

/** Cut faces of a prism as closed rings, counter-clockwise seen from the cut-away side. */
export function sliceSolid(solid: Solid, plane: Plane): P3[][] {
  // A tiny offset keeps vertices off the plane, so every crossing is a proper one.
  const d = plane.d + 0.0137;
  const side = (p: P3) => dot(plane.normal, p) - d;
  let above = false;
  let below = false;
  for (const p of [...solid.bottom, ...solid.top]) {
    if (side(p) > 0) above = true;
    else below = true;
  }
  if (!above || !below) return [];

  const id = (p: P3) => `${p[0].toFixed(2)},${p[1].toFixed(2)},${p[2].toFixed(2)}`;
  const next = new Map<string, { to: string; point: P3 }>();
  for (const tri of faces(solid)) {
    let enter: P3 | null = null;
    let leave: P3 | null = null;
    for (let i = 0; i < 3; i++) {
      const a = tri[i];
      const b = tri[(i + 1) % 3];
      const sa = side(a);
      const sb = side(b);
      if (sa > 0 === sb > 0) continue;
      // Both triangles at an edge must get the same point: always compute it in the same direction.
      const swap = a[0] !== b[0] ? a[0] > b[0] : a[1] !== b[1] ? a[1] > b[1] : a[2] > b[2];
      const p = swap ? lerp(b, a, sb / (sb - sa)) : lerp(a, b, sa / (sa - sb));
      if (sa > 0) enter = p;
      else leave = p;
    }
    if (!enter || !leave) continue;
    const from = id(leave);
    const to = id(enter);
    if (from !== to) next.set(from, { to, point: leave });
  }
  const rings: P3[][] = [];
  while (next.size) {
    const start = next.keys().next().value!;
    const ring: P3[] = [];
    let at = start;
    for (let step = next.get(at); step; step = next.get(at)) {
      ring.push(step.point);
      next.delete(at);
      at = step.to;
    }
    if (ring.length > 2) rings.push(dot(ringNormal(ring), plane.normal) < 0 ? ring.reverse() : ring);
  }
  return rings;
}
