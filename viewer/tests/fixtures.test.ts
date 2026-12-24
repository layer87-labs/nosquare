import { expect, test } from 'vitest';
import { solidVolume } from '../src/geometry/mesh.ts';
import { fixtureParts } from '../src/scene/fixtures.ts';

const SIZES: Record<string, number[]> = {
  'plumb:wc': [370, 540, 400], 'plumb:basin': [600, 480, 200], 'plumb:kitchen_sink': [600, 500, 200], 'plumb:bathtub': [1800, 800, 580],
  'plumb:shower': [900, 900, 40], 'plumb:washing_machine': [600, 600, 1700], 'hvac:boiler': [450, 350, 750], 'hvac:radiator': [1000, 100, 600], 'core:cooktop': [600, 520, 10], 'elec:charging_post': [400, 260, 1450],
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

test('what has no shape of its own stays a box', () => {
  expect(fixtureParts('elec:board', [0, 0, 0], [1, 0], [300, 100, 500])).toBeNull();
});
