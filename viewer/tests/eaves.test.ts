import { expect, test } from 'vitest';
import { cutEaves } from '../src/eaves.ts';
import type { Eaves, Roof, Solid } from '../src/contract.ts';
import { objectEdges } from '../src/geometry/edges.ts';

const plane = (id: string, ...eaves: Eaves[]) => ({ id, eaves }) as unknown as Roof['planes'][number];

test('eaves that are cut alike are named once', () => {
  const square: Eaves = { side: 0, cut: 'square', assumed: true, depth: 187.4 };
  expect(cutEaves([plane('south', square), plane('north', { ...square, side: 2, depth: 175 })])).toEqual([
    { cut: 'square', assumed: true, stops: false, sides: ['south', 'north'] },
  ]);
});

test('what differs stays apart, and a flat roof has none', () => {
  const found = cutEaves([
    plane('south', { side: 0, cut: 'square', assumed: true, depth: 187.4 }),
    plane('north', { side: 0, cut: 'square', assumed: false, depth: 187.4 }),
    plane('dormer', { side: 1, cut: 'square', assumed: true, depth: 20, stops: true }),
    { id: 'flat' } as unknown as Roof['planes'][number],
  ]);
  expect(found.map((x) => x.sides)).toEqual([['south'], ['north'], ['dormer']]);
  expect(found[2]!.stops).toBe(true);
});

// As measured: the eaves run askew to the ridge, so neither side of the roof is quite a plane.
test('a crooked roof keeps the outline of its cut', () => {
  const crooked = {
    role: 'body',
    top: [[0, 0, 3000], [5000, 150, 3000], [5000, 5000, 8000], [0, 4800, 8000]],
    bottom: [[0, 175, 2825], [5000, 325, 2820], [5000, 5000, 7650], [0, 4800, 7650]],
  } as unknown as Solid;
  expect(objectEdges([crooked])).toHaveLength(12);
});
