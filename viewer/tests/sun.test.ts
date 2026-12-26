import { readFileSync } from 'node:fs';
import { expect, it } from 'vitest';
import { type P3, parseGeometry } from '../src/contract.ts';
import { Model } from '../src/model.ts';
import type { Part } from '../src/scene/batch.ts';
import { buildParts, crossOn, PANEL_GAP } from '../src/scene/parts.ts';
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

it('draws a panel off the roof, in its place seen from above, with a frame around the glass', () => {
  const frame = parts.filter((p) => p.color === 'solar_frame');
  const glass = parts.filter((p) => p.color === 'solar' && !p.cross);
  expect(frame).toHaveLength(1); // one mesh for the whole field
  expect(glass).toHaveLength(25);
  model.geo.solar![0].panels.forEach(({ solid }, i) => {
    const drawn = glass[i].solids[0];
    drawn.bottom.forEach((p, k) => {
      expect(p.slice(0, 2)).toEqual(solid.bottom[k].slice(0, 2));
      expect((p[2] - solid.bottom[k][2]) * Math.cos((38.7 * Math.PI) / 180)).toBeCloseTo(PANEL_GAP, 0);
    });
  });
});
it('leaves the recorded panels as they are, so that no number changes', () => {
  const file = JSON.parse(readFileSync(new URL('../../examples/detached-house/derived/geometry.json', import.meta.url), 'utf8'));
  expect(model.geo.solar).toEqual(file.solar);
});
it('stands off a wall away from it', () => {
  const geo = structuredClone(model.geo);
  const [x, z] = [1000, 2000];
  const ring = (y: number): P3[] => [[x, y, z], [x + 1000, y, z], [x + 1000, y, z + 1700], [x, y, z + 1700]];
  geo.solar![0].panels = [{ row: 1, column: 1, solid: { role: 'body', bottom: ring(0), top: ring(-40) } }];
  const drawn = buildParts(new Model(geo)).find((p) => p.entity.id === 'e-solar-1' && p.solids?.length)!.solids![0];
  expect(drawn.bottom.map((p) => p.map(Math.round))).toEqual(ring(-PANEL_GAP));
});
it('has whole cells that fill the glass of every panel', () => {
  const cells = (parts.find((p) => p.color === 'solar' && !p.cross) as unknown as { cells: number[]; mesh: { position: number[] } });
  expect(cells.cells).toHaveLength((cells.mesh.position.length / 3) * 2);
  expect([Math.max(...cells.cells.filter((_, i) => i % 2 === 0)), Math.max(...cells.cells.filter((_, i) => i % 2 === 1))]).toEqual([6, 9]);
  expect(parts.filter((p) => p.color === 'solar_frame').every((p) => !(p as unknown as { cells?: number[] }).cells)).toBe(true);
});
it('looks solid when it is planned, and is there with the plan only', () => {
  const style = styler([]);
  for (const p of parts.filter((x) => !x.cross)) expect([style(p).visible, style(p).alpha]).toEqual([true, 1]);
  expect(parts.some((p) => (p as unknown as { dashed?: boolean }).dashed)).toBe(false);
  const today = makeStyler({ state: initialState(), model, theme: 'light', level: null, traced: new Set(), hover: null, cutaway: new Set(), hidden: new Set(), lit: new Set(), overrides: new Map() });
  expect(parts.some((p) => today(p).visible)).toBe(false);
});
it('turns the crosses to whoever looks at the panel', () => {
  const [glass, cross] = [parts.find((p) => p.panel === '1,1' && !p.cross)!, parts.find((p) => p.panel === '1,1' && p.cross)!].map((p) => (p as unknown as { mesh: { normal: number[] } }).mesh.normal);
  for (let i = 0; i < cross.length; i += 3) expect(cross[i] * glass[0] + cross[i + 1] * glass[1] + cross[i + 2] * glass[2]).toBeGreaterThan(0.99);
});
