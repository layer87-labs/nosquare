import type { P3, Solid } from '../contract.ts';
import { add, cross, dot, length, lerp, ringNormal, scale, sub, triangulate, unit, type PrismOptions } from './mesh.ts';

/** A triangle on the surface of a body, with its outward normal and those of its sides, which point outwards too. */
interface Face {
  at: P3[];
  normal: P3;
  sides: P3[];
}

const NEAR = 2; // mm between two faces that would flicker
const ALONG = 0.9995; // cosine between faces that lie in one plane
const LEAST = 100; // mm², below this two faces only touch

/** The surface of a body, in triangles. Shafts are holes through it, whose own sides do not count; `side` as for the mesh. */
export function facesOf({ bottom, top }: Solid, shafts: { top: P3[]; bottom: P3[] }[] = [], side: PrismOptions['side'] = (_, quad) => [quad]): Face[] {
  const faces: Face[] = [];
  const push = (a: P3, b: P3, c: P3) => {
    const n = cross(sub(b, a), sub(c, a));
    if (length(n) < LEAST) return;
    const normal = unit(n);
    faces.push({ at: [a, b, c], normal, sides: [[a, b], [b, c], [c, a]].map(([p, q]) => unit(cross(sub(q, p), normal))) });
  };
  const ring = (points: P3[], holes: P3[][], flip: boolean) => {
    const at = [...points, ...holes.flat()];
    for (const [a, b, c] of triangulate(points, holes)) push(at[a], at[flip ? c : b], at[flip ? b : c]);
  };
  ring(bottom, shafts.map((s) => s.bottom), true);
  ring(top, shafts.map((s) => s.top), false);
  bottom.forEach((a, i) => {
    const j = (i + 1) % bottom.length;
    for (const [p, q, r, s] of side(i, [a, bottom[j], top[j], top[i]])) {
      push(p, q, r);
      push(p, r, s);
    }
  });
  return faces;
}

/** Cuts a convex piece at a plane: what lies inside of it, and outside. */
function cut(ring: P3[], at: P3, out: P3): [P3[], P3[]] {
  const [inside, outside]: P3[][] = [[], []];
  ring.forEach((p, i) => {
    const q = ring[(i + 1) % ring.length];
    const [d, e] = [dot(sub(p, at), out), dot(sub(q, at), out)];
    if (d <= 0) inside.push(p);
    if (d >= 0) outside.push(p);
    if (d * e < 0) {
      const between = lerp(p, q, d / (d - e));
      inside.push(between);
      outside.push(between);
    }
  });
  return [inside, outside];
}

const large = (ring: P3[]) => ring.length > 2 && length(ringNormal(ring)) / 2 > LEAST;
const close = (face: Face, p: P3) => Math.abs(dot(sub(p, face.at[0]), face.normal)) <= NEAR;

/**
 * What is left of a convex face where other faces do not lie in its plane and look the same way. null when nothing is
 * covered; `by` collects the faces that cover it.
 */
export function uncovered(ring: P3[], faces: Face[], by: Set<Face>): P3[][] | null {
  const n = unit(ringNormal(ring));
  let pieces = [ring];
  let changed = false;
  for (const face of faces) {
    if (dot(face.normal, n) < ALONG) continue;
    pieces = pieces.flatMap((piece) => {
      const rest: P3[][] = [];
      let covered = piece;
      face.sides.forEach((out, k) => {
        const [inside, outside] = cut(covered, face.at[k], out);
        if (large(outside)) rest.push(outside);
        covered = inside;
      });
      if (!large(covered) || !covered.every((p) => close(face, p))) return [piece];
      changed = true;
      by.add(face);
      return rest;
    });
  }
  return changed ? pieces : null;
}

const ON: [number, number] = [-NEAR, NEAR];
/** Heights of a line just below a face, mm: seen from far away it would be drawn through. */
export const BURIED: [number, number] = [-60, -5];

/** The parts of a line that do not lie on any of these faces, or in another range of heights over them; `by` collects those. */
export function linesOff([a, b]: [P3, P3], faces: Iterable<Face>, [low, high] = ON, by?: Set<Face>): [P3, P3][] {
  let spans: [number, number][] = [[0, 1]];
  const within = (face: Face, p: P3) => {
    const d = dot(sub(p, face.at[0]), face.normal);
    return d >= low && d <= high;
  };
  const long = length(sub(b, a)) || 1;
  for (const face of faces) {
    let [from, to] = [0, 1];
    face.sides.forEach((out, k) => {
      const [d, e] = [a, b].map((p) => dot(sub(p, face.at[k]), out) - NEAR);
      if (d > 0 && e > 0) to = -1;
      else if (d > 0) from = Math.max(from, d / (d - e));
      else if (e > 0) to = Math.min(to, d / (d - e));
    });
    // a line that crosses the face is not on it
    if (to <= from || ![from, to].every((t) => within(face, lerp(a, b, t)))) continue;
    by?.add(face);
    spans = spans.flatMap(([s, t]): [number, number][] => (to <= s || from >= t ? [[s, t]] : [[s, from], [to, t]]));
    spans = spans.filter(([s, t]) => (t - s) * long > 1);
  }
  return spans.map(([s, t]) => [lerp(a, b, s), lerp(a, b, t)]);
}

const BEHIND = 10; // mm, more than the depth of the picture resolves at 100 m

/** Moves a point on these faces behind them, so that the sides of a body that end there do not show as a line either. */
export function behind(p: P3, faces: Iterable<Face>): P3 {
  const done: P3[] = [];
  for (const face of faces) {
    if (!close(face, p) || done.some((n) => dot(n, face.normal) > ALONG)) continue;
    if (face.sides.every((out, k) => dot(sub(p, face.at[k]), out) <= NEAR)) done.push(face.normal);
  }
  return done.reduce((at, n) => add(at, scale(n, -BEHIND)), p);
}
