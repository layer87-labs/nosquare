import type { Barrier, P2, P3, SiteObject, Solid } from '../contract.ts';
import { boxSolid, cylinderSolid, emptyMesh, type Mesh } from '../geometry/mesh.ts';

const POST = 2400;
const PICKET = 140;

/** A fence or gate made of bars: posts, two rails and pickets along its line. */
export function bars(b: Barrier): Solid[] {
  const height = b.height.value ?? 1000;
  const line = b.closed ? [...b.line, b.line[0]] : b.line;
  const out: Solid[] = [];
  for (let i = 0; i + 1 < line.length; i++) {
    const [p, q] = [line[i], line[i + 1]];
    const length = Math.hypot(q[0] - p[0], q[1] - p[1]);
    if (length < 50) continue;
    const u: P2 = [(q[0] - p[0]) / length, (q[1] - p[1]) / length];
    const at = (s: number, up: number): P3 => [p[0] + u[0] * s, p[1] + u[1] * s, p[2] + ((q[2] - p[2]) * s) / length + up];
    const posts = Math.max(1, Math.round(length / POST));
    for (let k = 0; k <= posts; k++) out.push(boxSolid(at((k * length) / posts, 0), u, 60, 60, height, true));
    // Rails follow the slope; long lines get fewer pickets.
    for (const up of [height * 0.15, height * 0.85]) {
      const [a, z] = [boxSolid(at(0, up), u, 2, 30, 40, true), boxSolid(at(length, up), u, 2, 30, 40, true)];
      const ring = (side: 'bottom' | 'top') => [a[side][0], z[side][1], z[side][2], a[side][3]];
      out.push({ role: 'body', bottom: ring('bottom'), top: ring('top') });
    }
    const pickets = Math.min(400, Math.floor(length / PICKET));
    for (let k = 1; k < pickets; k++) out.push(boxSolid(at((k * length) / pickets, 60), u, 22, 14, height - 90, true));
  }
  return out;
}

/** A tree: trunk and a round crown. */
export function tree(o: Pick<SiteObject, 'position' | 'size'>): { trunk: Solid; crown: Mesh } {
  const [width, trunk, height] = o.size;
  const upright = Math.min(width / 2, height * 0.38);
  const [x, y, z] = o.position;
  const crown = emptyMesh();
  const [rows, columns] = [7, 14];
  const spot = (i: number, k: number): { p: P3; n: P3 } => {
    const [v, h] = [(i / rows) * Math.PI, (k / columns) * 2 * Math.PI];
    // Not quite round: that reads as a tree and not as a ball.
    const r = 1 + 0.07 * Math.sin(3 * h + i) * Math.sin(v);
    const d: P3 = [Math.sin(v) * Math.cos(h), Math.sin(v) * Math.sin(h), Math.cos(v)];
    return { p: [x + d[0] * r * (width / 2), y + d[1] * r * (width / 2), z + height - upright + d[2] * upright], n: d };
  };
  for (let i = 0; i < rows; i++) {
    for (let k = 0; k < columns; k++) {
      const [a, b, c, d] = [spot(i, k), spot(i + 1, k), spot(i + 1, k + 1), spot(i, k + 1)];
      for (const s of [a, b, c, a, c, d]) {
        crown.position.push(...s.p);
        crown.normal.push(...s.n);
        crown.shade.push(0.86 + 0.14 * s.n[2]);
      }
    }
  }
  return { trunk: cylinderSolid(o.position, trunk / 2, height - upright, 10), crown };
}
