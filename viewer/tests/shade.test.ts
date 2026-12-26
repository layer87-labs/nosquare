import { expect, it } from 'vitest';
import { dict } from '../src/i18n.ts';
import { crossedHint, shareOf, someOf, unsure } from '../src/shade.ts';

const number = (v: number, digits: number) => v.toFixed(digits);
const en = dict.en.solar;
const de = dict.de.solar;

it('names what is not in the shade as it is called, whatever is in the name', () => {
  expect(unsure({ left_out: ["Reeds $& $' $1"], north_assumed: true }, en)).toEqual([
    "No shade is counted from Reeds $& $' $1: with it there is too much to compute.", 'An estimate: the direction of north is only roughly known.']);
  expect(unsure({ uncounted: ['Barn'], open: ['Fence'], guessed: ['Hedge'] }, de)).toEqual([
    'Ohne den Schatten gerechnet: Barn. Der Umriss kreuzt sich selbst.', 'Ohne den Schatten gerechnet: Fence. Niemand hat eingetragen, wie dicht das ist.', 'Schatten mit angenommener Größe gerechnet: Hedge.']);
  expect(unsure({}, en)).toEqual([]);
});
it('says ten names and how many more there are', () => {
  const names = Array.from({ length: 150 }, (_, i) => `T${i + 1}`);
  expect(someOf(names, en)).toBe('T1, T2, T3, T4, T5, T6, T7, T8, T9, T10 and 140 more');
  expect(someOf(names.slice(0, 10), de)).toBe('T1, T2, T3, T4, T5, T6, T7, T8, T9, T10');
  expect(someOf(['x'.repeat(80)], en)).toBe(`${'x'.repeat(60)}…`);
});
it('does not call a little nothing', () => {
  expect([0, 0.002, 0.0099, 0.01, 0.234].map((v) => shareOf(v, en, number))).toEqual(['0 %', 'less than 1 %', 'less than 1 %', '1 %', '23 %']);
  expect(shareOf(0.002, de, number)).toBe('weniger als 1 %');
});
it('says below the house that some shade is missing', () => {
  const crossed = 'Panels with a cross lose 20 % or more of the direct sun to shade.';
  const missing = 'Not all shade is counted: select the panels to see what is missing.';
  expect(crossedHint({}, en)).toBe(crossed);
  expect(crossedHint({ guessed: ['Hedge'] }, en)).toBe(crossed); // it is counted
  for (const sun of [{ left_out: ['Reeds'] }, { open: ['Fence'] }, { uncounted: ['Barn'] }]) expect(crossedHint(sun, en)).toBe(`${crossed} ${missing}`);
  expect(crossedHint({ left_out: ['Reeds'], north_assumed: true }, en)).toBe(`${crossed} ${missing} An estimate: the direction of north is only roughly known.`);
});
