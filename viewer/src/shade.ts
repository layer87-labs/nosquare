import type { Sunshine } from './contract.ts';
import type { dict } from './i18n.ts';

type Words = (typeof dict)['en']['solar'];

/** The first ten names and how many more there are; long ones are cut, so that the end of the sentence is read as well. */
export function someOf(names: string[], w: Words): string {
  const said = names.slice(0, 10).map((name) => {
    const letters = [...name];
    return letters.length > 60 ? `${letters.slice(0, 60).join('').trimEnd()}…` : name;
  }).join(', ');
  return names.length > 10 ? w.andMore(said, names.length - 10) : said;
}

/** A share in percent. A little is not nothing, and a half is rounded up although 0.145 × 100 is a little less than 14.5. */
export const shareOf = (v: number, w: Words, number: (v: number, digits: number) => string): string => (v > 0 && v < 0.01 ? w.lessThanOne : `${number(Number((v * 100).toFixed(6)), 0)} %`);

/** What the numbers about shade leave out or only assume. */
export const unsure = (sun: Sunshine, w: Words): string[] => [
  ...([[sun.uncounted, w.uncounted], [sun.open, w.seeThrough], [sun.left_out, w.leftOut], [sun.guessed, w.guessed]] as const).flatMap(([names, say]) => (names?.length ? [say(someOf(names, w))] : [])),
  ...(sun.north_assumed ? [w.northAssumed] : []),
];

/** The short hint below the whole house. Which things it means is said when the panels are selected. */
export function crossedHint(sun: Sunshine | null, w: Words): string {
  const without = !!(sun?.uncounted?.length || sun?.open?.length || sun?.left_out?.length);
  return [w.crossed, without ? w.notAll : '', sun?.north_assumed ? w.northAssumed : ''].filter(Boolean).join(' ');
}
