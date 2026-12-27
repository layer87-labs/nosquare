import type { SolarField, Sunshine } from './contract.ts';
import { dict, type Lang } from './i18n.ts';
import type { Model } from './model.ts';
import { shareOf } from './shade.ts';
import { Format } from './units.ts';

/** The panels on one side of a roof, of one or more fields. */
export interface PanelSide {
  roof: string;
  plane: string;
  /** An eighth of a circle each, from north on over the east; null: flat, or nobody knows where north is. */
  faces: number | null;
  flat: boolean;
  pitch: number | null;
  /** Counted over all roofs, as the page and the program number them. Only told where two sides are called the same. */
  number: number;
  panels: number;
  kilowatts: number | null;
  withoutPower: number;
  /** Of the power of all, when it is known of all. */
  share: number | null;
  yearly: number | null;
  withoutYearly: number;
  /** Share of the direct sun of a year that shade takes, when it is known of all panels here. */
  lost: number | null;
  fields: string[];
}
export interface Overview { panels: number; built: number; kilowatts: number | null; withoutPower: number; yearly: number | null; withoutYearly: number; sides: PanelSide[] }

const thousandth = (v: number) => Math.round(v * 1000) / 1000;

/** All solar panels of a building by the sides of its roofs. The same rules as in planning/overview.go, which feeds the page and the AI. */
export function overview(model: Model, sun: Sunshine | null): Overview | null {
  const { geo } = model;
  const all: Overview = { panels: 0, built: 0, kilowatts: null, withoutPower: 0, yearly: null, withoutYearly: 0, sides: [] };
  const counted = new Map<string, SolarField>();
  const numbered = geo.roofs.filter((r) => r.type !== 'core:roof_window' && r.state !== 'removed' && geo.types[r.type]?.appearance !== 'glass').flatMap((r) => r.planes);
  for (const f of geo.solar ?? []) {
    const n = f.panels.length;
    const roof = geo.roofs.find((r) => r.id === f.roof);
    const plane = roof?.planes.find((p) => p.id === f.plane);
    if (f.state === 'removed' || !n || !plane) continue;
    counted.set(f.id, f);
    let side = all.sides.find((s) => s.roof === f.roof && s.plane === f.plane);
    if (!side) {
      const flat = plane.pitch_deg < 1;
      const { north_deg: north } = geo.building;
      const azimuth = plane.azimuth_deg ?? null;
      const faces = flat || north === null || azimuth === null ? null : Math.floor(((Math.round((north - azimuth) * 10) / 10 + 720 + 22.5) % 360) / 45);
      side = { roof: f.roof, plane: f.plane, faces, flat, pitch: roof!.fall_unknown ? null : plane.pitch_deg, number: numbered.indexOf(plane) + 1, panels: 0, kilowatts: null, withoutPower: 0, share: null, yearly: null, withoutYearly: 0, lost: null, fields: [] };
      all.sides.push(side);
    }
    side.fields.push(f.id);
    if ((f.state ?? 'existing') === 'existing') all.built += n;
    const power = f.power ? Math.round(f.power * n) / 1000 : null;
    const yearly = power !== null && f.yield ? Math.round((power * f.yield) / 10) * 10 : null;
    for (const x of [side, all]) {
      x.panels += n;
      if (power === null) x.withoutPower += n;
      else x.kilowatts = thousandth((x.kilowatts ?? 0) + power);
      if (yearly === null) x.withoutYearly += n;
      else x.yearly = (x.yearly ?? 0) + yearly;
    }
  }
  if (!all.panels) return null;
  for (const s of all.sides) {
    if (!all.withoutPower && all.kilowatts) s.share = thousandth(s.kilowatts! / all.kilowatts);
    const known = (sun?.fields ?? []).filter((x) => !x.too_large && s.fields.includes(x.id));
    const count = (id: string) => counted.get(id)!.panels.length;
    if (known.reduce((n, x) => n + count(x.id), 0) === s.panels) {
      const lost = known.reduce((sum, x) => sum + x.lost * count(x.id), 0) / s.panels;
      s.lost = lost && Math.max(thousandth(lost), 0.001); // a little is not nothing
    }
  }
  all.sides.sort((a, b) => (b.kilowatts ?? 0) - (a.kilowatts ?? 0) || b.panels - a.panels);
  return all;
}

/** The texts of a side, which the page and the program write in the same way. */
export interface SideText { name: string; power: string; share: string; lost: string }
export function sideTexts(model: Model, all: Overview, lang: Lang): SideText[] {
  const w = dict[lang].solar;
  const format = new Format('m', lang);
  const number = (v: number, digits: number) => format.number(v, digits);
  const names = all.sides.map((s) => `${model.label(s.roof, lang)}, ${s.flat ? w.flat : s.faces === null ? w.sloping : w.faces[s.faces]}`);
  const some = (without: number, of: number) => (without ? ` ${w.forSome.replace('{n}', String(of - without)).replace('{all}', String(of))}` : '');
  return all.sides.map((s, i) => ({
    name: names.filter((n) => n === names[i]).length > 1 && s.number ? `${names[i]} (${s.number})` : names[i],
    power: s.kilowatts === null ? w.noPower : `${number(s.kilowatts, 1)} kWp${some(s.withoutPower, s.panels)}`,
    share: s.share === null ? '' : shareOf(s.share, w, number),
    lost: s.lost === null ? '' : shareOf(s.lost, w, number),
  }));
}
