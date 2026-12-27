import { readFileSync } from 'node:fs';
import { expect, it } from 'vitest';
import { type Batten, battensUnder, type Strip } from '../src/battens.ts';
import type { Geometry, Provenance, Quantity } from '../src/contract.ts';
import { Model } from '../src/model.ts';

const read = (name: string) => readFileSync(new URL(`../../${name}`, import.meta.url), 'utf8');
interface Found { layer: string; thickness: Quantity; width: Quantity; spacing: Quantity; placed?: string; basis?: Provenance }
interface Case {
  name: string; field: string; geometry: Pick<Geometry, 'roofs' | 'solar' | 'elements'>;
  want: { layers: boolean; counter_battens?: Found; battens?: Found }; counter: Strip[] | null; battens: Strip[] | null;
}

// Written by geometry/battens_test.go: the drawing and the viewer have to agree.
it.each((JSON.parse(read('geometry/testdata/battens-below-panels.json')) as Case[]).map((c) => [c.name, c] as const))('finds the same battens as the drawing: %s', (_, c) => {
  const geo = { ...(JSON.parse(read('examples/detached-house/derived/geometry.json')) as Geometry), ...c.geometry };
  const found = battensUnder(new Model(geo), geo.solar!.find((f) => f.id === c.field)!)!;
  const facts = (b: Batten | null) => b && [b.layer.id, b.thickness?.value ?? null, b.width?.value ?? null, b.spacing?.value ?? null, b.placed, b.placed && b.basis];
  const wanted = (b?: Found) => (b ? [b.layer, b.thickness.value, b.width.value, b.spacing.value, b.placed ?? null, b.placed ? b.basis : null] : null);
  expect([found.layers, facts(found.counter), facts(found.battens)]).toEqual([c.want.layers, wanted(c.want.counter_battens), wanted(c.want.battens)]);
  for (const [b, strips] of [[found.counter, c.counter], [found.battens, c.battens]] as const) {
    expect(b?.strips.length ?? 0).toBe(strips?.length ?? 0);
    expect(b?.solids.length ?? 0).toBe(strips?.length ?? 0);
    b?.strips.forEach((s, i) => [...s.at, s.from, s.to].forEach((v, k) => expect(Math.abs(v - [...strips![i].at, strips![i].from, strips![i].to][k])).toBeLessThan(0.35)));
  }
});
