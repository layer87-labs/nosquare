import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { parseGeometry } from '../src/contract.ts';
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
    expect(cistern.roof).toBeCloseTo(107.6, 1);
  });
  it('counts only the roof that drains through the place', () => {
    expect(way('g-gutter-south')!.roof).toBeCloseTo(53.8, 1);
    expect(way('n-downpipe-north')!.roof).toBeCloseTo(53.8, 1);
    expect(way('n-gutter-south-end')!.roof).toBeNull();
  });
  it('knows no roof for drinking water, and no way for a cable', () => {
    const tap = way('n-garden-tap')!;
    expect(tap.roof).toBeNull();
    expect(tap.from).toContain('n-irrigation-valve');
    expect(tap.to).toEqual([]);
    expect(way('g-wallbox')).toBeNull();
  });
  it('ends where pipes run in a ring', () => {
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
    expect(gutterFall(g.data)).toBeCloseTo(2.7, 1);
    expect(gutterFall({ ...g.data, polyline: [[0, 0, 100], [5000, 0, 100]] })).toBeNull();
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
