import { describe, expect, it } from 'vitest';
import type { Found, FoundPoint } from '../src/contract.ts';
import { foundShape, labelled, pieces, STUB } from '../src/scene/found.ts';

const point = (x: number, z: number, known = true): FoundPoint => ({ p: [x, 0, z], height_known: known, floor: 0, top: 2500 });
const found = (points: FoundPoint[], extra: Partial<Found> = {}): Found => ({ id: 'found-1', number: 1, kind: 'cable', live: 'unknown', open_start: true, open_end: true, points, ...extra });

describe('found lines', () => {
  it('goes on past open ends, in the direction it ran', () => {
    const s = foundShape(found([{ ...point(0, 1100), joined: true }, point(1000, 1100)]));
    expect(s.open).toEqual([[-STUB, 0, 1100], [1000 + STUB, 0, 1100]]);
    expect(s.strokes.filter((x) => !x.broken)).toHaveLength(1);
  });
  it('shows an unknown height as the whole height of the wall, never as a point at the floor', () => {
    const s = foundShape(found([point(500, 0, false)], { open_start: false, open_end: false }));
    expect(s.strokes).toEqual([{ line: [[500, 0, 0], [500, 0, 2500]], broken: true }]);
  });
  it('draws a dead line broken and keeps its ends open', () => {
    const s = foundShape(found([point(0, 300), point(0, 2000)], { live: 'dead' }));
    expect(s.strokes.every((x) => x.broken)).toBe(true);
    expect(s.open).toHaveLength(2);
  });
  it('draws the way between two walls as a guess', () => {
    const s = foundShape(found([point(0, 1100), point(1000, 1100)], { open_start: false, open_end: false }));
    expect(s.strokes).toEqual([{ line: [[0, 0, 1100], [1000, 0, 1100]], broken: true }]);
  });
  it('does not float a label over the closed house', () => {
    const f = found([{ ...point(0, 1100), room: 'r-kitchen' }]);
    const closed = { mode: 'solid', alone: false, cut: false, room: null, sel: null } as const;
    expect(labelled(f, closed)).toBe(false);
    for (const open of [{ mode: 'xray' }, { mode: 'wire' }, { alone: true }, { cut: true }, { room: 'r-kitchen' }, { sel: 'found-1' }] as const) {
      expect(labelled(f, { ...closed, ...open })).toBe(true);
    }
    expect(labelled(f, { ...closed, mode: 'xray', room: 'r-bath' })).toBe(false);
  });
  it('cuts a broken line into pieces', () => {
    expect(pieces([[0, 0, 0], [420, 0, 0]])).toEqual([[[0, 0, 0], [120, 0, 0]], [[210, 0, 0], [330, 0, 0]]]);
  });
});
