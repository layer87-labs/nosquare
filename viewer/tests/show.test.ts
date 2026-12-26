import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { type Geometry, type P3, parseGeometry, type Solid } from '../src/contract.ts';
import { Model } from '../src/model.ts';
import type { Part } from '../src/scene/batch.ts';
import { buildParts } from '../src/scene/parts.ts';
import { aroundShown, makeStyler, planHidden } from '../src/scene/styles.ts';
import { decodeState, encodeState, initialState, scopeShown, type ViewState } from '../src/state.ts';
import { hasFurniture } from '../src/ui/show.ts';

const read = (id: string): Geometry => JSON.parse(readFileSync(new URL(`../../examples/${id}/derived/geometry.json`, import.meta.url), 'utf8'));
const box = ([x0, y0, z0]: P3, [x1, y1, z1]: P3): Solid => ({
  role: 'body', bottom: [[x0, y0, z0], [x1, y0, z0], [x1, y1, z0], [x0, y1, z0]], top: [[x0, y0, z1], [x1, y0, z1], [x1, y1, z1], [x0, y1, z1]],
});
const house = new Model(parseGeometry(read('detached-house')));

function drawn(model: Model, patch: Partial<ViewState>, hidden: string[] = []) {
  const state = { ...initialState(), ...patch };
  const level = state.storey ? model.order.get(state.storey)! : null;
  const style = makeStyler({ state, model, theme: 'light', level, traced: new Set(), hover: null, cutaway: new Set(), hidden: new Set(hidden), lit: new Set(), overrides: new Map() });
  return buildParts(model).map((p) => ({ state: p.entity.status.state, solids: [], outside: false, ...p }) as unknown as Part).map((part) => ({ part, id: part.entity.id, style: style(part) })).filter((x) => x.style.visible);
}
const ids = (list: { id: string }[]) => new Set(list.map((x) => x.id));
/** Opens a link and writes it again. */
const again = (text: string, model = house) => encodeState(decodeState(text, model), model);

describe('the storey at ground level with its garden', () => {
  it('shows ground, paths, plants, sheds and devices outside, and keeps its rooms', () => {
    const seen = ids(drawn(house, { storey: 's-ground', garden: true }));
    for (const id of ['e-lawn', 'e-terrace', 'e-path', 'e-apple', 'e-garage', house.geo.site!.id, 'r-kitchen']) expect(seen, id).toContain(id);
    expect(seen).not.toContain('r-bedroom');
    expect(seen).not.toContain(house.geo.roofs[0].id);
  });
  it('starts without, and no other storey has one', () => {
    for (const patch of [{ storey: 's-ground' }, { storey: 's-upper', garden: true }, { storey: 's-ground', room: 'r-kitchen', garden: true }]) expect(drawn(house, patch).some((x) => x.part.outside)).toBe(false);
  });
  it('is the storey above a cellar', () => {
    const geo = read('detached-house');
    const ground = geo.storeys.find((s) => s.id === 's-ground')!;
    geo.storeys.unshift({ ...ground, id: 's-cellar', order: ground.order - 1, elevation: { ...ground.elevation, value: -2700 }, rooms: [] });
    const model = new Model(parseGeometry(geo));
    expect(model.groundLevel).toBe(1);
    expect(ids(drawn(model, { storey: 's-ground', garden: true }))).toContain('e-lawn');
    expect(ids(drawn(model, { storey: 's-cellar', garden: true }))).not.toContain('e-lawn');
  });
  it('stays in the link, on that storey alone', () => {
    expect(again('storey=s-ground&garden=1')).toBe('storey=s-ground&garden=1');
    expect(again('storey=s-upper&garden=1')).toBe('storey=s-upper');
    expect(again('garden=1')).toBe('');
    expect(scopeShown(decodeState('storey=s-ground', house), house)).toBe('house');
    expect(scopeShown(decodeState('storey=s-ground&garden=1', house), house)).toBe('all');
  });
});

describe('what stands next door', () => {
  const next = (patch: Partial<ViewState>) => drawn(house, patch).find((x) => x.id === 'e-next-door')?.style.alpha;
  it('is not there at the start', () => {
    expect(next({})).toBeUndefined();
    expect(next({ storey: 's-ground' })).toBeUndefined();
  });
  it('is as faint or solid as chosen, also around the house alone and the ground floor', () => {
    for (const patch of [{}, { scope: 'house' as const }, { storey: 's-ground' }]) {
      expect(next({ ...patch, around: 'faint' })).toBe(0.35);
      expect(next({ ...patch, around: 'solid' })).toBe(1);
      expect(next({ ...patch, around: 'off' })).toBeUndefined();
    }
    expect(next({ storey: 's-upper', around: 'solid' })).toBeUndefined();
    expect(next({ around: 'off', states: ['existing', 'planned'] })).toBeUndefined();
  });
  it('opens in older links as before', () => {
    const old = (text: string) => next(decodeState(text, house));
    expect(old('states=existing,planned')).toBe(0.35);
    expect(old('sel=e-next-door')).toBe(0.55); // as strong as whatever is selected
    expect(old('mark=e-next-door,r-kitchen')).toBe(0.55);
    expect(old('scope=house&states=existing,planned')).toBeUndefined();
    expect(old('storey=s-ground&sel=e-next-door')).toBeUndefined();
  });
  it('is off at the start of a house whose panels are there already, and a link to that is as short as before', () => {
    const geo = read('detached-house');
    for (const f of geo.solar!) f.state = 'existing';
    const model = new Model(parseGeometry(geo));
    const start = decodeState('', model);
    expect(aroundShown(start, model, null)).toBe('off');
    expect(encodeState(start, model)).toBe('');
    expect(aroundShown(decodeState('cam=1,2,3,4,5,6', model), model, null)).toBe('faint');
    expect(again('around=solid', model)).toBe('around=solid');
  });
  it('is no choice where nothing is recorded', () => {
    expect(again('around=solid', new Model(parseGeometry(read('terraced-house'))))).toBe('');
  });
});

describe('the ceiling of a storey alone', () => {
  const beamed = () => {
    const geo = read('detached-house');
    const like = geo.elements.find((e) => e.id === 'e-collar-ties')!;
    // a joist between the ceiling of the living room and the floor above, recorded with either storey
    for (const [id, storey, material] of [['e-joist', 's-ground', 'steel'], ['e-joist-above', 's-upper', undefined]] as const) {
      const y = id === 'e-joist' ? 1000 : 2000;
      geo.elements.push({ ...like, id, storey, storeys: [storey], props: material ? { 'core.material': material } : {}, solids: [box([400, y, 2520], [6700, y + 120, 2670])] });
    }
    return new Model(parseGeometry(geo));
  };
  it('has its beams, whichever storey they were recorded with, and only when asked for', () => {
    const model = beamed();
    for (const ceiling of ['off', 'beams', 'whole'] as const) {
      const seen = ids(drawn(model, { storey: 's-ground', ceiling }));
      for (const id of ['e-joist', 'e-joist-above']) expect(seen.has(id), `${id} ${ceiling}`).toBe(ceiling !== 'off');
    }
  });
  it('gives a beam the colour of its material, and grey when nobody recorded it', () => {
    const seen = drawn(beamed(), { storey: 's-ground', ceiling: 'beams' });
    const color = (id: string) => seen.find((x) => x.id === id)!.style.color;
    const [steel, unknown] = [color('e-joist'), color('e-joist-above')];
    expect(steel).not.toEqual(unknown);
    expect(Math.max(...unknown) - Math.min(...unknown)).toBeLessThan(0.06);
  });
  it('leaves rafters, purlins and ring beams to the roof and the walls', () => {
    const seen = ids(drawn(house, { storey: 's-upper', ceiling: 'beams' }));
    expect(seen).toContain('e-collar-ties');
    for (const id of ['e-rafters-south', 'e-ridge-purlin']) expect(seen).not.toContain(id);
    expect(house.ceilingBeams.has('e-ring-beam')).toBe(false);
  });
  it('is closed by the slab above, with the hole of the stairs', () => {
    const lids = (patch: Partial<ViewState>) => drawn(house, patch).filter((x) => x.part.when === 'lid');
    expect(lids({ storey: 's-ground' })).toEqual([]);
    const whole = ids(lids({ storey: 's-ground', ceiling: 'whole' }));
    expect(whole).toContain('slab-bedroom');
    expect(whole).toContain('r-kitchen');
    expect(whole).not.toContain('r-hall'); // the ceiling of the room knows nothing of the hole
    // Under a roof it cannot be seen, while walking the ceilings are there anyway.
    expect(lids({ ceiling: 'whole' })).toEqual([]);
    expect(lids({ ceiling: 'whole', view: 'walk' })).toEqual([]);
    expect(lids({ ceiling: 'whole', cover: false }).length).toBeGreaterThan(0);
    expect(lids({ ceiling: 'whole', hide: ['roofs'] }).length).toBeGreaterThan(0);
  });
  it('stays in the link', () => {
    for (const text of ['storey=s-ground&ceiling=beams', 'storey=s-ground&ceiling=whole']) expect(again(text)).toBe(text);
    expect(again('storey=s-ground&ceiling=else')).toBe('storey=s-ground');
  });
});

it('knows whether solid walls or the ground hide something planned', () => {
  expect(planHidden(house)).toBe(false); // solar panels alone
  expect(planHidden(new Model(parseGeometry(read('terraced-house'))))).toBe(true);
});

describe('the switch for furniture', () => {
  const built = { 'e-steps': 'core:step', 'e-partition': 'core:partition', 'e-screen': 'core:shower_screen', 'e-terrace-roof': 'core:terrace_roof' };
  const model = (only = false) => {
    const geo = read('detached-house');
    const shelf = geo.elements.find((x) => x.id === 'e-shelf-1')!;
    if (only) geo.elements = geo.elements.filter((x) => geo.types[x.type]?.group !== 'furniture');
    const type = (id: string, group: string) => (geo.types[id] = { ...geo.types[shelf.type], group });
    type('core:step', 'stair');
    type('core:partition', 'fixed');
    type('core:shower_screen', 'fixed');
    type('core:terrace_roof', 'outdoor');
    for (const [id, kind] of Object.entries(built)) geo.elements.push({ ...shelf, id, type: kind });
    geo.elements.push({ ...shelf, id: 'e-railing', fixed: true });
    if (!only) geo.elements.push({ ...shelf, id: 'e-folding-screen', type: 'core:partition', fixed: false });
    return new Model(parseGeometry(geo));
  };
  const stays = [...Object.keys(built), 'e-railing'];
  it('leaves what is built in', () => {
    const [on, off] = [ids(drawn(model(), {})), ids(drawn(model(), { off: ['furniture'] }))];
    for (const id of stays) expect([on.has(id), off.has(id)], id).toEqual([true, true]);
    for (const id of ['e-shelf-1', 'e-sofa-1', 'e-folding-screen']) expect([on.has(id), off.has(id)], id).toEqual([true, false]);
  });
  it('is not there in a house with nothing but built-in parts', () => {
    expect([hasFurniture(model()), hasFurniture(model(true))]).toEqual([true, false]);
  });
});
