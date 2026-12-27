import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { type BuildingElement, type Geometry, parseGeometry, type Status } from '../src/contract.ts';
import { Model } from '../src/model.ts';
import type { Part, Style } from '../src/scene/batch.ts';
import { buildParts } from '../src/scene/parts.ts';
import { makeStyler } from '../src/scene/styles.ts';
import { Walker } from '../src/scene/walk.ts';
import { initialState, type ViewState } from '../src/state.ts';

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
    it(`has solid lines when it is ${name}, and nothing else but a planned roof has`, () => {
      const model = load('detached-house', all(patch));
      const drawn = buildParts(model).filter((p) => p.edges?.length);
      const solid = drawn.filter((p) => p.entity.kind === 'element' && !p.dashed).map((p) => model.groupOf(p.entity));
      expect(new Set(solid)).toEqual(new Set(['furniture']));
      for (const kind of ['wall', 'node', 'stair', 'roof', 'barrier'] as const) {
        const parts = drawn.filter((p) => p.entity.kind === kind && ['wall', 'node', 'stair', 'roof', 'barrier'].includes(p.role));
        expect(parts.length, kind).toBeGreaterThan(0);
        // a roof that is only planned is shown as it is going to look, unless something about it is not known
        if (kind === 'roof' && !('determined' in patch)) expect(parts.every((p) => !p.dashed), kind).toBe(true);
        else expect(parts.filter((p) => !p.dashed).map((p) => p.entity.id), kind).toEqual([]);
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

  it('looks the same planned and existing in every view, and nothing else does', () => {
    const drawn = (state: Status['state']) => {
      const model = load('detached-house', all({ state }));
      const parts = buildParts(model).map((p) => ({ solids: [], ...p, state: p.state ?? p.entity.status.state, eCount: p.edges?.length ?? 0 }) as unknown as Part);
      return (patch: Partial<ViewState>, group: (g: string) => boolean): Style[] => {
        const style = makeStyler({ state: { ...initialState(), states: ['existing', 'planned'], ...patch }, model, theme: 'light', level: null, traced: new Set(), hover: null, cutaway: new Set(), hidden: new Set(), lit: new Set(), overrides: new Map() });
        return parts.filter((p) => p.role !== 'glass' && ['element', 'node'].includes(p.entity.kind) && p.entity.id !== patch.sel && group(model.groupOf(p.entity))).map(style);
      };
    };
    const [planned, existing] = [drawn('planned'), drawn('existing')];
    const furniture = (g: string) => g === 'furniture';
    for (const patch of [{}, { mode: 'xray' }, { mode: 'wire' }, { room: 'r-living' }, { sel: 'e-sofa-1' }, { color: 'provenance' }] as Partial<ViewState>[]) {
      expect(planned(patch, furniture), JSON.stringify(patch)).toEqual(existing(patch, furniture));
    }
    const alphas = (styles: Style[]) => new Set(styles.filter((s) => s.visible).map((s) => s.alpha));
    expect(alphas(planned({}, furniture))).toEqual(new Set([1]));
    expect(Math.max(...alphas(planned({}, (g) => !furniture(g))))).toBeLessThan(0.5);
    expect(Math.max(...alphas(drawn('removed')({ states: ['existing', 'removed'] }, furniture)))).toBeLessThan(0.5);
    // the switch for the plan still hides it
    expect(planned({ states: ['existing'] }, furniture).some((s) => s.visible)).toBe(false);
  });
});

describe('an object that is built in', () => {
  const shelf = (fixed?: boolean) => load('detached-house', (g) => { const e = g.elements.find((x) => x.id === 'e-shelf-1')!; Object.assign(e, { state: 'planned', fixed }); });
  const look = (model: Model) => {
    const e = model.entities.get('e-shelf-1')!;
    return { group: model.groupOf(e), furniture: model.isFurniture(e), dashed: buildParts(model).some((p) => p.entity.id === 'e-shelf-1' && p.dashed) };
  };
  it('is no furniture, stays when furniture is switched off and is dashed while it is planned', () => {
    expect(look(shelf())).toEqual({ group: 'furniture', furniture: true, dashed: false });
    expect(look(shelf(true))).toEqual({ group: 'fixed', furniture: false, dashed: true });
    expect(shelf(true).groups).toContain('fixed');
  });
  it('is furniture again when somebody says that it can be carried away', () => {
    const partition = load('detached-house', (g) => { const e = g.elements.find((x) => x.id === 'e-shelf-1')!; Object.assign(e, { type: 'core:partition', fixed: false }); g.types['core:partition'] = { ...g.types['core:shelf'], group: 'fixed' }; });
    expect(look(partition).group).toBe('furniture');
  });
  it('follows its type, and only a few types are part of the house', () => {
    for (const [type, group, own, builtIn] of [
      ['core:step', 'stair', 'stair', true], ['core:partition', 'fixed', 'fixed', true], ['core:terrace_roof', 'outdoor', 'outdoor', true],
      ['site:car', 'outdoor', 'fixed', false], ['core:shelf', 'furniture', 'fixed', false],
    ] as const) {
      const [plain, yes, no] = [undefined, true, false].map((fixed) => {
        const model = load('detached-house', (g) => {
          Object.assign(g.elements.find((x) => x.id === 'e-shelf-1')!, { type, fixed });
          g.types[type] = { ...g.types['core:shelf'], group };
        });
        const e = model.entities.get('e-shelf-1')!;
        return [model.groupOf(e), model.isBuiltIn(e.data as BuildingElement)];
      });
      expect(plain, type).toEqual([group, builtIn]);
      expect(yes, type).toEqual([own, true]);
      expect(no, type).toEqual(['furniture', false]);
    }
  });
  it('stands in the way of who walks through the house, and furniture does not', () => {
    const across = (patch: Partial<BuildingElement>) => {
      const model = load('detached-house', (g) => {
        const e = g.elements.find((x) => x.id === 'e-shelf-1')!;
        // 2 m wide and across the way from the passage into the living room
        Object.assign(e, { room: 'r-kitchen', position: [6600, 2200, 0], direction: [0, 1], ...patch });
        g.objects[e.object!] = { ...g.objects[e.object!], parts: [{ color: 'white', solids: [{ role: 'body', bottom: [[-1000, 0, 0], [1000, 0, 0], [1000, 100, 0], [-1000, 100, 0]], top: [[-1000, 0, 2000], [1000, 0, 2000], [1000, 100, 2000], [-1000, 100, 2000]] }] }] };
        g.types['core:partition'] = { ...g.types['core:shelf'], group: 'fixed' };
      });
      const w = new Walker(model);
      w.feet = [7600, 2200, 0];
      w.move(-2000, 0);
      return w.feet[0];
    };
    expect(across({})).toBeCloseTo(5600, 0);
    expect(across({ fixed: true })).toBeGreaterThan(6700);
    expect(across({ type: 'core:partition' })).toBeGreaterThan(6700);
    expect(across({ type: 'core:partition', fixed: false })).toBeCloseTo(5600, 0);
  });
});
