import type { P3 } from '../contract.ts';
import { triangulate } from './mesh.ts';

/** A paved surface seen from above, in triangles, counter-clockwise. */
export interface Cover {
  triangles: P3[][];
  /** Its outer sides, counter-clockwise. */
  rim: [P3, P3][];
}

const NEAR = 0.5; // mm
const LEAST = 100; // mm², below this two surfaces only touch

const side = (a: P3, b: P3, p: P3) => ((b[0] - a[0]) * (p[1] - a[1]) - (b[1] - a[1]) * (p[0] - a[0])) / (Math.hypot(b[0] - a[0], b[1] - a[1]) || 1);
const area = (r: P3[]) => r.reduce((n, p, i) => n + p[0] * r[(i + 1) % r.length][1] - p[1] * r[(i + 1) % r.length][0], 0) / 2;
const between = (a: P3, b: P3, t: number): P3 => [a[0] + (b[0] - a[0]) * t, a[1] + (b[1] - a[1]) * t, a[2] + (b[2] - a[2]) * t];

export function coverOf(facets: P3[][]): Cover {
  const triangles = facets.flatMap((f) => triangulate(f).map((t) => t.map((i) => f[i]))).map((t) => (area(t) < 0 ? t.reverse() : t)).filter((t) => area(t) > LEAST);
  const key = (a: P3, b: P3) => `${a[0]},${a[1]};${b[0]},${b[1]}`;
  const sides = triangles.flatMap((t) => t.map((p, i): [P3, P3] => [p, t[(i + 1) % 3]]));
  const all = new Set(sides.map(([a, b]) => key(a, b)));
  return { triangles, rim: sides.filter(([a, b]) => !all.has(key(b, a))) };
}

/** Height of a triangle, or of the plane it lies in, above a place. */
export function heightOn([a, b, c]: P3[], x: number, y: number): number {
  const det = (b[0] - a[0]) * (c[1] - a[1]) - (b[1] - a[1]) * (c[0] - a[0]);
  const u = ((x - a[0]) * (c[1] - a[1]) - (y - a[1]) * (c[0] - a[0])) / det;
  const v = ((b[0] - a[0]) * (y - a[1]) - (b[1] - a[1]) * (x - a[0])) / det;
  return a[2] + (b[2] - a[2]) * u + (c[2] - a[2]) * v;
}

/** The triangle of a surface over a place. */
export const above = (cover: Cover, x: number, y: number) => cover.triangles.find((t) => t.every((a, i) => side(a, t[(i + 1) % 3], [x, y, 0]) >= -0.01));

/** Cuts a convex piece at a line: what lies left of it, and right of it. */
function cut(ring: P3[], a: P3, b: P3): [P3[], P3[]] {
  const [left, right]: P3[][] = [[], []];
  ring.forEach((p, i) => {
    const q = ring[(i + 1) % ring.length];
    const [s, t] = [side(a, b, p), side(a, b, q)];
    if (s >= 0) left.push(p);
    if (s <= 0) right.push(p);
    if (s * t < 0) {
      const on = between(p, q, s / (s - t));
      left.push(on);
      right.push(on);
    }
  });
  return [left, right];
}

/** Parts the pieces of the ground where paved surfaces lie. Those without a surface over them stay as they are. */
export function part(facets: P3[][], covers: Cover[]): { free: P3[][]; under: { ring: P3[]; cover: number; over: P3[] }[] } {
  const under: { ring: P3[]; cover: number; over: P3[] }[] = [];
  const all = covers.flatMap((c, cover) => c.triangles.map((over) => ({ cover, over, box: boxOf(over) })));
  const free = facets.flatMap((facet) => {
    const box = boxOf(facet);
    const near = all.filter((x) => x.box[0] < box[2] && x.box[1] < box[3] && x.box[2] > box[0] && x.box[3] > box[1]);
    if (!near.length) return [facet];
    let rest = triangulate(facet).map((t) => t.map((i) => facet[i]));
    if (rest.some((t) => area(t) < 0)) rest = rest.map((t) => (area(t) < 0 ? t.reverse() : t));
    let touched = false;
    for (const { cover, over } of near) {
      rest = rest.flatMap((piece) => {
        const outside: P3[][] = [];
        let inside = piece;
        for (let i = 0; i < 3 && inside.length > 2; i++) {
          const [left, right] = cut(inside, over[i], over[(i + 1) % 3]);
          if (area(right) > 0.01) outside.push(right);
          inside = left;
        }
        if (inside.length < 3 || area(inside) < LEAST) return [piece];
        touched = true;
        under.push({ ring: inside, cover, over });
        return outside;
      });
    }
    return touched ? rest : [facet];
  });
  return { free, under };
}

function boxOf(ring: P3[]): [number, number, number, number] {
  const [x, y] = [ring.map((p) => p[0]), ring.map((p) => p[1])];
  return [Math.min(...x), Math.min(...y), Math.max(...x), Math.max(...y)];
}

/** Parts a line where it passes under paved surfaces. */
export function partLine([a, b]: [P3, P3], covers: Cover[]): { free: [P3, P3][]; under: { line: [P3, P3]; cover: number }[] } {
  const under: { from: number; to: number; cover: number }[] = [];
  covers.forEach((c, cover) => {
    for (const t of c.triangles) {
      let [from, to] = [0, 1];
      t.forEach((p, i) => {
        const [s, e] = [side(p, t[(i + 1) % 3], a) - NEAR, side(p, t[(i + 1) % 3], b) - NEAR]; // one along the rim stays
        if (s < 0 && e < 0) to = -1;
        else if (s < 0) from = Math.max(from, s / (s - e));
        else if (e < 0) to = Math.min(to, s / (s - e));
      });
      if (to - from > 1e-6) under.push({ from, to, cover });
    }
  });
  if (!under.length) return { free: [[a, b]], under: [] };
  const free: [P3, P3][] = [];
  let at = 0;
  const length = Math.hypot(b[0] - a[0], b[1] - a[1]);
  for (const { from, to } of [...under].sort((p, q) => p.from - q.from)) {
    if ((from - at) * length > 3) free.push([between(a, b, at), between(a, b, from)]);
    at = Math.max(at, to);
  }
  if ((1 - at) * length > 3) free.push([between(a, b, at), b]);
  return { free, under: under.map(({ from, to, cover }) => ({ line: [between(a, b, from), between(a, b, to)], cover })) };
}

/** The outer side of a surface that a side of a piece below it runs along, if there is one. */
export const onRim = (cover: Cover, a: P3, b: P3) => cover.rim.some(([p, q]) => Math.abs(side(p, q, a)) < NEAR && Math.abs(side(p, q, b)) < NEAR && (b[0] - a[0]) * (q[0] - p[0]) + (b[1] - a[1]) * (q[1] - p[1]) > 0);

/** Where a line crosses some edges in plan, as parts of its length, in order. */
export function splits(a: [number, number], b: [number, number], edges: [P3, P3][]): number[] {
  const [dx, dy] = [b[0] - a[0], b[1] - a[1]];
  const found: number[] = [];
  for (const [p, q] of edges) {
    const [ex, ey] = [q[0] - p[0], q[1] - p[1]];
    const cross = dx * ey - dy * ex;
    if (Math.abs(cross) < 1e-6) continue; // side by side
    const t = ((p[0] - a[0]) * ey - (p[1] - a[1]) * ex) / cross;
    const u = ((p[0] - a[0]) * dy - (p[1] - a[1]) * dx) / cross;
    if (t > 0 && t < 1 && u >= 0 && u <= 1) found.push(t);
  }
  return [...new Set(found)].sort((s, t) => s - t);
}
