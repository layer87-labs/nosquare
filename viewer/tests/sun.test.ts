import { readFileSync } from 'node:fs';
import { expect, it } from 'vitest';
import { parseGeometry } from '../src/contract.ts';
import { Model } from '../src/model.ts';
import type { Part } from '../src/scene/batch.ts';
import { buildParts, crossOn } from '../src/scene/parts.ts';
import { makeStyler } from '../src/scene/styles.ts';
import { initialState } from '../src/state.ts';

const model = new Model(parseGeometry(JSON.parse(readFileSync(new URL('../../examples/detached-house/derived/geometry.json', import.meta.url), 'utf8'))));
const parts = buildParts(model).filter((p) => p.entity.id === 'e-solar-1').map((p) => ({ state: 'planned', solids: [], ...p }) as unknown as Part);
const styler = (shaded: string[], theme: 'light' | 'dark' = 'light') => makeStyler({
  state: { ...initialState(), states: ['existing', 'planned'] }, model, theme, level: null, traced: new Set(), hover: null, cutaway: new Set(), hidden: new Set(), lit: new Set(), overrides: new Map(), shaded: new Set(shaded),
});

it('marks panels that lose much sun by a cross as well as a colour', () => {
  for (const theme of ['light', 'dark'] as const) {
    const style = styler(['e-solar-1 1,2', 'e-other 1,3'], theme);
    expect(parts.filter((p) => p.cross && style(p).visible).map((p) => p.panel)).toEqual(['1,2']);
    const at = (panel: string) => style(parts.find((p) => !p.cross && p.panel === panel)!);
    expect(at('1,2').color).not.toEqual(at('1,1').color);
    expect(at('1,3').color).toEqual(at('1,1').color);
  }
});
it('marks nothing as long as nothing is known', () => {
  const style = styler([]);
  expect(parts.filter((p) => p.cross)).toHaveLength(25);
  expect(parts.some((p) => p.cross && style(p).visible)).toBe(false);
  expect(parts.filter((p) => !p.cross).every((p) => style(p).visible)).toBe(true);
});
it('keeps the cross on its panel', () => {
  const panel = model.geo.solar![0].panels[0].solid;
  const strips = crossOn(panel);
  expect(strips).toHaveLength(2);
  const [low, high] = [0, 1].map((k) => [Math.min(...panel.top.map((p) => p[k])), Math.max(...panel.top.map((p) => p[k]))]);
  for (const [x, y] of strips.flatMap((s) => s.top)) {
    expect(x).toBeGreaterThanOrEqual(low[0]);
    expect(x).toBeLessThanOrEqual(low[1]);
    expect(y).toBeGreaterThanOrEqual(high[0]);
    expect(y).toBeLessThanOrEqual(high[1]);
  }
});
