import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { type Geometry, parseGeometry } from '../src/contract.ts';
import { Model } from '../src/model.ts';
import { PropertyColors, propertyKeys, propertyName, propertyText, REST } from '../src/properties.ts';
import type { Part } from '../src/scene/batch.ts';
import { buildParts } from '../src/scene/parts.ts';
import { makeStyler } from '../src/scene/styles.ts';
import { decodeState, encodeState, initialState } from '../src/state.ts';
import { Format } from '../src/units.ts';

function load(change?: (g: Geometry) => void): Model {
  const g = parseGeometry(JSON.parse(readFileSync(new URL('../../examples/detached-house/derived/geometry.json', import.meta.url), 'utf8')));
  change?.(g);
  return new Model(g);
}
const opening = (g: Geometry, id: string) => g.openings.find((o) => o.id === id)!;

describe('free objects', () => {
  const parts = buildParts(load());
  const box = (id: string) => {
    const points = parts.filter((p) => p.entity.id === id).flatMap((p) => p.solids!.flatMap((s) => [...s.bottom, ...s.top]));
    return [0, 1, 2].flatMap((k) => [Math.min(...points.map((p) => p[k])), Math.max(...points.map((p) => p[k]))]);
  };
  it('stand where the file says, with the shape they share', () => {
    expect(box('e-corner-bench-1').map(Math.round)).toEqual([6965, 8765, 3155, 4155, 0, 900]);
  });
  it('are left out without furniture', () => {
    const model = load();
    const state = decodeState('off=furniture', model);
    const style = makeStyler({ state, model, theme: 'light', level: null, traced: new Set(), hover: null, cutaway: new Set(), hidden: new Set(), lit: new Set(), overrides: new Map() });
    const shown = buildParts(model).filter((p) => style({ state: p.entity.status.state, solids: [], ...p } as unknown as Part).visible).map((p) => p.entity.id);
    expect(shown).not.toContain('e-corner-bench-1');
    expect(shown).toContain('e-ring-beam');
  });
});

describe('properties', () => {
  const model = load((g) => {
    opening(g, 'op-kitchen-south').props['core.glazing'] = 'double';
    opening(g, 'op-kitchen-east').props['core.glazing'] = null;
    opening(g, 'op-kitchen-east').props['my.paint'] = 'peeling';
    g.properties['core.glazing'].choices!.double = { en: 'Double', de: 'Zweifach' };
  });
  it('are listed, those of the owner last', () => {
    const keys = propertyKeys(model);
    expect(keys).toContain('core.u_value');
    expect(keys).not.toContain('core.sashes');
    expect(keys.findIndex((k) => !k.startsWith('core.'))).toBe(keys.filter((k) => k.startsWith('core.')).length);
    expect(keys).toContain('my.paint');
  });
  it('read like text of the language', () => {
    const [de, en] = [new Format('m', 'de'), new Format('m', 'en')];
    const text = (key: string, value: unknown, f: Format) => propertyText(model.geo.properties[key], value, f.lang, f);
    expect(propertyName(model, 'core.glazing', 'de')).toBe('Verglasung');
    expect(text('core.glazing', 'double', de)).toBe('Zweifach');
    expect(text('core.u_value', 0.9, de)).toBe('0,9 W/(m²K)');
    expect(text('core.u_value', 0.9, en)).toBe('0.9 W/(m²K)');
    expect(text('core.glazing', null, de)).toBe('nicht erfasst');
    expect(text('my.paint', 'peeling', de)).toBe('peeling');
  });
  it('put objects into groups by value; those that say nothing are not recorded', () => {
    const colors = new PropertyColors(model, 'core.glazing');
    const of = (id: string) => colors.of(model.entities.get(id)!)?.id;
    expect(of('op-kitchen-south')).toBe('double');
    expect(of('op-kitchen-east')).toBe('?');
    expect(of('op-front-door')).toBe('?');
    expect(of('w-living-hall')).toBeUndefined();
    expect(colors.buckets.find((b) => b.id === 'double')!.count).toBe(1);
  });
  it('gather rare values in one group', () => {
    const many = load((g) => g.openings.forEach((o, i) => (o.props['my.number'] = i)));
    const { buckets } = new PropertyColors(many, 'my.number');
    expect(buckets).toHaveLength(9);
    expect(buckets.at(-1)).toMatchObject({ id: REST, count: many.geo.openings.length - 8 });
  });
  it('fade everything else when one value is picked, which the link keeps', () => {
    const state = { ...initialState(), color: 'core.glazing', value: 'double' };
    expect(encodeState(state, model)).toBe('color=core.glazing&value=double');
    expect(decodeState('color=core.glazing&value=double', model)).toEqual(state);
    expect(decodeState('color=core.glazing&value=purple', model).value).toBeNull();
    expect(decodeState('color=my.unknown&value=double', model).color).toBe('natural');
    const style = makeStyler({ state, model, theme: 'light', level: null, traced: new Set(), hover: null, cutaway: new Set(), hidden: new Set(), lit: new Set(), overrides: new Map() });
    const alpha = (id: string, role: string) => style({ entity: model.entities.get(id)!, role, color: 'frame', levels: [0], state: 'existing', solids: [] } as unknown as Part).alpha;
    expect(alpha('op-kitchen-south', 'frame')).toBe(1);
    expect(alpha('op-kitchen-east', 'frame')).toBeLessThan(0.1);
    expect(alpha('w-living-hall', 'wall')).toBeLessThan(0.1);
  });
});

describe('marks', () => {
  const model = load();
  const looks = (view: string) => {
    const style = makeStyler({ state: decodeState(view, model), model, theme: 'light', level: null, traced: new Set(), hover: null, cutaway: new Set(), hidden: new Set(), lit: new Set(), overrides: new Map() });
    return (id: string) => style(buildParts(model).map((p) => ({ state: p.entity.status.state, solids: [], ...p }) as unknown as Part).find((p) => p.entity.id === id && p.role !== 'glass')!);
  };
  it('let several objects stand out and everything else step back', () => {
    const look = looks('mark=op-kitchen-south,op-kitchen-east');
    expect([look('op-kitchen-south').highlight, look('op-kitchen-east').highlight, look('op-living-south').highlight]).toEqual([true, true, false]);
    expect(look('op-living-south').alpha).toBeLessThanOrEqual(0.08);
    expect(looks('')('op-living-south').alpha).toBe(1);
  });
  it('are part of a link; ids that do not exist are dropped', () => {
    expect(encodeState(decodeState('mark=op-kitchen-south,op-none', model), model)).toBe('mark=op-kitchen-south');
  });
});
