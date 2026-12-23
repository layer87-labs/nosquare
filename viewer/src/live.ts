import type { Lang } from './i18n.ts';
import { dict } from './i18n.ts';
import type { Model } from './model.ts';

/** What an object of the building does at present, as somebody's own Home Assistant says it. */
export interface LiveState {
  id: string;
  on?: boolean;
  /** Window, door or valve. */
  open?: boolean;
  /** °C */
  temperature?: number;
  /** What a thermostat is set to, °C. */
  target?: number;
  text?: string;
  /** Bound, but there is no answer for it. */
  missing?: boolean;
}
export interface Live {
  states: LiveState[];
  /** Why there are no states, a key of `live.problems` in the texts. */
  problem?: string;
}

export const LIVE_OPEN = '#f59e0b';
export const LIVE_FLOWS = '#16a34a';

/** Objects that are on or stand open, with what the chip says about them. */
export function busy(model: Model, live: Live): { lamps: string[]; openings: string[]; missing: number } {
  const there = live.states.filter((s) => model.entities.has(s.id));
  return {
    lamps: there.filter((s) => s.on && model.isLamp(s.id)).map((s) => s.id),
    openings: there.filter((s) => s.open && model.entities.get(s.id)!.kind === 'opening').map((s) => s.id),
    missing: there.filter((s) => s.missing).length,
  };
}

/** Lowest and highest temperature measured in a room: by its own sensor, otherwise by the thermostats in it. */
export function roomTemperature(model: Model, live: ReadonlyMap<string, LiveState>, room: string): [number, number] | null {
  const own = live.get(room)?.temperature;
  if (own !== undefined) return [own, own];
  const all = [...live.values()].filter((s) => s.temperature !== undefined && model.entities.get(s.id)?.rooms.includes(room)).map((s) => s.temperature!);
  return all.length ? [Math.min(...all), Math.max(...all)] : null;
}

export function degrees(range: [number, number], lang: Lang): string {
  const one = (v: number) => v.toLocaleString(lang, { minimumFractionDigits: 1, maximumFractionDigits: 1 });
  return `${range[0] === range[1] ? one(range[0]) : `${one(range[0])} – ${one(range[1])}`} °C`;
}

/** Name and value of everything that is known about one object now. */
export function liveRows(s: LiveState, lang: Lang): [string, string][] {
  const t = dict[lang].live;
  const rows: [string, string][] = [];
  if (s.on !== undefined) rows.push([t.state, s.on ? dict[lang].on : dict[lang].off]);
  if (s.open !== undefined) rows.push([t.state, s.open ? t.open : t.closed]);
  if (s.temperature !== undefined) rows.push([t.temperature, degrees([s.temperature, s.temperature], lang)]);
  if (s.target !== undefined) rows.push([t.target, degrees([s.target, s.target], lang)]);
  if (s.text) rows.push([t.state, s.text]);
  if (!rows.length) rows.push([t.state, t.missing]);
  return rows;
}
