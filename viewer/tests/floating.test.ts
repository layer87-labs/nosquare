import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { parseGeometry } from '../src/contract.ts';
import { contentsOfWall, sharesOf } from '../src/disciplines.ts';
import { Model } from '../src/model.ts';
import { buildParts } from '../src/scene/parts.ts';
import { HIDDEN, type Part } from '../src/scene/batch.ts';
import { Walker } from '../src/scene/walk.ts';
import { makeStyler } from '../src/scene/styles.ts';
import { initialState } from '../src/state.ts';

const read = (id: string) => JSON.parse(readFileSync(new URL(`../../examples/${id}/derived/geometry.json`, import.meta.url), 'utf8'));

/** The building as it is derived when nobody has measured how high a storey lies: a number that means nothing instead. */
function floating(id: string, storey: string, leftover: number) {
  const raw = read(id);
  const s = raw.storeys.find((x: { id: string }) => x.id === storey);
  const by = leftover - s.elevation.value;
  s.elevation = { value: null, sigma: null, provenance: 'assumed', determined: false };
  s.height = null;
  const rooms = new Set(raw.rooms.filter((r: { storey: string }) => r.storey === storey).map((r: { id: string }) => r.id));
  const moved = new Set<string>();
  const move = (p: number[]) => { p[2] = Math.round((p[2]! + by) * 10) / 10; };
  for (const p of raw.points) if (rooms.has(p.room)) moved.add(p.id);
  for (const w of raw.walls) if (w.storey === storey) for (const x of w.solids) [...x.bottom, ...x.top].forEach(move);
  for (const r of raw.rooms) if (r.storey === storey) for (const f of [...r.floor.facets, ...r.ceiling.facets]) f.forEach(move);
  for (const y of raw.systems) for (const n of y.nodes) if (rooms.has(n.room)) { moved.add(n.id); move(n.position); }
  for (const y of raw.systems) {
    for (const g of y.segments) {
      const at = [g.from.split('/')[0], ...g.points.slice(1, -1), g.to.split('/')[0]];
      g.polyline.forEach((p: number[], i: number) => { if (moved.has(at[i])) move(p); });
    }
  }
  return parseGeometry(raw);
}

describe.each([['terraced-house', 's-attic'], ['terraced-house', 's-upper'], ['detached-house', 's-upper'], ['office', 's-level-2']])('%s with nobody knowing how high %s lies', { timeout: 30_000 }, (id, storey) => {
  const known = new Model(parseGeometry(read(id)));
  const model = new Model(floating(id, storey, -927));
  const level = model.storeyIds.indexOf(storey);
  const segments = model.geo.systems.flatMap((s) => s.segments);
  const before = new Map(known.geo.systems.flatMap((s) => s.segments).map((g) => [g.id, g]));

  it('leaves its lines where they are', () => {
    const roomed = new Set(known.geo.systems.flatMap((s) => s.nodes).filter((n) => n.room).map((n) => n.id)); // gutters hang on the roof
    const within = segments.filter((g) => roomed.has(g.from.split('/')[0]!) && known.levelsOf(before.get(g.id)!).every((l) => l === level));
    expect(within.length).toBeGreaterThan(0);
    for (const g of within) {
      expect(model.levelsOf(g).every((l) => l === level), g.id).toBe(true);
      expect(model.entities.get(g.id)!.rooms, g.id).toEqual(known.entities.get(g.id)!.rooms);
      expect(sharesOf(model, g).map((s) => [s.storey, s.room]), g.id).toEqual(sharesOf(known, before.get(g.id)!).map((s) => [s.storey, s.room]));
    }
    const parts = new Map(buildParts(model).filter((p) => p.role === 'tube').map((p) => [p.entity.id, p]));
    for (const g of within.filter((g) => parts.has(g.id))) expect(parts.get(g.id)!.levels, g.id).toEqual([level]);
  });
  it('counts no metres of the way up that nobody has measured', () => {
    for (const g of segments) {
      const flat = g.polyline.slice(1).reduce((sum, p, i) => sum + Math.hypot(p[0] - g.polyline[i]![0], p[1] - g.polyline[i]![1]), 0);
      const total = sharesOf(model, g).reduce((sum, s) => sum + s.length, 0);
      const was = sharesOf(known, before.get(g.id)!).reduce((sum, s) => sum + s.length, 0);
      expect(total, g.id).toBeLessThanOrEqual(was + 1);
      expect(total, g.id).toBeGreaterThanOrEqual(flat - 1);
    }
  });
  it('says of which lines nobody knows the length', () => {
    const open = segments.filter((g) => !model.lengthKnown(g));
    expect(open.length).toBeGreaterThan(0);
    for (const g of segments) {
      expect(known.lengthKnown(before.get(g.id)!), g.id).toBe(true);
      expect(sharesOf(model, g).some((s) => s.open), g.id).toBe(open.includes(g));
      if (model.levelsOf(g).every((l) => l !== level)) expect(open, g.id).not.toContain(g);
    }
  });
  it('draws no way up that nobody has measured', () => {
    const tubes = buildParts(model).filter((p) => p.role === 'tube' && !p.outside);
    const shown = new Set(tubes.map((p) => p.entity.id));
    const leading = segments.filter((g) => shown.has(g.id) && model.levelsOf(g).includes(level) && model.levelsOf(g).some((l) => l !== level));
    expect(leading.length).toBeGreaterThan(0);
    for (const p of tubes.filter((p) => p.levels.includes(level))) {
      // one that passes on its way from the floor below to the one above belongs to neither
      if (p.lineLevels!.includes(level)) expect(p.levels, p.entity.id).toEqual([level]);
    }
    for (const g of leading) {
      const own = tubes.filter((p) => p.entity.id === g.id);
      expect(own.length, g.id).toBeGreaterThan(1);
      expect(own.every((p) => p.mesh.position.length > 0), g.id).toBe(true);
    }
  });
  it('is shown without that storey, and the storey alone', () => {
    const shown = (m: Model, at: number | null) => {
      const state = { ...initialState(), systems: m.geo.systems.map((s) => s.id) };
      const style = makeStyler({ state, model: m, theme: 'light', level: at, traced: new Set(), hover: null, cutaway: new Set(), hidden: new Set(), lit: new Set(), overrides: new Map() });
      return buildParts(m).filter((p) => style({ state: 'existing', ...p } as unknown as Part) !== HIDDEN).map((p) => p.entity);
    };
    expect(known.leftOut).toEqual([]);
    expect(model.leftOut).toEqual([storey]);
    const [whole, before] = [shown(model, null), shown(known, null)];
    expect(whole.filter((e) => ['wall', 'room', 'opening', 'slab'].includes(e.kind) && e.storey === storey)).toEqual([]);
    const others = (list: typeof whole) => new Set(list.filter((e) => ['wall', 'room', 'opening', 'slab', 'roof'].includes(e.kind) && (e.kind === 'roof' || e.storey !== storey)).map((e) => e.id));
    expect(others(whole)).toEqual(others(before));
    expect(others(whole).size).toBeGreaterThan(0);
    expect(shown(model, level).some((e) => e.kind === 'wall' && e.storey === storey)).toBe(true);
  });
  it('is walked without that storey, and the storey alone', () => {
    const lying = new Model(floating(id, storey, 0)); // its floor would lie on that of the ground floor
    const seen = (m: Model, at: string | null) => {
      const state = { ...initialState(), view: 'walk' as const, storey: at, systems: m.geo.systems.map((s) => s.id) };
      const style = makeStyler({ state, model: m, theme: 'light', level: m.walkAlone(null, at), traced: new Set(), hover: null, cutaway: new Set(), hidden: new Set(), lit: new Set(), overrides: new Map() });
      return buildParts(m).filter((p) => style({ state: 'existing', ...p } as unknown as Part) !== HIDDEN).map((p) => p.entity);
    };
    expect(known.walkAlone(null, storey)).toBe(null);
    expect(known.walkStart(null, null)!.id).toBe(lying.walkStart(null, null)!.id);
    const solid = (list: ReturnType<typeof seen>) => new Set(list.filter((e) => ['wall', 'room', 'opening', 'slab', 'roof', 'stair'].includes(e.kind)).map((e) => e.id));
    const on = (m: Model, ids: Set<string>) => [...ids].filter((x) => m.entities.get(x)!.storey === storey);
    const [house, alone] = [solid(seen(lying, null)), solid(seen(lying, storey))];
    expect(on(lying, house).filter((x) => lying.entities.get(x)!.kind !== 'roof')).toEqual([]); // a roof has a height of its own
    expect(house.size).toBeGreaterThan(0);
    expect(alone.size).toBeGreaterThan(0);
    expect(on(lying, alone).length).toBe(alone.size); // no roof and nothing of another storey
    // floors and walls: those of the storey one is on, wherever one stands
    const [was, is, upstairs] = [new Walker(known), new Walker(lying), new Walker(lying)];
    upstairs.stayOn(lying.walkAlone(null, storey));
    let floors = 0;
    for (const r of known.geo.rooms) {
      const at = (r.storey === storey ? 0 : known.storey(r.storey)!.elevation.value!);
      const { feet } = was.placeIn(r);
      if (r.storey === storey) {
        const height = known.storey(storey)!.elevation.value!;
        if ((was.groundAt(feet[0], feet[1], height) ?? 0) < height - 100) continue; // a shaft or the hole of a stair
        expect(is.groundAt(feet[0], feet[1], height) ?? 0, r.id).toBeLessThan(height - 100); // at most the last tread of a stair
        expect(upstairs.groundAt(feet[0], feet[1], 0), r.id).not.toBe(null);
        floors++;
        continue;
      }
      if (at > feet[2] + 1 || feet[2] > known.storey(storey)!.elevation.value! - 600) continue;
      for (const [dx, dy] of [[9000, 0], [-9000, 0], [0, 9000], [0, -9000]]) {
        was.feet = [...feet]; is.feet = [...feet];
        was.move(dx!, dy!); is.move(dx!, dy!);
        expect(is.feet, `${r.id} ${dx} ${dy}`).toEqual(was.feet);
      }
    }
    expect(floors).toBeGreaterThan(0);
  });
  it('is walked alone on its own floor, wherever that starts', () => {
    for (const start of [0, -927, -2268, 332]) {
      const m = new Model(floating(id, storey, start));
      const walker = new Walker(m);
      walker.stayOn(m.walkAlone(null, storey));
      let floors = 0;
      for (const r of m.geo.rooms.filter((r) => r.storey === storey && r.floor.facets.length > 0)) {
        const { feet } = walker.placeIn(r);
        const floor = r.floor.facets.flat().map((p) => p[2]!);
        expect(feet[2], `${r.id} ${start}`).toBeGreaterThanOrEqual(Math.min(...floor) - 1);
        if (walker.groundAt(feet[0], feet[1], feet[2]) === null) continue; // the hole of a stair
        expect(feet[2], `${r.id} ${start}`).toBeLessThanOrEqual(Math.max(...floor) + 1);
        const from = [...feet];
        const moved = [[300, 0], [-300, 0], [0, 300], [0, -300]].some(([dx, dy]) => {
          walker.feet = [from[0]!, from[1]!, from[2]!];
          walker.move(dx!, dy!);
          return walker.feet[0] !== from[0] || walker.feet[1] !== from[1];
        });
        expect(moved, `${r.id} ${start}`).toBe(true);
        floors++;
      }
      expect(floors).toBeGreaterThan(0);
    }
    const bare = known.geo.rooms.find((r) => r.storey === storey)!;
    const m = new Model(floating(id, storey, -927));
    expect(Number.isFinite(new Walker(m).placeIn({ ...bare, floor: { ...bare.floor, facets: [] } }).feet[2])).toBe(true);
  });
  it('finds nothing in the walls of another storey', () => {
    const every = Math.ceil(model.geo.walls.length / 20); // of the office only some
    for (const wall of model.geo.walls.filter((_, i) => i % every === 0)) {
      const was = contentsOfWall(known, known.geo.walls.find((w) => w.id === wall.id)!);
      const is = contentsOfWall(model, wall);
      const ids = new Set(was.map((x) => x.id));
      for (const x of is) expect(ids.has(x.id), `${wall.id} ${x.id}`).toBe(true);
    }
  });
});

describe('a found line on a storey without a height', () => {
  it('is on that storey', () => {
    const raw = floating('terraced-house', 's-attic', -927) as unknown as { found: unknown[] };
    const at = (z: number) => ({ p: [2000, 2000, z], storey: 's-attic', room: 'r-studio', wall: null, joined: z < -500, floor: -927, top: 1323, height_known: true });
    raw.found = [{ id: 'found-1', number: 1, kind: 'cable', live: 'unknown', points: [at(-627), at(573)] }];
    const model = new Model(parseGeometry(raw));
    expect(buildParts(model).filter((p) => p.role === 'found').map((p) => p.levels)).toEqual([[2]]);
  });
});
