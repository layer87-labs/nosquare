import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { type Geometry, parseGeometry, type Status } from '../src/contract.ts';
import { Model } from '../src/model.ts';
import { buildParts } from '../src/scene/parts.ts';

const load = (id: string, change: (g: Geometry) => void) => {
  const g = parseGeometry(JSON.parse(readFileSync(new URL(`../../examples/${id}/derived/geometry.json`, import.meta.url), 'utf8')));
  change(g);
  return new Model(g);
};

/** Sets the state of everything the house and its plot consist of. */
const all = (patch: Partial<Status>) => (g: Geometry) => {
  const site = g.site;
  for (const x of [...g.rooms, ...g.walls, ...g.openings, ...g.slabs, ...g.roofs, ...g.stairs, ...g.elements, ...g.systems.flatMap((s) => [...s.nodes, ...s.segments]), ...(site ? [...site.areas, ...site.barriers, ...site.objects] : [])])
    Object.assign(x, patch);
};

const dashed = (model: Model, want: (type: string) => boolean) =>
  new Set(buildParts(model).filter((p) => p.edges?.length && want(p.entity.type)).map((p) => p.dashed ?? false));

describe('furniture', () => {
  for (const [name, patch] of [
    ['planned', { state: 'planned' }],
    ['in a room that is not measured', { determined: false }],
    ['planned in a room that is not measured', { state: 'planned', determined: false }],
  ] as const) {
    it(`has solid lines when it is ${name}, and nothing else has`, () => {
      const model = load('detached-house', all(patch));
      const drawn = buildParts(model).filter((p) => p.edges?.length);
      const solid = drawn.filter((p) => p.entity.kind === 'element' && !p.dashed).map((p) => model.groupOf(p.entity));
      expect(new Set(solid)).toEqual(new Set(['furniture']));
      for (const kind of ['wall', 'node', 'stair', 'roof', 'barrier'] as const) {
        const parts = drawn.filter((p) => p.entity.kind === kind && ['wall', 'node', 'stair', 'roof', 'barrier'].includes(p.role));
        expect(parts.length, kind).toBeGreaterThan(0);
        expect(parts.filter((p) => !p.dashed).map((p) => p.entity.id), kind).toEqual([]);
      }
    });
  }

  it('has solid lines on the plot, too', () => {
    const model = load('detached-house', (g) => {
      const [at] = g.site!.objects;
      g.site!.objects.push({ ...at, id: 'e-garden-table', direction: [1, 0], type: 'core:table', object: g.elements.find((x) => x.type === 'core:table')!.object, state: 'planned', determined: false });
    });
    const own = buildParts(model).filter((p) => p.entity.id === 'e-garden-table' && p.edges?.length);
    expect(new Set(own.map((p) => p.dashed))).toEqual(new Set([false]));
  });

  it('that was removed stays dashed', () => {
    const model = load('detached-house', all({ state: 'removed' }));
    expect(dashed(model, (type) => type === 'core:bed')).toEqual(new Set([true]));
  });

  it('goes by the group of its type, not by a template or a name', () => {
    const model = load('detached-house', (g) => {
      const bed = g.elements.find((x) => x.type === 'core:bed')!;
      g.elements.push({ ...bed, id: 'e-own', type: 'core:object', state: 'planned' }, { ...bed, id: 'e-beside', type: 'core:planter', state: 'planned' });
      g.types['core:object'] = { ...g.types['core:bed'] };
      g.types['core:planter'] = { ...g.types['core:bed'], group: 'outdoor' };
    });
    const parts = buildParts(model);
    const of = (id: string) => new Set(parts.filter((p) => p.entity.id === id).map((p) => p.dashed));
    expect(of('e-own')).toEqual(new Set([false]));
    expect(of('e-beside')).toEqual(new Set([true]));
  });
});
