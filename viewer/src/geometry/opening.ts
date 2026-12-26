import type { Opening, P3, Solid } from '../contract.ts';
import { cross, lerp, scale, sub, unit } from './mesh.ts';

export interface OpeningParts {
  frame: Solid[];
  leafClosed: Solid[];
  leafOpen: Solid[];
  /** Panes in the leaf of a door. */
  paneClosed: Solid[];
  paneOpen: Solid[];
  glass: Solid[];
}

/** Position in an opening: u along the width, v up, w from face 0 to face 1, each 0..1. Follows skewed reveals. */
export function openingPoint(o: Opening, u: number, v: number, w: number): P3 {
  const at = (q: P3[]) => lerp(lerp(q[0], q[1], u), lerp(q[3], q[2], u), v);
  return lerp(at(o.quad_inside), at(o.quad_outside), w);
}

/** Frame, leaf and glass of a door or window, built inside the wall opening. */
export function openingParts(o: Opening): OpeningParts {
  const parts: OpeningParts = { frame: [], leafClosed: [], leafOpen: [], paneClosed: [], paneOpen: [], glass: [] };
  const [a, b, , d] = o.quad_inside;
  const width = Math.hypot(b[0] - a[0], b[1] - a[1]);
  const height = d[2] - a[2];
  const depth = Math.hypot(...sub(o.quad_outside[0], a));
  if (width < 60 || height < 60 || depth < 1) return parts;

  const at = (x: number, z: number, y: number) => openingPoint(o, x / width, z / height, y / depth);
  // Prisms need their ring counter-clockwise; which way that is depends on the side the wall faces.
  const turn = cross(sub(b, a), sub(o.quad_outside[0], a))[2] >= 0;
  const box = (x0: number, x1: number, z0: number, z1: number, y0: number, y1: number): Solid => {
    const ring = (z: number) => {
      const r = [at(x0, z, y0), at(x1, z, y0), at(x1, z, y1), at(x0, z, y1)];
      return turn ? r : r.reverse();
    };
    return { role: 'body', bottom: ring(z0), top: ring(z1) };
  };

  const kind = o.type.split(':')[1] ?? '';
  const isDoor = /door/.test(kind);
  if (/passage|opening/.test(kind)) return parts;

  const profile = Math.min(isDoor ? 45 : 65, width / 6);
  const thick = Math.min(isDoor ? 60 : 75, depth * 0.8);
  // Windows sit towards the outside of a deep wall, inner doors on the side they open to.
  let y0 = depth > 200 ? depth * 0.45 : (depth - thick) / 2;
  if (isDoor && depth <= 260) y0 = o.swing === 1 ? depth - thick : 0;
  const y1 = Math.min(depth, y0 + thick);

  parts.frame.push(box(0, profile, 0, height, y0, y1), box(width - profile, width, 0, height, y0, y1));
  parts.frame.push(box(profile, width - profile, height - profile, height, y0, y1));

  if (isDoor) {
    const leaf = 40;
    const x0 = profile;
    const x1 = width - profile;
    const ym = o.swing === 1 ? y1 - leaf : y0;
    const top = height - profile;
    let from = x0;
    // the leaf around its panes, from jamb to jamb
    for (const [left, low, right, high] of [...(o.glass?.panes ?? [])].sort((p, q) => p[0] - q[0])) {
      parts.leafClosed.push(box(from, left, 5, top, ym, ym + leaf), box(left, right, 5, Math.max(low, 6), ym, ym + leaf), box(left, right, high, top, ym, ym + leaf));
      parts.paneClosed.push(box(left, right, Math.max(low, 6), high, ym + leaf / 2 - 8, ym + leaf / 2 + 8));
      from = right;
    }
    parts.leafClosed.push(box(from, x1, 5, top, ym, ym + leaf));
    if (o.hinge === null || o.swing === null) {
      parts.leafOpen = parts.leafClosed;
      parts.paneOpen = parts.paneClosed;
    } else {
      // Turn the closed leaf around the hinge edge on the swing side.
      const hx = o.hinge === 0 ? x0 : x1;
      const pivotY = o.swing === 1 ? ym + leaf : ym;
      const pivot = at(hx, 0, pivotY);
      const along = unit(sub(b, a));
      const leafDir = o.hinge === 0 ? along : scale(along, -1);
      const out = unit(sub(o.quad_outside[0], a));
      const swing = o.swing === 1 ? out : scale(out, -1);
      const sign = cross(leafDir, swing)[2] >= 0 ? 1 : -1;
      const angle = sign * (80 * Math.PI) / 180;
      const turnPoint = (p: P3): P3 => {
        const [x, y] = [p[0] - pivot[0], p[1] - pivot[1]];
        return [pivot[0] + x * Math.cos(angle) - y * Math.sin(angle), pivot[1] + x * Math.sin(angle) + y * Math.cos(angle), p[2]];
      };
      const turned = (solids: Solid[]) => solids.map((s) => ({ ...s, bottom: s.bottom.map(turnPoint), top: s.top.map(turnPoint) }));
      parts.leafOpen = turned(parts.leafClosed);
      parts.paneOpen = turned(parts.paneClosed);
    }
    return parts;
  }

  parts.frame.push(box(profile, width - profile, 0, profile, y0, y1));
  // Where the sashes meet: as recorded, else the width is divided evenly.
  const wanted = Number(o.props['core.sashes'] ?? 0);
  const count = Math.max(1, Math.min(12, wanted || Math.round(width / 1200)));
  const joints = o.sashes ? o.sashes.slice(1).map((s) => s.from) : Array.from({ length: count - 1 }, (_, i) => (i + 1) / count);
  for (const joint of joints) {
    const x = profile + (width - 2 * profile) * joint;
    parts.frame.push(box(x - profile / 2, x + profile / 2, profile, height - profile, y0, y1));
  }
  const mid = (y0 + y1) / 2;
  parts.glass.push(box(profile, width - profile, profile, height - profile, mid - 12, mid + 12));
  return parts;
}
