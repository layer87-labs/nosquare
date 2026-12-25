import type { Node, P2, P3, Segment, System, Wall } from './contract.ts';
import { outsideLeg } from './ground.ts';
import { inRing, type Model, nodeOf } from './model.ts';

/** Order of the quick selections. Other names from the type registry follow as groups of their own. */
export const DISCIPLINES = ['water', 'irrigation', 'power', 'control', 'gas', 'ventilation', 'exhaust'];

/**
 * Discipline of a system. `types[].discipline` decides when the file has it (since 1.1); without it, it
 * follows from the medium and the namespace of the type, so new types in a known namespace fall into place.
 */
export function disciplineOf(model: Model, system: System): string | null {
  const given = model.geo.types[system.type]?.discipline;
  if (given) return given;
  const medium = (system.medium ?? '').toLowerCase();
  if (/water|glycol|brine/.test(medium)) return 'water';
  if (/flue|exhaust gas/.test(medium)) return 'exhaust';
  if (/gas/.test(medium)) return 'gas';
  if (/\bair\b/.test(medium)) return 'ventilation';
  return { elec: 'power', net: 'control' }[system.type.split(':')[0]] ?? null;
}

/** Disciplines that occur in the building with the ids of their systems. */
export function disciplineGroups(model: Model): Map<string, string[]> {
  const found = new Map<string, string[]>();
  for (const s of model.geo.systems) {
    const d = disciplineOf(model, s);
    if (d) found.set(d, [...(found.get(d) ?? []), s.id]);
  }
  const rank = (d: string) => (DISCIPLINES.includes(d) ? DISCIPLINES.indexOf(d) : DISCIPLINES.length);
  return new Map([...found].sort((a, b) => rank(a[0]) - rank(b[0])));
}

/** A shut-off valve, by the registry or by the name of its type. Other valves (check, safety, mixing) do not count. */
export function isShutOff(model: Model, type: string): boolean {
  return model.geo.types[type]?.shut_off ?? /shut_?off|stop_?(cock|valve|tap)|isolat(ing|ion)_valve|ball_valve|main_valve/.test(type);
}

/**
 * Valves to close so that nothing flows to a pipe or fitting any more: walk away from it in all directions up to the
 * next shut-off valves and keep those that lie towards the source. Null when that cannot be told: no source in the
 * file, or a way to the source without a valve on it. Then the system that feeds the source is searched, if there is
 * one: hot water stops when the cold water in front of the tank is shut off.
 */
export function shutOffValves(model: Model, id: string, system: System, passed: string[] = []): string[] | null {
  const source = system.source;
  if (!source) return null;
  const type = (n: string) => model.entities.get(n)?.type ?? '';
  const next = new Map<string, string[]>();
  for (const s of system.segments) {
    if ((s.state === 'planned' || s.state === 'removed') && s.id !== id) continue;
    if (s.id === id) continue; // the way to the source must not lead through the broken pipe itself
    const [a, b] = [nodeOf(s.from), nodeOf(s.to)];
    next.set(a, [...(next.get(a) ?? []), b]);
    next.set(b, [...(next.get(b) ?? []), a]);
  }
  const segment = system.segments.find((s) => s.id === id);
  if (!segment && !next.has(id)) return null;
  const queue = segment ? [nodeOf(segment.from), nodeOf(segment.to)] : [id];
  const open = new Set<string>();
  const valves = new Set<string>();
  for (let n = queue.shift(); n !== undefined; n = queue.shift()) {
    if (open.has(n) || valves.has(n)) continue;
    if (isShutOff(model, type(n))) {
      valves.add(n);
      continue;
    }
    if (n === source) {
      const feeding = model.geo.systems.find((s) => s.id === system.fed_by);
      return feeding && !passed.includes(feeding.id) ? shutOffValves(model, source, feeding, [...passed, system.id]) : null;
    }
    open.add(n);
    queue.push(...(next.get(n) ?? []));
  }
  const leadsToSource = (valve: string) => {
    const seen = new Set([valve]);
    const todo = [valve];
    for (let n = todo.shift(); n !== undefined; n = todo.shift()) {
      if (n === source) return true;
      for (const m of next.get(n) ?? []) {
        if (seen.has(m) || open.has(m)) continue;
        seen.add(m);
        todo.push(m);
      }
    }
    return false;
  };
  const needed = [...valves].filter(leadsToSource);
  return needed.length ? needed : null;
}

export interface RoomShare {
  /** Empty for what lies in the garden. */
  storey: string;
  /** Null: in a wall away from any room, or on the outside of one. */
  room: string | null;
  /** mm */
  length: number;
  /** There is more of it here, up or down to where nobody knows how high it is. */
  open?: true;
}
const SHARES = new WeakMap<object, RoomShare[]>();

/** Splits the length of a run over storeys and rooms. What lies in a wall counts for the nearest room within 400 mm. */
export function sharesOf(model: Model, segment: Segment): RoomShare[] {
  const known = SHARES.get(segment);
  if (known) return known;
  const sum = new Map<string, RoomShare>();
  const { polyline } = segment;
  const levels = model.levelsOf(segment);
  for (let i = 0; i + 1 < polyline.length; i++) {
    const [a, b] = [polyline[i], polyline[i + 1]];
    const [length, open] = [model.legLength(segment, levels, i), model.legOpen(levels, i)];
    if (outsideLeg(segment, i)) {
      const share = sum.get('') ?? { storey: '', room: null, length: 0 };
      share.length += length;
      if (open) share.open = true;
      sum.set('', share);
      continue;
    }
    const steps = Math.max(1, Math.ceil(length / 100));
    for (let k = 0; k < steps; k++) {
      const t = (k + 0.5) / steps;
      const p: P3 = [a[0] + (b[0] - a[0]) * t, a[1] + (b[1] - a[1]) * t, a[2] + (b[2] - a[2]) * t];
      const level = model.levelOn(levels, i, t, p[2]);
      const storey = model.storeyIds[level];
      const room = (model.roomAt(p, level) ?? nearestRoom(model, storey, p))?.id ?? null;
      const key = `${storey} ${room}`;
      const share = sum.get(key) ?? { storey, room, length: 0 };
      share.length += length / steps;
      if (open) share.open = true;
      sum.set(key, share);
    }
  }
  const out = [...sum.values()];
  SHARES.set(segment, out);
  return out;
}
function nearestRoom(model: Model, storey: string, p: P3) {
  let best: { d: number; room: (typeof model.geo.rooms)[number] | undefined } = { d: 400, room: undefined };
  for (const room of model.geo.rooms) {
    if (room.storey !== storey) continue;
    const d = distanceToRing(room.polygon, p[0], p[1]);
    if (d < best.d) best = { d, room };
  }
  return best.room;
}
function distanceToRing(ring: P2[], x: number, y: number): number {
  let least = Infinity;
  ring.forEach((a, i) => {
    const b = ring[(i + 1) % ring.length];
    const [dx, dy] = [b[0] - a[0], b[1] - a[1]];
    const t = Math.min(1, Math.max(0, ((x - a[0]) * dx + (y - a[1]) * dy) / (dx * dx + dy * dy || 1)));
    least = Math.min(least, Math.hypot(a[0] + dx * t - x, a[1] + dy * t - y));
  });
  return least;
}

export interface WallContent {
  id: string;
  /** Length in the wall, mm; null for boxes and devices. */
  length: number | null;
}
/** Lines and boxes in a wall or on its surface (up to `reach` mm in front of it), boxes first. */
export function contentsOfWall(model: Model, wall: Wall, reach = 60): WallContent[] {
  const heights = wall.solids.flatMap((s) => [...s.bottom, ...s.top].map((p) => p[2]));
  const [low, high] = [Math.min(...heights), Math.max(...heights)];
  const touches = (p: P3) => p[2] >= low - 1 && p[2] <= high + 1 && wall.footprint.some((ring) => inRing(ring, p[0], p[1]) || distanceToRing(ring, p[0], p[1]) <= reach);
  // heights on a storey of unknown height fit only each other
  const comparable = (storey: string | null) => model.floating(storey) === model.floating(wall.storey);
  const boxes: WallContent[] = [];
  const lines: WallContent[] = [];
  for (const system of model.geo.systems) {
    for (const n of system.nodes as Node[]) if (!n.surface && comparable(n.room ? n.storey : null) && touches(n.position)) boxes.push({ id: n.id, length: null });
    for (const s of system.segments) {
      let inside = 0;
      const levels = model.levelsOf(s);
      for (let i = 0; i + 1 < s.polyline.length; i++) {
        if (!comparable(model.storeyIds[levels[i]]) || !comparable(model.storeyIds[levels[i + 1]])) continue;
        const [a, b] = [s.polyline[i], s.polyline[i + 1]];
        const length = Math.hypot(b[0] - a[0], b[1] - a[1], b[2] - a[2]);
        const steps = Math.max(1, Math.ceil(length / 40));
        for (let k = 0; k < steps; k++) {
          const t = (k + 0.5) / steps;
          if (touches([a[0] + (b[0] - a[0]) * t, a[1] + (b[1] - a[1]) * t, a[2] + (b[2] - a[2]) * t])) inside += length / steps;
        }
      }
      if (inside > 40) lines.push({ id: s.id, length: inside });
    }
  }
  return [...boxes, ...lines.sort((a, b) => b.length! - a.length!)];
}
