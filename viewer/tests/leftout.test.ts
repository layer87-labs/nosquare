import { readFileSync } from 'node:fs';
import { expect, it, vi } from 'vitest';
import type { Geometry } from '../src/contract.ts';
import { Model } from '../src/model.ts';
import { buildParts } from '../src/scene/parts.ts';

const broken = vi.hoisted(() => () => { throw new Error('cannot be computed'); });
vi.mock('../src/battens.ts', () => ({ battensUnder: broken }));
vi.mock('../src/rafters.ts', async (original) => ({ ...(await original<object>()), raftersUnder: broken }));

it('opens a building whose rafters and battens below the panels cannot be computed', () => {
  const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
  const geo = JSON.parse(readFileSync(new URL('../../examples/detached-house/derived/geometry.json', import.meta.url), 'utf8')) as Geometry;
  expect(geo.solar!.length).toBeGreaterThan(0);
  expect(buildParts(new Model(geo)).filter((p) => p.color === 'solar').length).toBeGreaterThan(0);
  expect(warn).toHaveBeenCalled();
});
