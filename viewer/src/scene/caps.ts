import type { P3, Solid } from '../contract.ts';
import { dot, lerp, ringNormal } from '../geometry/mesh.ts';
import { type Plane, sliceSolid } from '../geometry/slice.ts';
import type { Part } from './batch.ts';

/** One body cut by a plane. */
export interface Cut {
  part: Part;
  /** Of two bodies in the same place the one with the higher layer is seen. */
  layer: number;
  rings: P3[][];
}

/**
 * What a cut shows where bodies lie inside each other: a beam in its slab, the chase through both and the device in the
 * chase. In one plane they would flicker.
 */
export function layerOf(part: Part): number {
  switch (part.role) {
    case 'wall': case 'slab': case 'roof': return 0;
    case 'void': return 2;
    case 'node': return 3;
    default: return 1;
  }
}

const reach = new WeakMap<Solid[], [P3, P3]>();
/** Corners of the box around the bodies of a part. */
function boxOf(solids: Solid[]): [P3, P3] {
  let box = reach.get(solids);
  if (!box) {
    box = [[Infinity, Infinity, Infinity], [-Infinity, -Infinity, -Infinity]];
    for (const s of solids) {
      for (const p of [...s.bottom, ...s.top]) {
        for (let k = 0; k < 3; k++) {
          box[0][k] = Math.min(box[0][k], p[k]);
          box[1][k] = Math.max(box[1][k], p[k]);
        }
      }
    }
    reach.set(solids, box);
  }
  return box;
}

/** What is left of a convex cut face: all of it over the house, and in front of it what lies above the plane. */
function inFront(ring: P3[], { above, house }: NonNullable<Part['front']>): P3[][] {
  const below = keep(ring, { normal: [-above.normal[0], -above.normal[1], -above.normal[2]], d: -above.d });
  const inside = below.length < 3 ? [] : house.flatMap((c) => c.triangles.map((t) => t.reduce((rest, [x, y], i) => {
    const [p, q] = t[(i + 1) % 3];
    const long = Math.hypot(p - x, q - y);
    const normal: P3 = [(q - y) / long, (x - p) / long, 0]; // the triangles run counter-clockwise
    return keep(rest, { normal, d: normal[0] * x + normal[1] * y });
  }, below)));
  return [keep(ring, above), ...inside].filter((r) => r.length > 2 && Math.hypot(...ringNormal(r)) > 1);
}

/** The piece of a convex ring on the side n·p < d. */
function keep(ring: P3[], { normal, d }: Plane): P3[] {
  const off = ring.map((p) => dot(normal, p) - d);
  return ring.flatMap((p, i) => {
    const j = (i + 1) % ring.length;
    const own = off[i] <= 0 ? [p] : [];
    return off[i] < 0 !== off[j] < 0 && off[i] !== 0 && off[j] !== 0 ? [...own, lerp(p, ring[j], off[i] / (off[i] - off[j]))] : own;
  });
}

/** Faces that a plane cuts through the bodies of these parts, the front layer first. `lift` raises a part by so many mm. */
export function cutFaces(parts: Part[], plane: Plane, lift: (part: Part) => number = () => 0): Cut[] {
  const cuts: Cut[] = [];
  for (const part of parts) {
    if (!part.solids.length || part.role === 'glass') continue;
    const up = lift(part);
    const own: Plane = { normal: plane.normal, d: plane.d - up * plane.normal[2] };
    const [low, high] = boxOf(part.solids);
    const at = (far: boolean) => own.normal.reduce((n, k, i) => n + k * (k > 0 === far ? high[i] : low[i]), 0);
    if (at(true) <= own.d || at(false) > own.d) continue;
    const whole = part.solids.flatMap((s) => sliceSolid(s, own));
    const rings = part.front ? whole.flatMap((r) => inFront(r, part.front!)) : whole;
    if (rings.length) cuts.push({ part, layer: layerOf(part), rings: up ? rings.map((r) => r.map((p): P3 => [p[0], p[1], p[2] + up])) : rings });
  }
  return cuts.sort((a, b) => b.layer - a.layer);
}
