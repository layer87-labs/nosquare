import { expect, it } from 'vitest';
import type { Geometry } from '../src/contract.ts';
import { dict } from '../src/i18n.ts';
import { Model } from '../src/model.ts';
import { linesOf, raftersUnder, spacing } from '../src/rafters.ts';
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
  expect(raftersUnder(new Model(geo), geo.solar![0])).toEqual({ recorded: false, upwards: false, under: [], askew: [], rows: [] });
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

// The cases and what is to be found come from geometry/underpanels_cases_test.go: both sides have to agree on them.
interface Case {
  name: string;
  field: string;
  geometry: Pick<Geometry, 'roofs' | 'solar' | 'elements'>;
  want: {
    recorded: boolean; along: number; askew?: string[]; planned: number;
    under: { number: number; element: string; at: number; from: number; to: number; ends?: number[]; basis: string; state: string }[];
    usual: { length: number }[] | null; wide: { length: number }[] | null;
    rows: { numbers: number[]; steps: { length: number; basis: string; between?: number }[] }[] | null;
  };
}
const cases: Case[] = JSON.parse(readFileSync(new URL('../../geometry/testdata/rafters-below-panels.json', import.meta.url), 'utf8'));

it.each(cases.map((c) => [c.name, c] as const))('finds the same as the drawing: %s', (_, c) => {
  const geo = { ...read(), ...c.geometry };
  const found = raftersUnder(new Model(geo), geo.solar!.find((f) => f.id === c.field)!)!;
  const near = (a: number, b: number) => expect(Math.abs(a - b), `${a} and ${b}`).toBeLessThan(0.35);
  expect([found.recorded, found.upwards, found.askew.sort(), linesOf(found.under).filter((l) => l.planned).length]).toEqual([c.want.recorded, c.want.along === 1, (c.want.askew ?? []).sort(), c.want.planned]);
  expect(found.under.map((x) => [x.number, x.element, x.provenance, !!x.ends])).toEqual(c.want.under.map((x) => [x.number, x.element, x.basis, !!x.ends]));
  found.under.forEach((x, i) => {
    const w = c.want.under[i];
    for (const [a, b] of [[x.at, w.at], [x.from, w.from], [x.to, w.to], ...(x.ends ?? []).map((v, k) => [v, w.ends![k]])]) near(a, b);
  });
  const rows = c.want.rows ?? [];
  expect(found.rows.map((r) => [r.numbers, r.steps.map((s) => [s.basis, s.between])])).toEqual(rows.map((r) => [r.numbers, r.steps.map((s) => [s.basis, s.between ?? 0])]));
  const { usual, wide } = spacing(found.rows);
  for (const [got, want] of [[usual, c.want.usual ?? []], [wide, c.want.wide ?? []]] as const) {
    expect(got).toHaveLength(want.length);
    got.forEach((s, i) => near(s.length, want[i].length));
  }
  found.rows.forEach((r, i) => r.steps.forEach((s, k) => near(s.length, rows[i].steps[k].length)));
});
