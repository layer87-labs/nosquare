import { readFileSync } from 'node:fs';
import { expect, it } from 'vitest';
import type { Geometry, Sunshine } from '../src/contract.ts';
import { Model } from '../src/model.ts';
import { overview, type SideText, sideTexts } from '../src/panels.ts';

const read = (name: string) => JSON.parse(readFileSync(new URL(`../../${name}`, import.meta.url), 'utf8'));
interface Side { roof: string; plane: string; faces: string; pitch_deg: number; fall_unknown?: boolean; panels: number; kilowatts?: number; without_power?: number; share?: number; yearly?: number; without_yearly?: number; lost?: number; fields: string[] }
interface Case {
  name: string; text: { en: SideText[]; de: SideText[] }; sun: Sunshine | null; geometry: Pick<Geometry, 'roofs' | 'solar'> & { north_deg: number | null };
  want: { panels: number; built?: number; kilowatts?: number; without_power?: number; yearly?: number; without_yearly?: number; sides: Side[] };
}
const WAYS = ['north', 'north-east', 'east', 'south-east', 'south', 'south-west', 'west', 'north-west'];

// Written by planning/overview_test.go: the page, the AI and the viewer have to give the same sums.
it.each((read('planning/testdata/panels-overview.json') as Case[]).map((c) => [c.name, c] as const))('adds up all panels like the program: %s', (_, { geometry, sun, want, text }) => {
  const house = read('examples/detached-house/derived/geometry.json') as Geometry;
  const model = new Model({ ...house, roofs: geometry.roofs, solar: geometry.solar, building: { ...house.building, north_deg: geometry.north_deg } });
  const found = overview(model, sun)!;
  for (const lang of ['en', 'de'] as const) expect(sideTexts(model, found, lang)).toEqual(text[lang]);
  expect({ ...found, sides: found.sides.map(({ number: _, ...s }) => ({ ...s, faces: s.flat ? 'flat roof' : s.faces === null ? '' : `faces ${WAYS[s.faces]}` })) }).toEqual({
    panels: want.panels, built: want.built ?? 0, kilowatts: want.kilowatts ?? null, withoutPower: want.without_power ?? 0, yearly: want.yearly ?? null, withoutYearly: want.without_yearly ?? 0,
    sides: want.sides.map((s) => ({
      roof: s.roof, plane: s.plane, faces: s.faces, flat: s.faces === 'flat roof', pitch: s.fall_unknown ? null : s.pitch_deg, panels: s.panels, kilowatts: s.kilowatts ?? null, withoutPower: s.without_power ?? 0,
      share: s.share ?? null, yearly: s.yearly ?? null, withoutYearly: s.without_yearly ?? 0, lost: s.lost ?? null, fields: s.fields,
    })),
  });
});
