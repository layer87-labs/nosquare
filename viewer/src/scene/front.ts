import type { Opening, P2, P3, Solid } from '../contract.ts';
import { boxSolid, placeSolids } from '../geometry/mesh.ts';
import { objectEdges } from '../geometry/edges.ts';
import { inRing, type Model } from '../model.ts';

/** How squarely a wall has to turn its back to the camera before it steps back, and how little before it returns. */
const STEPS_BACK = 0.16;
const RETURNS = 0.08;

/**
 * Walls between the camera and a room. `towards` points from the room to the camera, length 1. A wall that has stepped
 * back does not return at the same angle, or it would flicker while somebody turns the view slowly.
 */
export function wallsInFront(model: Model, room: string, towards: ArrayLike<number>, before: ReadonlySet<string>): Set<string> {
  const found = new Set<string>();
  const e = model.entities.get(room);
  if (e?.kind !== 'room') return found;
  for (const w of model.geo.walls) {
    const face = w.faces.find((f) => f.room === room);
    if (!face || face.line.length < 2) continue;
    const [a, b] = [face.line[0], face.line[face.line.length - 1]];
    const len = Math.hypot(b[0] - a[0], b[1] - a[1]) || 1;
    let n: P2 = [(b[1] - a[1]) / len, -(b[0] - a[0]) / len];
    const mid: P2 = [(a[0] + b[0]) / 2, (a[1] + b[1]) / 2];
    if (inRing(e.data.polygon, mid[0] + n[0] * 60, mid[1] + n[1] * 60)) n = [-n[0], -n[1]];
    if (n[0] * towards[0] + n[1] * towards[1] > (before.has(w.id) ? RETURNS : STEPS_BACK)) found.add(w.id);
  }
  return found;
}

/** Edges of a wall as if it had no windows and doors: their frames in front of a room would read as furniture. */
export function wallOutline(solids: Solid[], openings: Opening[]): [P3, P3][] {
  const low = Math.min(...solids.flatMap((s) => s.bottom.map((p) => p[2])));
  const high = Math.max(...solids.flatMap((s) => s.top.map((p) => p[2])));
  // In a crooked wall a jamb is not quite in line with its face, so what is left of an opening goes too.
  const ofOpening = ([p, q]: [P3, P3]) => (p[2] > low + 5 || q[2] > low + 5) && openings.some((o) => within(o, p) && within(o, q));
  return objectEdges([...solids, ...openings.map((o) => filled(o, low, high))]).filter((e) => !ofOpening(e));
}
function filled({ quad_inside: a, quad_outside: b }: Opening, low: number, high: number): Solid {
  const bottom = [a[0], a[1], b[1], b[0]].map((p): P3 => [p[0], p[1], low]);
  const top = [a[3], a[2], b[2], b[3]].map((p): P3 => [p[0], p[1], Math.min(p[2], high)]); // some go through several storeys
  const turn = bottom.reduce((n, p, i) => n + p[0] * bottom[(i + 1) % 4][1] - bottom[(i + 1) % 4][0] * p[1], 0);
  return turn < 0 ? { role: 'body', bottom: bottom.reverse(), top: top.reverse() } : { role: 'body', bottom, top };
}
function within({ quad_inside: [a, b, c, d] }: Opening, p: P3): boolean {
  const SLACK = 40; // mm
  const [dx, dy] = [b[0] - a[0], b[1] - a[1]];
  const wide = Math.hypot(dx, dy) || 1;
  const along = ((p[0] - a[0]) * dx + (p[1] - a[1]) * dy) / wide;
  return along > -SLACK && along < wide + SLACK && p[2] < Math.max(c[2], d[2]) + SLACK;
}

const FLAT = 60; // mm a thing may stand out from the wall

/**
 * Sockets, switches and pictures, posts within a wall and a tap on its far side, by the wall. Such a thing goes with its
 * wall, alone it would float. A radiator or a cupboard takes up room and stays.
 */
export function partOfWalls(model: Model): Map<string, string> {
  const found = new Map<string, string>();
  for (const e of model.entities.values()) {
    if ((e.kind !== 'node' && e.kind !== 'element') || !e.rooms.length) continue;
    const corners = e.kind === 'node' ? nodeCorners(e.data) : elementCorners(model, e.data);
    if (!corners.length) continue;
    const indoors = model.geo.rooms.some((r) => e.rooms.includes(r.id) && corners.some((p) => inRing(r.polygon, p[0], p[1])));
    let nearest = FLAT + 1;
    for (const w of model.geo.walls) {
      if (!w.faces.some((f) => f.room !== null && e.rooms.includes(f.room))) continue;
      const reach = corners.map((p) => Math.min(...w.footprint.map((ring) => away(ring, p))));
      const far = indoors ? Math.max(...reach) : Math.min(...reach);
      if (far < nearest) {
        nearest = far;
        found.set(e.id, w.id);
      }
    }
  }
  return found;
}
function nodeCorners(n: { mount?: string; size: number[]; position: P3; direction: P2 }): P3[] {
  if (n.mount && n.mount !== 'wall') return [];
  const [w = 80, d = 40, h = 80] = n.size;
  return boxSolid(n.position, n.direction, w, d, h).bottom;
}
function elementCorners(model: Model, x: Model['geo']['elements'][number]): P3[] {
  const free = x.object === undefined ? undefined : model.geo.objects[x.object];
  const [w = 300, d = 300, h = 300] = x.size;
  const solids = x.solids.length ? x.solids : free ? free.parts.flatMap((p) => placeSolids(p.solids, x.position, x.direction)) : [boxSolid(x.position, x.direction, w, d, h)];
  return solids.flatMap((s) => [...s.bottom, ...s.top]);
}
/** How far a place in plan lies outside a ring, 0 within. */
function away(ring: P2[], p: P3): number {
  if (inRing(ring, p[0], p[1])) return 0;
  return Math.min(...ring.map((a, i) => {
    const b = ring[(i + 1) % ring.length];
    const [dx, dy] = [b[0] - a[0], b[1] - a[1]];
    const t = Math.min(1, Math.max(0, ((p[0] - a[0]) * dx + (p[1] - a[1]) * dy) / (dx * dx + dy * dy || 1)));
    return Math.hypot(a[0] + dx * t - p[0], a[1] + dy * t - p[1]);
  }));
}
