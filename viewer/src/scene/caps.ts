import type { P3, Solid } from '../contract.ts';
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
    const rings = part.solids.flatMap((s) => sliceSolid(s, own));
    if (rings.length) cuts.push({ part, layer: layerOf(part), rings: up ? rings.map((r) => r.map((p): P3 => [p[0], p[1], p[2] + up])) : rings });
  }
  return cuts.sort((a, b) => b.layer - a.layer);
}
