import type { Eaves, Roof } from './contract.ts';

/** Eaves of a roof that are cut alike: the ids of their planes, in the order of the roof. */
export interface CutEaves {
  cut: Eaves['cut'];
  assumed: boolean;
  stops: boolean;
  sides: string[];
}

export function cutEaves(planes: Roof['planes']): CutEaves[] {
  const found: CutEaves[] = [];
  for (const p of planes) {
    for (const e of p.eaves ?? []) {
      const like = found.find((x) => x.cut === e.cut && x.assumed === e.assumed && x.stops === !!e.stops);
      if (!like) found.push({ cut: e.cut, assumed: e.assumed, stops: !!e.stops, sides: [p.id] });
      else if (!like.sides.includes(p.id)) like.sides.push(p.id);
    }
  }
  return found;
}
