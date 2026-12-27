import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { type Geometry, type P3, parseGeometry } from '../src/contract.ts';
import { heightOn } from '../src/geometry/cover.ts';
import { triangulate } from '../src/geometry/mesh.ts';
import { inRing, Model } from '../src/model.ts';
import type { Part } from '../src/scene/batch.ts';
import { buildParts } from '../src/scene/parts.ts';
import { makeStyler } from '../src/scene/styles.ts';
import { initialState, type ViewState } from '../src/state.ts';

const read = (): Geometry => JSON.parse(readFileSync(new URL('../../examples/detached-house/derived/geometry.json', import.meta.url), 'utf8'));

/** The detached house with a yard in the garden, partly on the lawn, whose floor lies `up` above or below the terrain. */
function yard(up: number, state: 'existing' | 'planned' = 'existing'): { model: Model; ring: P3[]; ground: (x: number, y: number) => number } {
  const geo = read();
  const ground = (x: number, y: number) => {
    const f = geo.site!.terrain.facets.flatMap((f) => triangulate(f).map((t) => t.map((i) => f[i]))).find((f) => inRing(f, x, y))!;
    return heightOn(f, x, y);
  };
  // level, at the height of the ground in its middle: the garden slopes
  const z = ground(7510, -5010) + up;
  const ring: P3[] = [[5500, -7000, z], [9500, -7000, z], [9500, -3000, z], [5500, -3000, z]];
  const like = geo.rooms.find((r) => r.id === 'r-hall')!;
  geo.types['core:terrace'] = { ...geo.types['core:room'], outdoor: true };
  geo.rooms.push({ ...like, id: 'r-yard', type: 'core:terrace', state, polygon: ring.map((p) => [p[0], p[1]]), floor: { ...like.floor, facets: [ring] }, ceiling: { ...like.ceiling, kind: 'none', facets: [] } });
  return { model: new Model(parseGeometry(geo)), ring, ground };
}
type Drawn = Part & { mesh: { position: number[] }; edges?: [P3, P3][] };
function drawn(model: Model, patch: Partial<ViewState> = {}): Drawn[] {
  const style = makeStyler({ state: { ...initialState(), ...patch }, model, theme: 'light', level: null, traced: new Set(), hover: null, cutaway: new Set(), hidden: new Set(), lit: new Set(), overrides: new Map() });
  return buildParts(model).map((p) => ({ state: p.entity.status.state, solids: [], ...p }) as unknown as Drawn).filter((p) => style(p).visible);
}
const triangles = (p: Drawn) => Array.from({ length: p.mesh.position.length / 9 }, (_, i) => [0, 3, 6].map((k) => p.mesh.position.slice(i * 9 + k, i * 9 + k + 3) as P3));
const lawns = (p: Part) => p.role === 'ground' || p.role === 'area' || p.role === 'beyond';
/** Heights of the ground, and what lies on it, over a place. */
const over = (parts: Drawn[], x: number, y: number) => parts.filter(lawns).flatMap(triangles).filter((t) => inRing(t, x, y)).map((t) => heightOn(t, x, y));
const places = Array.from({ length: 81 }, (_, i): [number, number] => [5713 + (i % 9) * 447, -6787 + Math.floor(i / 9) * 447]);

describe('the ground below a yard', () => {
  for (const up of [-600, -10, 0, 10, 400]) {
    it(`does not show through a floor ${up} mm above it, and has no hole`, () => {
      const { model, ring } = yard(up);
      const parts = drawn(model);
      for (const [x, y] of places) {
        const heights = over(parts, x, y);
        expect(heights.length, `${x}, ${y}`).toBeGreaterThan(0);
        expect(Math.max(...heights), `${x}, ${y}`).toBeLessThan(ring[0][2] - 14);
      }
      for (const p of parts.filter((p) => p.role === 'area')) for (const [a, b] of p.edges ?? []) expect(inRing(ring, (a[0] + b[0]) / 2, (a[1] + b[1]) / 2)).toBe(false);
    });
  }
  it('is the same as ever where no yard lies, and where the yard is not shown', () => {
    const before = drawn(new Model(parseGeometry(read())));
    const { model } = yard(-300);
    const sorted = (parts: Drawn[], x: number, y: number) => over(parts, x, y).sort((a, b) => a - b);
    for (const [x, y] of [[2000, -6011], [9611, -5003], [7003, -9004], [14002, 11003]]) expect(sorted(drawn(model), x, y).map(Math.round)).toEqual(sorted(before, x, y).map(Math.round));
    const planned = yard(-300, 'planned').model;
    for (const parts of [drawn(model, { scope: 'plot' }), drawn(model, { hide: ['slabs'] }), drawn(planned, { states: ['existing'] })]) {
      expect(parts.filter((p) => p.entity.id === 'r-yard')).toEqual([]);
      for (const [x, y] of places) {
        const [now, then] = [sorted(parts, x, y), sorted(before, x, y)];
        expect(now.length).toBe(then.length);
        now.forEach((z, i) => expect(z).toBeCloseTo(then[i], 1));
      }
    }
    expect(Math.max(...over(drawn(planned, { states: ['existing', 'planned'] }), 7510, -5010))).toBeLessThan(yard(-300).ring[0][2]);
  });
  it('ends in a side around a sunken yard, that looks into it', () => {
    const { model, ring, ground } = yard(-600);
    const sides = drawn(model).filter((p) => p.role === 'ground').flatMap(triangles).filter((t) => t.every((p) => Math.abs(p[1] - ring[0][1]) < 1));
    expect(sides.length).toBeGreaterThan(0);
    const z = sides.flat().map((p) => p[2]);
    expect(Math.min(...z)).toBeLessThan(ring[0][2]);
    expect(Math.max(...z)).toBeCloseTo(Math.max(ground(5510, -6999), ground(9490, -6999)), -1);
    for (const [a, b, c] of sides) expect((b[2] - a[2]) * (c[0] - a[0]) - (b[0] - a[0]) * (c[2] - a[2])).toBeGreaterThan(0); // faces +y
  });
});

describe('two sunken yards side by side', () => {
  /** A at -1000 and B at -700; B begins and ends within the side of A at x 8000. */
  const model = (() => {
    const geo = read();
    const like = geo.rooms.find((r) => r.id === 'r-hall')!;
    geo.types['core:terrace'] = { ...geo.types['core:room'], outdoor: true };
    for (const [id, x0, x1, y0, y1, z] of [['r-a', 5500, 8000, -8500, -5500, -1000], ['r-b', 8000, 10500, -8000, -6000, -700]] as const) {
      const ring: P3[] = [[x0, y0, z], [x1, y0, z], [x1, y1, z], [x0, y1, z]];
      geo.rooms.push({ ...like, id, type: 'core:terrace', polygon: ring.map((p) => [p[0], p[1]]), floor: { ...like.floor, facets: [ring] }, ceiling: { ...like.ceiling, kind: 'none', facets: [] } });
    }
    return new Model(parseGeometry(geo));
  })();
  it('are closed towards the ground and towards each other over the whole side', () => {
    const parts = drawn(model);
    const side = parts.filter((p) => p.role === 'ground').flatMap(triangles).filter((t) => t.every((p) => Math.abs(p[0] - 8000) < 1));
    /** How high the side is closed at a place along it. */
    const top = (y: number) => Math.max(-Infinity, ...side.flatMap((t) => t.flatMap((p, i) => {
      const q = t[(i + 1) % 3];
      return (p[1] - y) * (q[1] - y) <= 0 && Math.abs(p[1] - q[1]) > 1 ? [p[2] + ((q[2] - p[2]) * (y - p[1])) / (q[1] - p[1])] : [];
    })));
    for (const y of [-8450, -8250, -8050, -5950, -5750, -5550]) {
      const ground = Math.max(...over(parts, 8030, y)); // the lawn beside it
      expect(top(y), `${y}`).toBeGreaterThan(ground - 40);
    }
    for (const y of [-7950, -7000, -6050]) {
      expect(top(y), `${y}`).toBeGreaterThan(-700 - 60);
      expect(top(y), `${y}`).toBeLessThan(-700); // and does not stand in front of B
    }
  });
});

describe('a room that is only planned', () => {
  it('shows its floor, slab and ceiling with the plan only', () => {
    const geo = read();
    geo.rooms.find((r) => r.id === 'r-bath')!.state = 'planned';
    const slab = geo.slabs.find((s) => s.room === 'r-bath')!.id;
    const model = new Model(parseGeometry(geo));
    const shown = (states: ViewState['states']) => drawn(model, { states, view: 'walk' }).filter((p) => p.entity.id === slab || (p.entity.id === 'r-bath' && (p.role === 'floor' || p.role === 'ceiling'))).map((p) => p.role);
    expect(shown(['existing'])).toEqual([]);
    expect(new Set(shown(['existing', 'planned']))).toEqual(new Set(['floor', 'ceiling', 'slab']));
  });
});

describe('a storey alone', () => {
  it('goes down below its lowest floor and its slab, but not to the storey beneath', () => {
    const geo = read();
    const upper = geo.storeys.find((s) => s.id === 's-upper')!.elevation.value!;
    expect(new Model(parseGeometry(read())).bottomOf(1)).toBe(upper - 400);
    const lower = (by: number, thick: number) => {
      const g = read();
      const move = (p: P3): P3 => [p[0], p[1], upper - by];
      const room = g.rooms.find((r) => r.id === 'r-bath')!;
      room.floor.facets = room.floor.facets.map((f) => f.map(move));
      for (const s of g.slabs) if (s.room === 'r-bath') for (const x of s.solids) [x.top, x.bottom] = [x.top.map(move), x.bottom.map((p): P3 => [p[0], p[1], upper - by - thick])];
      return new Model(parseGeometry(g)).bottomOf(1);
    };
    expect(lower(600, 250)).toBe(upper - 870);
    expect(lower(600, 0)).toBe(upper - 650);
    expect(lower(600, 9000)).toBe(0); // the floor beneath
    expect(lower(upper + 300, 200)).toBe(-350); // a room of this storey that lies deeper than that one
    expect(new Model(parseGeometry(read())).bottomOf(99)).toBe(-Infinity);
  });
});

describe('what closes a roof until a planned wall stands', () => {
  it('is there without the plan only', () => {
    const geo = read();
    const piece = (x: number): NonNullable<Geometry['roofs'][number]['cheeks']>[number] => {
      const ring = (z: number): P3[] => [[x, 0, z], [x + 100, 0, z], [x + 100, 900, z], [x, 900, z]];
      return { role: 'body', bottom: ring(6000), top: ring(7000) };
    };
    const at = (states: ViewState['states']) => drawn(new Model(parseGeometry(structuredClone(geo))), { states }).filter((p) => p.entity.kind === 'roof' && p.color === 'facade').map((p) => p.solids[0].bottom[0][0]);
    Object.assign(geo.roofs[0], { cheeks: [piece(1000)] });
    expect(at(['existing'])).toEqual([1000]);
    expect(at(['existing', 'planned'])).toEqual([1000]);
    Object.assign(geo.roofs[0], { cheeks_planned: [piece(2000)] });
    expect(at(['existing'])).toEqual([1000]);
    expect(at(['existing', 'planned'])).toEqual([2000]);
    Object.assign(geo.roofs[0], { cheeks_planned: [] });
    expect(at(['existing', 'planned'])).toEqual([]);
  });
});
