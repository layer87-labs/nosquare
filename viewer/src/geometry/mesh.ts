import { ShapeUtils, Vector2 } from 'three';
import type { P3, Solid } from '../contract.ts';

/** Flat-shaded triangle soup in the units of the input. `shade` darkens a vertex (1 = colour of the object). */
export interface Mesh {
  position: number[];
  normal: number[];
  shade: number[];
  /** Three numbers a vertex: where it lies on a patterned surface, in mm, and the number of the pattern. Absent or shorter without one. */
  look?: number[];
}
export const emptyMesh = (): Mesh => ({ position: [], normal: [], shade: [] });

export const sub = (a: P3, b: P3): P3 => [a[0] - b[0], a[1] - b[1], a[2] - b[2]];
export const add = (a: P3, b: P3): P3 => [a[0] + b[0], a[1] + b[1], a[2] + b[2]];
export const scale = (a: P3, s: number): P3 => [a[0] * s, a[1] * s, a[2] * s];
export const dot = (a: P3, b: P3) => a[0] * b[0] + a[1] * b[1] + a[2] * b[2];
export const cross = (a: P3, b: P3): P3 => [a[1] * b[2] - a[2] * b[1], a[2] * b[0] - a[0] * b[2], a[0] * b[1] - a[1] * b[0]];
export const length = (a: P3) => Math.hypot(a[0], a[1], a[2]);
export const unit = (a: P3): P3 => scale(a, 1 / (length(a) || 1));
export const lerp = (a: P3, b: P3, t: number): P3 => [a[0] + (b[0] - a[0]) * t, a[1] + (b[1] - a[1]) * t, a[2] + (b[2] - a[2]) * t];

/** Normal of a ring by Newell's method, length = 2 × area. Works for concave and slightly non-planar rings. */
export function ringNormal(ring: P3[]): P3 {
  const n: P3 = [0, 0, 0];
  ring.forEach((a, i) => {
    const b = ring[(i + 1) % ring.length];
    n[0] += (a[1] - b[1]) * (a[2] + b[2]);
    n[1] += (a[2] - b[2]) * (a[0] + b[0]);
    n[2] += (a[0] - b[0]) * (a[1] + b[1]);
  });
  return n;
}

/**
 * Triangles of a ring as index triples, oriented like the ring. Handles concave rings and vertical faces. The corners
 * of holes count on after those of the ring.
 */
export function triangulate(ring: P3[], holes: P3[][] = []): [number, number, number][] {
  const n = ringNormal(ring);
  const [ax, ay, az] = n.map(Math.abs);
  // Project along the dominant axis, keeping the orientation counter-clockwise.
  const flat = (p: P3) => {
    if (az >= ax && az >= ay) return new Vector2(n[2] >= 0 ? p[0] : -p[0], p[1]);
    if (ax >= ay) return new Vector2(n[0] >= 0 ? p[1] : -p[1], p[2]);
    return new Vector2(n[1] >= 0 ? p[2] : -p[2], p[0]);
  };
  return ShapeUtils.triangulateShape(ring.map(flat), holes.map((h) => h.map(flat))) as [number, number, number][];
}

export function pushTriangle(mesh: Mesh, a: P3, b: P3, c: P3, shade = 1) {
  const n = cross(sub(b, a), sub(c, a));
  const len = length(n);
  if (len < 1e-9) return;
  for (const p of [a, b, c]) {
    mesh.position.push(p[0], p[1], p[2]);
    mesh.normal.push(n[0] / len, n[1] / len, n[2] / len);
    mesh.shade.push(shade);
  }
}

export function pushRing(mesh: Mesh, ring: P3[], shade = 1, flip = false, holes: P3[][] = []) {
  const at = [...ring, ...holes.flat()];
  for (const [a, b, c] of triangulate(ring, holes)) {
    if (flip) pushTriangle(mesh, at[a], at[c], at[b], shade);
    else pushTriangle(mesh, at[a], at[b], at[c], shade);
  }
}

/** A hole through a sloping body, from its upper side to its lower one. Both rings run counter-clockwise from above. */
export interface Shaft {
  top: P3[];
  bottom: P3[];
}

/** The hole of a window through a body with the given upper ring, at right angles to it. */
export function shaft(ring: P3[], hole: P3[], thickness: number): Shaft {
  const n = unit(ringNormal(ring));
  const down = scale(n, n[2] < 0 ? thickness : -thickness);
  return { top: hole, bottom: hole.map((p) => add(p, down)) };
}

/** The sides of a hole, seen from inside of it. */
export function pushShaft(mesh: Mesh, { top, bottom }: Shaft) {
  top.forEach((a, i) => {
    const j = (i + 1) % top.length;
    pushTriangle(mesh, bottom[j], bottom[i], a);
    pushTriangle(mesh, bottom[j], a, top[j]);
  });
}

/** A body with holes as pieces without any, for sections. */
export function piecesOf(solid: Solid, shafts: Shaft[]): Solid[] {
  const top = [...solid.top, ...shafts.flatMap((s) => s.top)];
  const bottom = [...solid.bottom, ...shafts.flatMap((s) => s.bottom)];
  return triangulate(solid.top, shafts.map((s) => s.top)).map((t) => ({ role: solid.role, bottom: t.map((i) => bottom[i]), top: t.map((i) => top[i]) }));
}

export interface PrismOptions {
  topShade?: number;
  noTop?: boolean;
  noBottom?: boolean;
  /** Replaces the side quad of edge i by other quads, e.g. the uncovered parts next to a neighbour. */
  side?: (i: number, quad: [P3, P3, P3, P3]) => [P3, P3, P3, P3][];
}

export function pushPrism(mesh: Mesh, solid: Solid, options: PrismOptions = {}) {
  const { bottom, top } = solid;
  if (!options.noBottom) pushRing(mesh, bottom, 1, true);
  if (!options.noTop) pushRing(mesh, top, options.topShade ?? 1);
  bottom.forEach((a, i) => {
    const j = (i + 1) % bottom.length;
    const quad: [P3, P3, P3, P3] = [a, bottom[j], top[j], top[i]];
    for (const [p, q, r, s] of options.side ? options.side(i, quad) : [quad]) {
      pushTriangle(mesh, p, q, r);
      pushTriangle(mesh, p, r, s);
    }
  });
}

/** Volume enclosed by a closed mesh (divergence theorem), in cubic input units. */
export function meshVolume(mesh: Mesh): number {
  let v = 0;
  const p = mesh.position;
  for (let i = 0; i < p.length; i += 9) {
    v += dot([p[i], p[i + 1], p[i + 2]], cross([p[i + 3], p[i + 4], p[i + 5]], [p[i + 6], p[i + 7], p[i + 8]]));
  }
  return v / 6;
}

export function solidVolume(solid: Solid): number {
  const mesh = emptyMesh();
  pushPrism(mesh, solid);
  return meshVolume(mesh);
}

type Quad = [P3, P3, P3, P3];

/** Point at a height on the line through two corners, one above the other. A flat pair is taken as upright. */
function onSide(low: P3, high: P3, z: number): P3 {
  const k = Math.abs(high[2] - low[2]) < 0.01 ? 0 : (z - low[2]) / (high[2] - low[2]);
  return [low[0] + (high[0] - low[0]) * k, low[1] + (high[1] - low[1]) * k, z];
}

/**
 * Finds the parts of a side face that no other solid covers. Pieces of a wall touch along whole plan edges; without
 * their common faces a wall reads as one body when it is drawn transparent. Only faces that begin over the same plan
 * edge and lean alike are compared; heights may slope.
 */
export function uncoveredSides(solids: Solid[]) {
  const key = (a: P3, b: P3) => `${a[0]},${a[1]};${b[0]},${b[1]}`;
  const sides = new Map<string, Quad[]>();
  for (const s of solids) {
    s.bottom.forEach((a, i) => {
      const j = (i + 1) % s.bottom.length;
      const k = key(a, s.bottom[j]);
      const quad: Quad = [a, s.bottom[j], s.top[j], s.top[i]];
      const list = sides.get(k);
      if (list) list.push(quad);
      else sides.set(k, [quad]);
    });
  }
  return (_i: number, quad: Quad): Quad[] => {
    const [a, b, c, d] = quad;
    const on = (p: P3, low: P3, high: P3) => {
      const q = onSide(low, high, p[2]);
      return Math.hypot(p[0] - q[0], p[1] - q[1]) < 0.5;
    };
    // The neighbour runs in the opposite direction.
    const others = sides.get(key(b, a))?.filter((o) => on(o[1], a, d) && on(o[2], a, d) && on(o[0], b, c) && on(o[3], b, c));
    if (!others?.length) return [quad];
    // Heights at both ends as pairs [z at a, z at b].
    const whole = { lo: [a[2], b[2]], hi: [d[2], c[2]] };
    let parts = [whole];
    for (const o of others) {
      const lo = [o[1][2], o[0][2]];
      const hi = [o[2][2], o[3][2]];
      parts = parts.flatMap((p) => {
        if (hi[0] + hi[1] <= p.lo[0] + p.lo[1] || lo[0] + lo[1] >= p.hi[0] + p.hi[1]) return [p];
        const rest = [];
        if (lo[0] + lo[1] > p.lo[0] + p.lo[1] + 0.2) rest.push({ lo: p.lo, hi: lo });
        if (hi[0] + hi[1] < p.hi[0] + p.hi[1] - 0.2) rest.push({ lo: hi, hi: p.hi });
        return rest;
      });
    }
    if (parts.length === 1 && parts[0] === whole) return [quad];
    return parts.map((p) => [onSide(a, d, p.lo[0]), onSide(b, c, p.lo[1]), onSide(b, c, p.hi[1]), onSide(a, d, p.hi[0])]);
  };
}

/** The piece of an upright prism between two heights, or null when nothing is left. */
export function clampSolid(solid: Solid, low: number, high: number): Solid | null {
  const cut = (ring: P3[]): P3[] => ring.map((p) => [p[0], p[1], Math.min(high, Math.max(low, p[2]))]);
  const [bottom, top] = [cut(solid.bottom), cut(solid.top)];
  return top.some((p, i) => p[2] - bottom[i][2] > 0.5) ? { role: solid.role, bottom, top } : null;
}

/** Solids of a shape, given along its own axes, at a place in the building. */
export function placeSolids(solids: Solid[], origin: P3, direction: [number, number]): Solid[] {
  const n = Math.hypot(...direction) || 1;
  const [dx, dy] = [direction[0] / n, direction[1] / n];
  const at = ([x, y, z]: P3): P3 => [origin[0] + dx * x - dy * y, origin[1] + dy * x + dx * y, origin[2] + z];
  return solids.map((s) => ({ role: s.role, bottom: s.bottom.map(at), top: s.top.map(at) }));
}

/** Box with a plan direction along its width; `origin` is the middle of its back at the bottom, depth to the left. */
export function boxSolid(origin: P3, direction: [number, number], width: number, depth: number, height: number, centred = false): Solid {
  const [dx, dy] = direction;
  const at = (w: number, d: number, z: number): P3 => [origin[0] + dx * w - dy * d, origin[1] + dy * w + dx * d, origin[2] + z];
  const [d0, d1] = centred ? [-depth / 2, depth / 2] : [0, depth];
  const ring = (z: number) => [at(-width / 2, d0, z), at(width / 2, d0, z), at(width / 2, d1, z), at(-width / 2, d1, z)];
  return { role: 'body', bottom: ring(0), top: ring(height) };
}

export function cylinderSolid(centre: P3, radius: number, height: number, sides = 20): Solid {
  const ring = (z: number): P3[] =>
    Array.from({ length: sides }, (_, i) => {
      const a = (i / sides) * 2 * Math.PI;
      return [centre[0] + radius * Math.cos(a), centre[1] + radius * Math.sin(a), centre[2] + z];
    });
  return { role: 'body', bottom: ring(0), top: ring(height) };
}
