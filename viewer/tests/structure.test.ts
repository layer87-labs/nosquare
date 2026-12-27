import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { parseGeometry } from '../src/contract.ts';
import { Model } from '../src/model.ts';
import type { Part } from '../src/scene/batch.ts';
import { buildParts, cutColor } from '../src/scene/parts.ts';
import { makeStyler, tokenColor } from '../src/scene/styles.ts';
import { decodeState, encodeState, initialState, type ViewState } from '../src/state.ts';

const load = (id: string) => new Model(parseGeometry(JSON.parse(readFileSync(new URL(`../../examples/${id}/derived/geometry.json`, import.meta.url), 'utf8'))));
const house = load('detached-house');
const old = load('terraced-house');

/** Ids of the objects of which at least one piece is drawn. */
function shown(model: Model, patch: Partial<ViewState>, level: number | null = null): Set<string> {
  const style = makeStyler({ state: { ...initialState(), ...patch }, model, theme: 'light', level, traced: new Set(), hover: null, cutaway: new Set(), hidden: new Set(), lit: new Set(), overrides: new Map() });
  const parts = buildParts(model).map((p) => ({ state: p.entity.status.state, solids: [], ...p }) as unknown as Part);
  return new Set(parts.filter((p) => style(p).visible).map((p) => p.entity.id));
}

describe('load-bearing structure', () => {
  it('alone shows members, load-bearing walls and slabs, and nothing else', () => {
    const ids = shown(house, { structure: 'only' });
    for (const id of ['e-rafters-south', 'e-ring-beam', 'e-lintel-front-door', 'w-living-hall', 'w-living-out-1', 'slab-living']) expect(ids).toContain(id);
    for (const id of ['w-study-hall', 'e-roof', 'e-stair', 'op-terrace', 'r-living', 'n-light-kitchen']) expect(house.entities.has(id) && ids.has(id)).toBe(false);
  });
  it('can be left out, which keeps the walls', () => {
    const ids = shown(house, { structure: 'none' });
    expect(ids).toContain('w-living-hall');
    expect(ids).not.toContain('e-rafters-south');
  });
  it('does not include chimneys', () => {
    const chimneys = old.geo.elements.filter((e) => e.type === 'core:chimney').map((e) => e.id);
    expect(chimneys.length).toBeGreaterThan(0);
    const only = shown(old, { structure: 'only' });
    const without = shown(old, { structure: 'none' });
    for (const id of chimneys) {
      expect(only).not.toContain(id);
      expect(without).toContain(id);
    }
    expect(shown(old, { off: ['chimney'] })).not.toContain(chimneys[0]);
  });
  it('does not cover the rooms of a storey shown alone', () => {
    const attic = shown(house, {}, 1);
    expect(attic).not.toContain('e-rafters-south');
    expect(attic).toContain('r-bedroom');
    expect(shown(house, { structure: 'only' }, 1)).toContain('e-rafters-south');
  });
  it('is part of the link', () => {
    const state = { ...initialState(), structure: 'only' as const, off: ['structure'], raw: true };
    expect(encodeState(state, house)).toBe('off=structure&structure=only&sizes=raw');
    expect(decodeState('off=structure,nonsense&structure=only&sizes=raw', house)).toEqual(state);
  });
});

describe('window over two storeys', () => {
  it('is cut at the floor between them and belongs to the rooms of both', () => {
    const frames = buildParts(house).filter((p) => p.entity.id === 'op-stair-window' && p.role === 'frame');
    expect(frames.map((p) => p.levels)).toEqual([[0], [1]]);
    const z = (k: number) => frames[k].solids!.flatMap((s) => [...s.bottom, ...s.top].map((p) => p[2]));
    expect([Math.min(...z(0)), Math.max(...z(0)), Math.min(...z(1)), Math.max(...z(1))]).toEqual([1100, 2800, 2800, 3550]);
    expect(house.entities.get('op-stair-window')!.rooms).toEqual(['r-hall', 'r-landing']);
  });
});

describe('a storey without a height', () => {
  const raw = JSON.parse(readFileSync(new URL('../../examples/detached-house/derived/geometry.json', import.meta.url), 'utf8'));
  const unknown = { value: null, sigma: null, provenance: 'assumed', determined: false };
  raw.storeys.push({ ...raw.storeys[1], id: 's-loft', name: 'Loft', order: 2, elevation: unknown, height: null, rooms: [], outline: [], outline_parts: [] });
  raw.elements.find((e: { id: string }) => e.id === 'e-rafters-south').storeys = ['s-upper', 's-loft'];
  const begun = new Model(parseGeometry(raw));

  it('takes nothing from the storeys whose height is known', () => {
    expect([0, 2700, 7000].map((z) => begun.levelAt(z))).toEqual([0, 1, 1]);
    expect(begun.floorOf(2)).toBeNull();
    expect(begun.floorAbove(0)).toBe(2800);
    expect(begun.floorAbove(1)).toBe(Infinity);
  });
  it('leaves what reaches into it whole on the storey below', () => {
    const rafters = buildParts(begun).filter((p) => p.entity.id === 'e-rafters-south');
    // once as it is, once without what lies in the surface of the roof
    expect(rafters.map((p) => [p.flush?.as, p.levels])).toEqual([['whole', [1]], ['covered', [1]]]);
    for (const p of rafters) expect(p.solids).toHaveLength(raw.elements.find((e: { id: string }) => e.id === 'e-rafters-south').solids.length);
  });
});

describe('colour of the wood', () => {
  const colorOf = (material?: string) => {
    const data = parseGeometry(JSON.parse(readFileSync(new URL('../../examples/detached-house/derived/geometry.json', import.meta.url), 'utf8')));
    data.elements.find((e) => e.id === 'e-ridge-posts')!.props = material === undefined ? {} : { 'core.material': material };
    data.materials['dark oak'] = { ...data.materials.oak, color: '#664631' };
    return buildParts(new Model(data)).find((p) => p.entity.id === 'e-ridge-posts')!.color;
  };
  it('is that of its kind, and that of wood as long as nobody named it', () => {
    expect(colorOf('dark oak')).toBe('#664631');
    expect(colorOf('oak')).toBe(house.geo.materials.oak.color);
    expect(colorOf()).toBe('wood');
  });
  it('is that of a cut face too, which stays without one as long as nobody named it', () => {
    const data = parseGeometry(JSON.parse(readFileSync(new URL('../../examples/detached-house/derived/geometry.json', import.meta.url), 'utf8')));
    data.materials['dark oak'] = { ...data.materials.oak, color: '#664631' };
    const post = data.elements.find((e) => e.id === 'e-ridge-posts')!;
    const cut = (material?: string, id = post.id) => {
      post.props = material === undefined ? {} : { 'core.material': material };
      const model = new Model(data);
      return cutColor(model, model.entities.get(id)!);
    };
    expect(cut('dark oak')).toBe('#664631');
    expect(cut()).toBeNull();
    expect(cut('dark oak', data.walls[0].id)).toBeNull();
  });
  it('is known to the light as well as to a section', () => {
    expect(tokenColor('#664631', 'light')).toEqual(tokenColor('#664631', 'dark'));
    expect(tokenColor('#664631', 'light')).not.toBeNull();
    expect(tokenColor('nonsense', 'light')).toBeNull();
  });
});
