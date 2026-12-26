import { readFileSync } from 'node:fs';
import { expect, test } from 'vitest';
import { type DoorGlass, type Opening, parseGeometry } from '../src/contract.ts';
import { openingParts } from '../src/geometry/opening.ts';
import { solidVolume } from '../src/geometry/mesh.ts';

const geo = parseGeometry(JSON.parse(readFileSync(new URL('../../examples/detached-house/derived/geometry.json', import.meta.url), 'utf8')));
const door = geo.openings.find((o) => o.id === 'op-study-door')!;
const parts = (glass?: DoorGlass) => openingParts({ ...door, glass } as Opening);
const volume = (solids: ReturnType<typeof parts>['leafClosed']) => solids.reduce((sum, s) => sum + solidVolume(s), 0);

test('a door without a pane, or with one of unknown size, is one closed leaf', () => {
  for (const glass of [undefined, { kind: 'part' } as DoorGlass]) {
    expect(parts(glass).leafClosed).toHaveLength(1);
    expect(parts(glass).paneClosed).toHaveLength(0);
  }
});

test('the leaf is cut out around its pane, open and closed', () => {
  const whole = parts();
  const { leafClosed, leafOpen, paneClosed, paneOpen } = parts({ kind: 'part', panes: [[200, 600, 600, 1800]] });
  expect(paneClosed).toHaveLength(1);
  for (const s of [...leafClosed, ...paneClosed]) expect(solidVolume(s)).toBeGreaterThan(0);
  expect(volume(whole.leafClosed) - volume(leafClosed)).toBeCloseTo(400 * 1200 * 40, -5);
  expect(volume(leafOpen)).toBeCloseTo(volume(leafClosed), -5);
  // it swings with the leaf
  const middle = (solids: typeof paneOpen) => solids[0].bottom.reduce((sum, p) => [sum[0] + p[0] / 4, sum[1] + p[1] / 4], [0, 0]);
  expect(Math.hypot(middle(paneOpen)[0] - middle(paneClosed)[0], middle(paneOpen)[1] - middle(paneClosed)[1])).toBeGreaterThan(200);
});
