import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { type Geometry, parseGeometry } from '../src/contract.ts';
import { emptyMesh } from '../src/geometry/mesh.ts';
import { pushGutter } from '../src/geometry/tube.ts';
import { Model } from '../src/model.ts';
import { gutterFall, waterWay } from '../src/water.ts';

const load = (id: string) => new Model(parseGeometry(JSON.parse(readFileSync(new URL(`../../examples/${id}/derived/geometry.json`, import.meta.url), 'utf8'))));
const model = load('detached-house');
const way = (id: string, m = model) => waterWay(m, m.entities.get(id)!);

describe('the way of the water', () => {
  it('leads from both gutters over filter and cistern to the sprinklers and the soakaway', () => {
    const cistern = way('n-cistern')!;
    expect(cistern.from[0]).toBe('n-rain-filter');
    expect(cistern.from).toEqual(expect.arrayContaining(['n-downpipe', 'n-downpipe-north', 'n-gutter-south-end', 'n-gutter-north-end']));
    expect(cistern.to).toEqual(expect.arrayContaining(['n-pump', 'n-soakaway', 'n-valve-box', 'n-sprinkler-nw', 'n-drip-end']));
    expect(cistern.to).not.toContain('n-garden-hydrant');
    expect(cistern.roof!.area).toBeCloseTo(107.6, 1);
    expect(cistern.roof).toMatchObject({ partial: false, assumed: false });
  });
  it('counts only the roof that drains through the place', () => {
    expect(way('g-gutter-south')!.roof!.area).toBeCloseTo(53.8, 1);
    expect(way('n-downpipe-north')!.roof!.area).toBeCloseTo(53.8, 1);
    expect(way('n-gutter-south-end')!.roof).toBeNull();
  });
  it('never calls a part of the roof the most there can be', () => {
    const changed = (change: (g: Geometry) => void) => {
      const geo = structuredClone(model.geo);
      change(geo);
      return waterWay(new Model(geo), new Model(geo).entities.get('n-cistern')!)!.roof!;
    };
    const rain = (g: Geometry) => g.systems.find((s) => s.id === 'sys-rain-water')!;
    const without = (...ids: string[]) => changed((g) => {
      rain(g).segments = rain(g).segments.filter((x) => !ids.includes(x.id));
      rain(g).nodes = rain(g).nodes.filter((x) => !ids.includes(x.id));
    });
    // derive leaves out what has no place: the end of a gutter with the gutter, or a pipe on the way
    for (const roof of [without('n-gutter-north-end', 'g-gutter-north'), without('g-rain-2'), without('n-downpipe-north', 'g-downpipe-north', 'g-rain-2'),
      changed((g) => delete rain(g).segments.find((x) => x.id === 'g-gutter-north')!.catchment),
      changed((g) => rain(g).nodes.find((x) => x.id === 'n-downpipe-north')!.ports.forEach((p) => (p.role = 'inout')))]) {
      expect(roof.partial).toBe(true);
      expect(roof.area).toBeCloseTo(53.8, 1);
    }
    expect(changed((g) => (rain(g).segments[0].catchment!.provenance = 'assumed')).assumed).toBe(true);
  });
  it('knows no roof for drinking water, and no way for a cable', () => {
    const tap = way('n-garden-tap')!;
    expect(tap.roof).toBeNull();
    expect(tap.from).toContain('n-irrigation-valve');
    expect(tap.to).toEqual([]);
    expect(way('g-wallbox')).toBeNull();
  });
  it('ends where pipes run in a ring', { timeout: 30_000 }, () => { // three whole buildings
    for (const id of ['detached-house', 'office', 'terraced-house']) {
      const m = load(id);
      for (const e of m.entities.values()) {
        const w = waterWay(m, e);
        if (w) expect(new Set(w.to).size).toBe(w.to.length);
      }
    }
  });
});

describe('gutters', () => {
  it('fall towards the outlet', () => {
    const g = model.entities.get('g-gutter-south')!;
    if (g.kind !== 'segment') throw new Error('no segment');
    const fall = gutterFall(model, g.data)!;
    expect(fall.perMetre).toBeCloseTo(2.7, 1);
    expect(fall).toMatchObject({ outlet: true, uncertain: false, uneven: false });
    // drawn the other way round it still falls towards the outlet
    const turned = { ...g.data, from: g.data.to, to: g.data.from, polyline: [...g.data.polyline].reverse(), fall: { value: -30, sigma: 14.1 } };
    expect(gutterFall(model, turned)!.perMetre).toBeCloseTo(2.7, 1);
    // along the gutter, not straight across the corner
    const corner = { ...g.data, polyline: [[0, 0, 30], [5000, 0, 15], [5000, 5000, 0]] as [number, number, number][] };
    expect(gutterFall(model, corner)!.perMetre).toBeCloseTo(3, 6);
    expect(gutterFall(model, { ...corner, polyline: [[0, 0, 30], [5000, 0, -20], [5000, 5000, 0]] })!.uneven).toBe(true);
    expect(gutterFall(model, { ...g.data, fall: { value: 20, sigma: 14.1 } })!.uncertain).toBe(true);
    expect(gutterFall(model, { ...g.data, fall: undefined })).toBeNull();
  });
  it('hang below their rim and are open at the top', () => {
    const mesh = emptyMesh();
    pushGutter(mesh, [[0, 0, 100], [1000, 0, 90]], 150);
    const at = (k: number) => mesh.position.filter((_, i) => i % 3 === k);
    expect(Math.max(...at(2))).toBeCloseTo(100, 6);
    expect(Math.min(...at(2))).toBeCloseTo(90 - 75 * Math.cos(Math.PI / 14), 6); // the lowest of seven flat sides
    expect([Math.min(...at(1)), Math.max(...at(1))]).toEqual([-75, 75]);
    // seen from above, the triangles that face up lie inside, below the rim
    for (let i = 0; i < mesh.normal.length; i += 3) if (mesh.normal[i + 2] > 0.9) expect(mesh.position[i + 2]).toBeLessThan(60);
  });
});
