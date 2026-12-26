import { expect, test } from 'vitest';
import { solidVolume } from '../src/geometry/mesh.ts';
import { fixtureParts } from '../src/scene/fixtures.ts';

const SIZES: Record<string, number[]> = {
  'plumb:wc': [370, 540, 400], 'plumb:basin': [600, 480, 200], 'plumb:kitchen_sink': [600, 500, 200], 'plumb:bathtub': [1800, 800, 580],
  'plumb:shower': [900, 900, 40], 'plumb:washing_machine': [600, 600, 1700], 'hvac:boiler': [450, 350, 750], 'hvac:radiator': [1000, 100, 600], 'core:cooktop': [600, 520, 10], 'elec:charging_post': [400, 260, 1450], 'elec:detector': [110, 110, 55],
};

test.each(Object.entries(SIZES))('%s stays in its box and is closed', (type, size) => {
  // back at y = 500, width along x, front towards +y
  const parts = fixtureParts(type, [1000, 500, 100], [1, 0], size)!;
  expect(parts.length).toBeGreaterThan(1);
  for (const s of parts.flatMap((p) => p.solids)) expect(solidVolume(s)).toBeGreaterThan(0);
  const points = parts.filter((p) => !p.outside).flatMap((p) => p.solids).flatMap((s) => [...s.bottom, ...s.top]);
  const range = (k: number) => [Math.min(...points.map((p) => p[k])), Math.max(...points.map((p) => p[k]))];
  expect(range(0)[0]).toBeGreaterThanOrEqual(1000 - size[0] / 2 - 1);
  expect(range(0)[1]).toBeLessThanOrEqual(1000 + size[0] / 2 + 1);
  expect(range(1)[0]).toBeGreaterThanOrEqual(499);
  expect(range(1)[1]).toBeLessThanOrEqual(501 + size[1]);
  expect(range(2)[0]).toBeGreaterThanOrEqual(99);
  expect(range(2)[1]).toBeLessThanOrEqual(101 + size[2]);
});

test('bowls and taps are drawn as somebody counted them, never by the width', () => {
  const solids = (type: string, props: Record<string, unknown>, width = 1400) => fixtureParts(type, [0, 0, 0], [1, 0], [width, 480, 200], props)!;
  const taps = (parts: ReturnType<typeof solids>) => parts.filter((p) => p.outside).length;
  for (const type of ['plumb:basin', 'plumb:kitchen_sink']) {
    expect(solids(type, {})).toEqual(solids(type, { 'plumb.bowls': 1, 'plumb.taps': 1 }));
    expect(taps(solids(type, {}))).toBe(1);
    const both = solids(type, { 'plumb.bowls': 2, 'plumb.taps': 2 });
    expect(taps(both)).toBe(2);
    expect(both[1].solids).toHaveLength(2 * solids(type, {})[1].solids.length);
    for (const s of both.flatMap((p) => p.solids)) expect(solidVolume(s)).toBeGreaterThan(0);
    const reach = both.filter((p) => !p.outside).flatMap((p) => p.solids).flatMap((s) => [...s.bottom, ...s.top]).map((p) => Math.abs(p[0]));
    expect(Math.max(...reach)).toBeLessThanOrEqual(701);
  }
});

test('what has no shape of its own stays a box', () => {
  expect(fixtureParts('elec:board', [0, 0, 0], [1, 0], [300, 100, 500])).toBeNull();
});
