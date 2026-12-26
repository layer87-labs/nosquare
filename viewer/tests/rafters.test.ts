import { expect, it } from 'vitest';
import type { Geometry } from '../src/contract.ts';
import { dict } from '../src/i18n.ts';
import { Model } from '../src/model.ts';
import { raftersUnder } from '../src/rafters.ts';
import { buildParts } from '../src/scene/parts.ts';
import { readFileSync } from 'node:fs';
import { makeStyler } from '../src/scene/styles.ts';
import type { Part } from '../src/scene/batch.ts';
import { initialState } from '../src/state.ts';

const read = (): Geometry => JSON.parse(readFileSync(new URL('../../examples/detached-house/derived/geometry.json', import.meta.url), 'utf8'));

it('finds the recorded rafters below a field, with the numbers of the drawing', () => { // see TestRaftersBelowPanels in geometry/
  const geo = read();
  const found = raftersUnder(new Model(geo), geo.solar![0])!;
  expect(found.recorded).toBe(true);
  expect(found.upwards).toBe(false);
  expect(found.under).toHaveLength(14);
  found.under.forEach((x, i) => {
    expect(Math.abs(x.at - 790 - 750 * i)).toBeLessThan(1);
    expect([x.element, x.provenance]).toEqual(['e-rafters-south', 'plan']);
  });
});

it('makes no rafters up, and those of the other side do not count', () => {
  const geo = read();
  geo.elements = geo.elements.filter((e) => e.id !== 'e-rafters-south');
  expect(raftersUnder(new Model(geo), geo.solar![0])).toEqual({ recorded: false, upwards: false, under: [] });
  expect(buildParts(new Model(geo)).some((p) => p.below)).toBe(false);
  for (const lang of ['en', 'de'] as const) expect(dict[lang].solar.raftersMissing).toMatch(/Not entered|Nicht eingegeben/);
});

it('shows them through the panels only as long as the field is selected', () => {
  const model = new Model(read());
  const part = buildParts(model).filter((p) => p.below).map((p) => ({ state: 'planned', solids: [], ...p }) as unknown as Part);
  expect(part).toHaveLength(1);
  const style = (selected: string | null) => makeStyler({
    state: { ...initialState(), states: ['existing', 'planned'], sel: selected }, model, theme: 'light', level: null, traced: new Set(), hover: null, cutaway: new Set(), hidden: new Set(), lit: new Set(), overrides: new Map(), shaded: new Set(),
  })(part[0]);
  expect(style(null).visible).toBe(false);
  expect(style('e-solar-1')).toMatchObject({ visible: true, alpha: 1 });
});
