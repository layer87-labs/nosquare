import type { dict } from './i18n.ts';

type Words = (typeof dict)['en']['solar'];

/** A share in percent. A little is not nothing. */
export const shareOf = (v: number, w: Words, number: (v: number, digits: number) => string): string => (v > 0 && v < 0.01 ? w.lessThanOne : `${number(v * 100, 0)} %`);
