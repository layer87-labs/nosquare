import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { parseGeometry } from '../src/contract.ts';
import { contentsOfWall, disciplineGroups, sharesOf, shutOffValves } from '../src/disciplines.ts';
import { Model } from '../src/model.ts';
import { decodeState, encodeState, initialState } from '../src/state.ts';

const load = (id: string) => parseGeometry(JSON.parse(readFileSync(new URL(`../../examples/${id}/derived/geometry.json`, import.meta.url), 'utf8')));
const geo = load('detached-house');
const model = new Model(geo);

describe('disciplines', () => {
  it('sorts the systems of the detached house into water, irrigation, power and control', () => {
    expect(Object.fromEntries(disciplineGroups(model))).toEqual({
      water: ['sys-cold-water', 'sys-garden-water', 'sys-heating', 'sys-hot-water', 'sys-rain-water', 'sys-waste-water'],
      irrigation: ['sys-irrigation'],
      power: ['sys-circuit-bedrooms', 'sys-circuit-cistern-pump', 'sys-circuit-cooker', 'sys-circuit-front-garden', 'sys-circuit-heat-pump', 'sys-circuit-kitchen', 'sys-circuit-lights', 'sys-circuit-living', 'sys-circuit-north', 'sys-circuit-outdoors', 'sys-circuit-shed', 'sys-circuit-study', 'sys-circuit-utility', 'sys-circuit-wallbox', 'sys-supply-shed', 'sys-supply'],
      control: ['sys-gate-control', 'sys-knx', 'sys-network'],
    });
  });
  it('finds gas and the flue in the terraced house, and air in the office', () => {
    expect(disciplineGroups(new Model(load('terraced-house'))).get('gas')).toEqual(['sys-gas']);
    expect(disciplineGroups(new Model(load('terraced-house'))).get('exhaust')).toEqual(['sys-flue']);
    expect(disciplineGroups(new Model(load('office'))).get('ventilation')).toHaveLength(4);
  });
  it('follows the registry before anything else, also for names it does not know', () => {
    const own = structuredClone(geo);
    own.types['net:knx'].discipline = 'security';
    expect(disciplineGroups(new Model(own)).get('security')).toEqual(['sys-knx']);
    expect(disciplineGroups(new Model(own)).get('control')).toEqual(['sys-gate-control', 'sys-network']);
  });
  it('has a short link that opens see-through', () => {
    const s = decodeState('group=water', model);
    expect(s.mode).toBe('xray');
    expect(s.systems).toEqual(['sys-cold-water', 'sys-garden-water', 'sys-heating', 'sys-hot-water', 'sys-rain-water', 'sys-waste-water']);
    expect(encodeState(s, model)).toBe('group=water');
    expect(encodeState({ ...s, systems: [...s.systems, 'sys-knx'] }, model)).toBe('group=water&layers=net:knx');
    expect(encodeState({ ...initialState(), systems: s.systems }, model)).toBe('group=water&mode=solid');
  });
});

describe('shut-off valves', () => {
  const system = (g: typeof geo, id: string) => g.systems.find((s) => s.id === id)!;
  const cold = system(geo, 'sys-cold-water');
  const segment = (from: string, to: string) => geo.systems.flatMap((s) => s.segments).find((s) => s.from.startsWith(`${from}/`) && s.to.startsWith(`${to}/`))!.id;

  it('says nothing when no valve is recorded', () => {
    const g = structuredClone(geo);
    for (const s of g.systems) for (const n of s.nodes) if (g.types[n.type].shut_off) n.type = 'plumb:junction';
    expect(shutOffValves(new Model(g), 'n-wc-bath', system(g, 'sys-cold-water'))).toBeNull();
  });
  it('names the nearest valve towards the service entry, not those behind the pipe', () => {
    expect(shutOffValves(model, 'n-wc-bath', cold)).toEqual(['n-cold-water-valve-wc-bath']);
    expect(shutOffValves(model, segment('n-cold-riser', 'n-cold-water-valve-wc-bath'), cold)).toEqual(['n-cold-riser-valve']);
    expect(shutOffValves(model, segment('n-cold-manifold', 'n-tank-valve'), cold)).toEqual(['n-main-water-valve']);
  });
  it('knows no valve for the pipe between the entry and the first valve', () => {
    expect(shutOffValves(model, segment('n-water-entry', 'n-main-water-valve'), cold)).toBeNull();
  });
  it('finds the valve in front of the tank for hot water behind it', () => {
    const pipe = segment('n-hot-water-tank', 'n-hot-manifold');
    expect(shutOffValves(model, pipe, system(geo, 'sys-hot-water'))).toEqual(['n-tank-valve']);
  });
  it('names supply and return of a heating circuit', () => {
    expect(shutOffValves(model, 'n-ufh-bath', system(geo, 'sys-heating'))).toEqual(['n-manifold-upper-valve-supply', 'n-manifold-upper-valve-return']);
  });
  it('does not count on a valve in a pipe that is only planned', () => {
    const g = structuredClone(geo);
    system(g, 'sys-cold-water').segments.find((s) => s.to.startsWith('n-cold-water-valve-wc-bath/'))!.state = 'planned';
    expect(shutOffValves(new Model(g), 'n-wc-bath', system(g, 'sys-cold-water'))).toBeNull();
  });
});

describe('lines by room', () => {
  it('splits a run over the storeys without losing length', () => {
    const riser = geo.systems.flatMap((s) => s.segments).find((s) => s.id === 'g-knx-7')!;
    const shares = sharesOf(model, riser);
    expect(shares.reduce((n, s) => n + s.length, 0)).toBeCloseTo(1600 + 3605 + 2055 + 1200, 3);
    expect(new Set(shares.map((s) => s.storey))).toEqual(new Set(['s-ground', 's-upper']));
  });
});

describe('behind a wall', () => {
  it('lists boxes and lines in the outer wall of the kitchen', () => {
    const found = contentsOfWall(model, geo.walls.find((w) => w.id === 'w-kitchen-out-2')!);
    expect(found.filter((x) => x.length === null).map((x) => x.id).sort()).toEqual(['n-cooker', 'n-so-kitchen-3', 'n-so-kitchen-4']);
    expect(found.filter((x) => x.length !== null).map((x) => x.id)).toEqual([
      'g-circuit-kitchen-4', 'g-circuit-cooker-1', 'g-circuit-kitchen-3', 'g-circuit-bedrooms-5', 'g-network-6', 'g-circuit-bedrooms-6',
    ]);
    // Down 1.5 m, across 2.3 m, down 1.5 m.
    expect(found.find((x) => x.id === 'g-circuit-kitchen-4')!.length).toBeCloseTo(5300, 0);
  });
});
