import { readFileSync } from 'node:fs';
import { expect, it } from 'vitest';
import { type Geometry, parseGeometry } from '../src/contract.ts';
import { isOutside, Model } from '../src/model.ts';
import { buildParts } from '../src/scene/parts.ts';

const geo = parseGeometry(JSON.parse(readFileSync(new URL('../../examples/detached-house/derived/geometry.json', import.meta.url), 'utf8')));

it('draws what stands next door outside of the house and of its plot', () => {
  const copy: Geometry = structuredClone(geo);
  copy.around!.push({ id: 'e-lime', name: 'Lime tree', type: 'site:tree', position: [20000, 0, 0], size: [8000, 500, 15000], solids: [], state: 'existing', props: {} });
  const model = new Model(copy);
  const parts = buildParts(model).filter((p) => p.entity.kind === 'around');
  expect(parts.map((p) => p.entity.id)).toEqual(['e-next-door', 'e-lime', 'e-lime']);
  expect(parts.every((p) => p.outside && p.levels[0] === 0)).toBe(true);
  expect(isOutside(model.entities.get('e-next-door')!)).toBe(true);
  // its walls stand where the file says, beside the house
  const xs = parts[0].mesh.position.filter((_, i) => i % 3 === 0);
  expect([Math.min(...xs), Math.max(...xs)]).toEqual([-13500, -4500]);
  const top = Math.max(...parts[2].mesh.position.filter((_, i) => i % 3 === 2));
  expect(top).toBeGreaterThan(14500);
});
