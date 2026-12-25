import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { type Geometry, type P3, parseGeometry } from '../src/contract.ts';
import { bentRing, closedSides, groundAndStrip, groundEnds, terrainAt } from '../src/ground.ts';
import { Model } from '../src/model.ts';
import type { PartInput } from '../src/scene/batch.ts';
import { buildParts } from '../src/scene/parts.ts';
import { makeStyler } from '../src/scene/styles.ts';
import { initialState, type ViewState } from '../src/state.ts';

const read = (id: string) => JSON.parse(readFileSync(new URL(`../../examples/${id}/derived/geometry.json`, import.meta.url), 'utf8')) as Geometry;

/** The example on an invented plot: its left side on the edge, level up to y = 17 m, behind it a bank up to 21 m. */
function plot(change: { boundary?: boolean; ground?: number; left?: number } = {}): Model {
  const geo = read('detached-house');
  const z = change.ground ?? 2000; // the lowest floor lies this deep
  const [x, x2] = [geo.building.bbox[0][0] - (change.left ?? 0), 30000];
  const [up, out] = [z + 2100, 1000];
  const ring: P3[] = [[x, -5000, z], [x2, -5000, z], [x2, 17000, z], [x2, 21000, up], [x, 21000, up], [x, 17000, z]];
  const own: P3[][] = [[ring[0], ring[1], ring[2], ring[5]], [ring[5], ring[2], ring[3], ring[4]]];
  const strip: P3[][] = ring.map((a, i) => {
    const b = ring[(i + 1) % ring.length];
    const length = Math.hypot(b[0] - a[0], b[1] - a[1]);
    const n = [((b[1] - a[1]) / length) * out, (-(b[0] - a[0]) / length) * out];
    return [[a[0] + n[0], a[1] + n[1], a[2]], [b[0] + n[0], b[1] + n[1], b[2]], b, a];
  });
  const { boundary, ...rest } = geo.site!;
  geo.site = { ...rest, areas: [], barriers: [], objects: [], trenches: [], terrain: { facets: change.boundary ? own : [...own, ...strip], determined: true, ...(change.boundary ? {} : { outline: ring }) } };
  if (change.boundary) geo.site.boundary = { ...boundary!, ring: ring.filter((p) => p[1] !== 17000), edge: ring };
  return new Model(parseGeometry(geo));
}
const beyond = (model: Model) => buildParts(model).filter((p) => p.role === 'beyond');
const corners = (p: PartInput): P3[] => Array.from({ length: p.mesh.position.length / 3 }, (_, i) => p.mesh.position.slice(i * 3, i * 3 + 3) as unknown as P3);

describe('the strip around a plot without a boundary', () => {
  it('is a piece of its own, and not the ground of the plot', () => {
    const model = plot();
    const { own, strip } = groundAndStrip(model.geo.site!);
    expect([own.length, strip.length]).toEqual([2, 6]);
    const ground = buildParts(model).find((p) => p.role === 'ground' && p.color === 'terrain')!;
    expect(Math.min(...corners(ground).map((p) => p[0]))).toBe(model.geo.building.bbox[0][0]);
    expect(beyond(model).length).toBe(2); // the strip and its sides
    expect(beyond(plot({ ground: -150 })).length).toBe(1); // no cellar
    expect(beyond(new Model(parseGeometry(read('detached-house'))))).toEqual([]);
    const office = new Model(parseGeometry(read('office')));
    expect(closedSides(office, groundEnds(office.geo.site!))).toBeNull();
  });
  it('is paler than the ground, and takes no colour that says something about the plot', () => {
    const model = plot();
    const part = { ...beyond(model)[0], state: 'existing', levels: [0], outside: true };
    const ground = { ...part, role: 'ground', color: 'terrain' };
    const style = (p: object, theme: 'light' | 'dark', state: Partial<ViewState> = {}) => makeStyler({
      state: { ...initialState(), ...state }, model, theme, level: null, traced: new Set(), hover: null, cutaway: new Set(), hidden: new Set(), lit: new Set(), overrides: new Map(),
    })(p as never);
    const sum = (c: number[]) => c[0] + c[1] + c[2];
    expect(sum(style(part, 'light').color)).toBeGreaterThan(sum(style(ground, 'light').color) * 1.2);
    expect(sum(style(part, 'dark').color)).toBeLessThan(sum(style(ground, 'dark').color) * 0.5);
    for (const state of [{ mode: 'xray' }, { earth: true }] as Partial<ViewState>[]) expect(style(part, 'light', state).alpha).toBeLessThan(style(ground, 'light', state).alpha / 2);
    for (const state of [{ color: 'provenance' }, { sel: model.geo.site!.id }] as Partial<ViewState>[]) {
      expect(style(part, 'light', state).color).toEqual(style(part, 'light').color);
      expect(style(ground, 'light', state).color).not.toEqual(style(ground, 'light').color);
    }
  });
});

describe('a cellar at the edge of the ground', () => {
  it('is covered by the sides of the ground, down to its lowest floor and up to the bend', () => {
    for (const boundary of [true, false]) {
      const model = plot({ boundary });
      const sides = corners(beyond(model).at(-1)!);
      const low = Math.min(...sides.map((p) => p[2]));
      expect(low).toBeLessThan(0);
      expect(low).toBeCloseTo(closedSides(model, groundEnds(model.geo.site!))!.down, 3);
      const left = Math.min(...sides.map((p) => p[0]));
      expect(left).toBeCloseTo(model.geo.building.bbox[0][0] - (boundary ? 60 : 1000), 3);
      const side = sides.filter((p) => Math.abs(p[0] - left) < 1);
      expect(Math.max(...side.filter((p) => p[1] <= 17000).map((p) => p[2]))).toBe(2000);
      expect(Math.max(...side.map((p) => p[2]))).toBe(4100);
    }
  });
  it('needs no sides far away from them, or without a cellar', () => {
    expect(closedSides(plot({ boundary: true, left: 900 }), groundEnds(plot({ boundary: true, left: 900 }).geo.site!))).not.toBeNull();
    const far = plot({ boundary: true, left: 9000 });
    const ends = groundEnds(far.geo.site!).filter(([p, q]) => p[0] === q[0]);
    expect(closedSides(far, ends)).toBeNull();
    const flat = plot({ boundary: true, ground: -150 });
    expect(closedSides(flat, groundEnds(flat.geo.site!))).toBeNull();
  });
  it('is covered as far as the first view looks below the edge', () => {
    // the lowest floor lies 2.45 m deep, seen up to 5.6 m behind the edge
    const side = (left: number) => {
      const model = plot({ boundary: true, left });
      return closedSides(model, groundEnds(model.geo.site!).filter(([p, q]) => p[0] === q[0] && p[0] < 0));
    };
    expect(side(5000)).not.toBeNull();
    expect(side(6500)).toBeNull();
  });
  it('has the sides in front of the wall that reaches furthest across the boundary', () => {
    for (const across of [0, 50, 60, 200]) {
      const model = plot({ boundary: true, left: -300 - across }); // the walls begin 300 mm inside the box
      const lowest = model.geo.walls.flatMap((w) => w.solids.flatMap((x) => x.bottom)).reduce((min, p) => Math.min(min, p[0]), Infinity);
      const left = Math.min(...corners(beyond(model).at(-1)!).map((p) => p[0]));
      expect(lowest - left).toBeGreaterThan(50);
      expect(lowest - left).toBeLessThan(70);
    }
  });
  it('has sides that are darker than the strip, also in the shadow of the house', () => {
    const [strip, sides] = beyond(plot());
    expect(Math.max(...sides.mesh.shade)).toBeLessThan(Math.min(...strip.mesh.shade) * 0.95);
  });
  it('is not covered when somebody cuts the building', () => {
    const model = plot();
    const part = { ...beyond(model).at(-1)!, state: 'existing', levels: [0], outside: true };
    const seen = (cutZ: number | null) => makeStyler({ state: { ...initialState(), cutZ }, model, theme: 'light', level: null, traced: new Set(), hover: null, cutaway: new Set(), hidden: new Set(), lit: new Set(), overrides: new Map() })(part as never).visible;
    expect([seen(null), seen(1000)]).toEqual([true, false]);
  });
});

describe('the outline of an area', () => {
  it('bends with the ground at the foot of a bank, and stays as it is elsewhere', () => {
    const site = plot().geo.site!;
    const [a, b, , c, d] = site.terrain.outline!;
    expect(bentRing([a, b, c, d], site.terrain.facets)).toEqual(site.terrain.outline);
    expect(terrainAt(site, [10000, 17000])).toBe(2000);
    for (const area of read('detached-house').site!.areas) expect(bentRing(area.ring, area.facets).length).toBe(area.ring.length);
  });
});
