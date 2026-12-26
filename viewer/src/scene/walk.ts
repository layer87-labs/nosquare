import type { P2, P3, Room } from '../contract.ts';
import { placeSolids, ringNormal } from '../geometry/mesh.ts';
import { inRing, type Model } from '../model.ts';

const RADIUS = 220;
const STEP = 420;
const BODY = 1700;

interface Obstacle {
  ring: P3[];
  low: number;
  high: number;
  box: [number, number, number, number];
}

/** Height of a facet at a plan position. */
function facetHeight(ring: P3[], x: number, y: number): number {
  const n = ringNormal(ring);
  const p = ring[0];
  return Math.abs(n[2]) < 1e-6 ? p[2] : p[2] - (n[0] * (x - p[0]) + n[1] * (y - p[1])) / n[2];
}

/** A person walking: stands on floors and stairs, slides along walls, goes through doors. Works in mm. */
export class Walker {
  feet: P3 = [0, 0, 0];
  private obstacles: Obstacle[] = [];
  private grounds: { ring: P3[]; box: [number, number, number, number] }[] = [];
  private slopes: { ring: P3[]; box: [number, number, number, number] }[] = [];
  private base: number | null = null;

  constructor(private readonly model: Model) {
    this.stayOn(null);
  }

  /** Walks on one storey only, of which nobody knows how it lies to the others; null in the building, without such storeys. */
  stayOn(level: number | null) {
    const { geo } = this.model;
    const without = this.model.leftOut.length > 0;
    const there = (x: { id: string }) => {
      const e = this.model.entities.get(x.id);
      const on = e ? this.model.adriftOn(e) : null;
      return level === null ? !without || on === null : on === level;
    };
    const box = (ring: P3[]): [number, number, number, number] => [
      Math.min(...ring.map((p) => p[0])), Math.min(...ring.map((p) => p[1])), Math.max(...ring.map((p) => p[0])), Math.max(...ring.map((p) => p[1])),
    ];
    const standing = geo.elements.filter((e) => e.state !== 'planned' && e.state !== 'removed' && there(e));
    // steps within a storey, also those made from a template, are walked on like a stair
    const steps = standing.filter((e) => geo.types[e.type]?.group === 'stair')
      .flatMap((e) => [...e.solids, ...(geo.objects[e.object ?? '']?.parts ?? []).flatMap((p) => placeSolids(p.solids, e.position, e.direction))]);
    // partitions and the like stand in the way; a terrace roof does so only outside, where nobody walks
    const builtIn = standing.filter((e) => geo.types[e.type]?.group !== 'stair' && e.type !== 'core:terrace_roof' && this.model.isBuiltIn(e))
      .flatMap((e) => (geo.objects[e.object ?? '']?.parts ?? []).flatMap((p) => placeSolids(p.solids, e.position, e.direction)));
    const solids = [
      ...geo.walls.filter((w) => w.state !== 'planned' && w.state !== 'removed' && there(w)).flatMap((w) => w.solids),
      ...standing.filter((e) => geo.types[e.type]?.group !== 'stair').flatMap((e) => e.solids),
      ...builtIn,
      ...steps, // from the side they are in the way
    ];
    this.obstacles = solids.map((s) => ({
      ring: s.bottom, low: Math.min(...s.bottom.map((p) => p[2])), high: Math.max(...s.top.map((p) => p[2])), box: box(s.bottom),
    }));
    const rooms = geo.rooms.filter(there);
    this.grounds = [...rooms.flatMap((r) => r.floor.facets), ...geo.stairs.filter(there).flatMap((s) => s.solids.map((x) => x.top)), ...steps.map((x) => x.top)].map((ring) => ({ ring, box: box(ring) }));
    this.slopes = rooms.flatMap((r) => r.ceiling.facets).filter((ring) => Math.max(...ring.map((p) => p[2])) - Math.min(...ring.map((p) => p[2])) > 200).map((ring) => ({ ring, box: box(ring) }));
    this.base = level === null ? this.model.storey(this.model.storeyIds[0])?.elevation.value ?? 0 : null; // from such a storey nobody can say where the ground is
  }

  /** Highest floor or stair tread that can be stepped on from the current height. */
  groundAt(x: number, y: number, from: number): number | null {
    let best: number | null = null;
    for (const { ring, box } of this.grounds) {
      if (x < box[0] || y < box[1] || x > box[2] || y > box[3] || !inRing(ring, x, y)) continue;
      const z = facetHeight(ring, x, y);
      if (z <= from + STEP && z >= from - 500 && (best === null || z > best)) best = z;
    }
    return best;
  }

  /** Height above the feet up to the roof slope; level ceilings do not count, stairs lead through them. */
  headroom(x: number, y: number, z: number): number {
    let least = Infinity;
    for (const { ring, box } of this.slopes) {
      if (x < box[0] || y < box[1] || x > box[2] || y > box[3] || !inRing(ring, x, y)) continue;
      const free = facetHeight(ring, x, y) - z;
      if (free > 0) least = Math.min(least, free);
    }
    return least;
  }

  placeIn(room: Room): { feet: P3; yaw: number } {
    const xs = room.polygon.map((p) => p[0]);
    const ys = room.polygon.map((p) => p[1]);
    const [x0, x1, y0, y1] = [Math.min(...xs), Math.max(...xs), Math.min(...ys), Math.max(...ys)];
    // The free spot from which one sees farthest across the room.
    let best = { x: (x0 + x1) / 2, y: (y0 + y1) / 2, d: -1 };
    // the number of a storey whose height nobody knows says nothing: its floor starts anywhere
    const lowest = Math.min(...room.floor.facets.flat().map((p) => p[2]));
    const elevation = this.model.storey(room.storey)?.elevation.value ?? (Number.isFinite(lowest) ? lowest : 0);
    const centre: P2 = [(x0 + x1) / 2, (y0 + y1) / 2];
    for (let i = 1; i < 8; i++) {
      for (let j = 1; j < 8; j++) {
        const [x, y] = [x0 + ((x1 - x0) * i) / 8, y0 + ((y1 - y0) * j) / 8];
        if (!inRing(room.polygon, x, y)) continue;
        const clear = room.polygon.every((a, k) => distance(a, room.polygon[(k + 1) % room.polygon.length], x, y) > 450);
        const d = Math.hypot(x - centre[0], y - centre[1]) - (x + y) * 1e-4;
        if (clear && d > best.d && this.headroom(x, y, elevation) > BODY + 150) best = { x, y, d };
      }
    }
    this.feet = [best.x, best.y, this.groundAt(best.x, best.y, elevation) ?? elevation];
    return { feet: this.feet, yaw: Math.atan2(centre[1] - best.y, centre[0] - best.x) };
  }

  /** Moves by a plan vector; what is blocked slides along the wall. */
  move(dx: number, dy: number) {
    const steps = Math.max(1, Math.ceil(Math.hypot(dx, dy) / 100));
    for (let i = 0; i < steps; i++) {
      const [px, py, pz] = this.feet;
      const low = (p: P2) => this.headroom(p[0], p[1], pz) < Math.min(BODY, this.headroom(px, py, pz));
      const spot = [[dx, dy], [dx, 0], [0, dy]].map(([a, b]) => this.push(px + a / steps, py + b / steps)).find((p) => !low(p));
      if (!spot) return; // the roof slope is too low here
      const [x, y] = spot;
      const z = this.groundAt(x, y, this.feet[2]);
      if (z !== null) this.feet = [x, y, this.feet[2] + (z - this.feet[2]) * (z > this.feet[2] ? 0.5 : 0.35)];
      else if (this.inWall(x, y)) this.feet = [x, y, this.feet[2]];
      else if (this.base !== null && this.feet[2] - this.base < STEP && !this.model.roomAt([x, y, this.feet[2]])) this.feet = [x, y, this.base];
      else return; // a void: no floor to stand on
    }
  }

  private near(x: number, y: number): Obstacle[] {
    const z = this.feet[2];
    return this.obstacles.filter(
      (o) => o.low < z + BODY && o.high > z + STEP && x > o.box[0] - RADIUS && y > o.box[1] - RADIUS && x < o.box[2] + RADIUS && y < o.box[3] + RADIUS,
    );
  }
  /** Within a door opening: between the rooms there is no floor of its own. */
  private inWall(x: number, y: number): boolean {
    return this.model.geo.walls.some((w) => w.footprint.some((ring) => inRing(ring, x, y)));
  }
  private push(x: number, y: number): P2 {
    for (let round = 0; round < 3; round++) {
      let moved = false;
      for (const { ring } of this.near(x, y)) {
        const within = inRing(ring, x, y);
        let least = Infinity;
        let at: P2 = [x, y];
        ring.forEach((a, i) => {
          const b = ring[(i + 1) % ring.length];
          const p = closest(a, b, x, y);
          const d = Math.hypot(p[0] - x, p[1] - y);
          if (d < least) {
            least = d;
            at = p;
          }
        });
        if (!within && least >= RADIUS - 0.5) continue;
        const sign = within ? -1 : 1;
        const k = least > 1e-6 ? (sign * (within ? least + RADIUS : RADIUS)) / least : 0;
        if (!k) continue;
        [x, y] = [at[0] + (x - at[0]) * k, at[1] + (y - at[1]) * k];
        moved = true;
      }
      if (!moved) break;
    }
    return [x, y];
  }
}

function closest(a: ArrayLike<number>, b: ArrayLike<number>, x: number, y: number): P2 {
  const [dx, dy] = [b[0] - a[0], b[1] - a[1]];
  const t = Math.min(1, Math.max(0, ((x - a[0]) * dx + (y - a[1]) * dy) / (dx * dx + dy * dy || 1)));
  return [a[0] + dx * t, a[1] + dy * t];
}
function distance(a: ArrayLike<number>, b: ArrayLike<number>, x: number, y: number): number {
  const p = closest(a, b, x, y);
  return Math.hypot(p[0] - x, p[1] - y);
}
