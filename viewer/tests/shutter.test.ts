import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { type P3, parseGeometry, type Shutter } from '../src/contract.ts';
import { Model } from '../src/model.ts';
import type { Part } from '../src/scene/batch.ts';
import { buildParts } from '../src/scene/parts.ts';
import { makeStyler } from '../src/scene/styles.ts';
import { decodeState } from '../src/state.ts';

/** The south window of the kitchen, 1760 × 1150 at a height of 1100, with a box on the wall. */
const file = readFileSync(new URL('../../examples/detached-house/derived/geometry.json', import.meta.url), 'utf8');
const load = (change: Partial<Shutter> = {}) => {
  const raw = JSON.parse(file);
  const window = raw.openings.find((o: { id: string }) => o.id === 'op-kitchen-south');
  const across = (y: number, z: number): P3[] => [[7780, y, z], [9540, y, z], [9540, y + 180, z], [7780, y + 180, z]];
  window.shutter = {
    kind: 'roller', state: 'existing', measures: {}, curtain: window.quad_outside, assumed: ['curtain_place'],
    box_solid: { role: 'body', bottom: across(-180, 2250), top: across(-180, 2430) }, ...change,
  } satisfies Shutter;
  return new Model(parseGeometry(raw));
};
const shown = (model: Model, shut: string[], state = '') => {
  const style = makeStyler({ state: decodeState(state, model), model, theme: 'light', level: null, traced: new Set(), hover: null, cutaway: new Set(), hidden: new Set(), lit: new Set(), shut: new Set(shut), overrides: new Map() });
  return buildParts(model).filter((p) => p.role === 'shutter' || p.role === 'curtain')
    .filter((p) => style({ solids: [], outside: false, ...p, state: p.state ?? p.entity.status.state } as unknown as Part).visible).map((p) => `${p.role} ${p.entity.id}`);
};

describe('shutters', () => {
  it('hang down only where they are closed', () => {
    const model = load();
    expect(model.shutters).toEqual(['op-kitchen-south']);
    expect(shown(model, [])).toEqual(['shutter op-kitchen-south']);
    expect(shown(model, ['op-kitchen-south'])).toEqual(['shutter op-kitchen-south', 'curtain op-kitchen-south']);
    expect(shown(model, ['op-kitchen-south'], 'hide=openings')).toEqual([]);
  });
  it('are not drawn from what is not known', () => {
    expect(shown(load({ box_solid: undefined }), ['op-kitchen-south'])).toEqual(['curtain op-kitchen-south']);
    const nothing = load({ box_solid: undefined, curtain: undefined });
    expect(nothing.shutters).toEqual([]);
    expect(shown(nothing, ['op-kitchen-south'])).toEqual([]);
  });
  it('are planned where the window is there already', () => {
    const states = (kind: Partial<Shutter>) => buildParts(load(kind)).filter((p) => p.role === 'curtain').map((p) => [p.state, p.dashed]);
    expect(states({ state: 'planned' })).toEqual([['planned', true]]);
    expect(states({})).toEqual([['existing', false]]);
  });
  it('keep within the wall, behind its outer face', () => {
    const [curtain] = buildParts(load()).filter((p) => p.role === 'curtain');
    const y = curtain.solids!.flatMap((s) => [...s.bottom, ...s.top]).map((p) => p[1]);
    expect([Math.min(...y), Math.max(...y)]).toEqual([10, 30]);
  });
});
