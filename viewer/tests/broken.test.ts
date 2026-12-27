import { readFileSync } from 'node:fs';
import { expect, it } from 'vitest';
import { type Geometry, parseGeometry } from '../src/contract.ts';
import { dict } from '../src/i18n.ts';
import { Model } from '../src/model.ts';
import { Refusal } from '../src/refusal.ts';

const geo = parseGeometry(JSON.parse(readFileSync(new URL('../../examples/detached-house/derived/geometry.json', import.meta.url), 'utf8')));

it('names what could not be computed, each once and in both languages', () => {
  const copy: Geometry = structuredClone(geo);
  const { id } = copy.storeys[0];
  copy.broken = [
    { id: 'e-gone', name: null, type: 'core:solar_panels', rule: 'not_computed', reason: 'x' },
    { id: 'e-shed', name: 'Shed', names: { de: 'Schuppen' }, type: 'site:outbuilding', rule: 'not_computed', reason: 'x' },
    { id: 'e-shed', name: 'Shed', names: { de: 'Schuppen' }, type: 'site:outbuilding', rule: 'shape_simplified', reason: 'x' },
    { id, name: null, rule: 'wall_ends_lost', reason: 'x' },
  ];
  const model = new Model(copy);
  expect(model.broken('en')).toEqual([expect.stringContaining('(e-gone)'), 'Shed', id]);
  expect(model.broken('de')[1]).toBe('Schuppen');
  expect(new Model(geo).broken('en')).toEqual([]);
  expect(dict.en.broken('Shed')).toContain('Shed');
  expect(dict.de.broken('Schuppen')).toContain('Schuppen');
});

it('reads from an answer what stops a building and the number to report', () => {
  const said = new Refusal(422, 'Unprocessable Entity', { detail: 'The shape cannot be computed', trace_id: 'abc', errors: [{ code: 'E_GEOMETRY', message: 'too far', place: 'e-shed' }, { nothing: true }] });
  expect(said).toMatchObject({ message: 'The shape cannot be computed', broken: true, trace: 'abc', problems: [{ code: 'E_GEOMETRY', message: 'too far', place: 'e-shed' }] });
  expect(new Refusal(503, 'Service Unavailable', 'busy')).toMatchObject({ message: '503 Service Unavailable', broken: false, trace: undefined, problems: [] });
});
