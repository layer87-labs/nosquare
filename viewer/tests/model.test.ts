import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { parseGeometry } from '../src/contract.ts';
import { Model } from '../src/model.ts';
import { Walker } from '../src/scene/walk.ts';
import { decodeState, encodeState, initialState } from '../src/state.ts';
import { Format } from '../src/units.ts';

const raw = JSON.parse(readFileSync(new URL('../../examples/detached-house/derived/geometry.json', import.meta.url), 'utf8'));
const model = new Model(parseGeometry(raw));

describe('contract', () => {
  it('accepts later minor versions and unknown keys, refuses a new major version', () => {
    expect(parseGeometry({ ...raw, version: '1.7', something: 1 }).rooms).toHaveLength(raw.rooms.length);
    expect(() => parseGeometry({ ...raw, version: '2.0' })).toThrow(/2\.0/);
    expect(() => parseGeometry({ type: 'FeatureCollection' })).toThrow(/nosquare-geometry/);
  });
});

describe('tracing', () => {
  it('finds the whole circuit of a socket and the way back to the board', () => {
    const t = model.trace('n-cooker')!;
    expect(t.run.sort()).toEqual(['g-circuit-cooker-1', 'n-board', 'n-cooker']);
    expect(t.path).toEqual(['n-board', 'g-circuit-cooker-1', 'n-cooker']);
  });
  it('a pipe is part of its own way to the source', () => {
    const cold = model.geo.systems.find((s) => s.type === 'plumb:cold_water')!;
    for (const s of cold.segments) {
      const t = model.trace(s.id)!;
      expect(t.path[0]).toBe('n-water-entry');
      expect(t.path).toContain(s.id);
      expect(t.run).toHaveLength(cold.segments.length + cold.nodes.length + cold.foreign_nodes.length);
    }
  });
});

describe('control relations', () => {
  it('a push button reaches lamps through the actuator, channel by channel', () => {
    const acts = model.controlsOf('n-button-kitchen').acts;
    expect(acts[0]).toMatchObject({ to: 'n-actuator-light', channel: 'A3' });
    const lamps = model.lampsOf('n-button-kitchen');
    expect(lamps.length).toBeGreaterThan(0);
    for (const l of lamps) expect(model.entities.get(l)!.rooms).toEqual(['r-kitchen']);
  });
});

describe('deep links', () => {
  it('writes only what differs and reads it back', () => {
    expect(encodeState(initialState(), model)).toBe('');
    const s = { ...initialState(), storey: 's-ground', room: 'r-kitchen', sel: 'n-cooker', mode: 'xray' as const, cutZ: 1100, cutV: { axis: 'x' as const, at: 5000, flip: true } };
    s.systems = model.geo.systems.filter((x) => x.type.startsWith('plumb:cold')).map((x) => x.id);
    const text = encodeState(s, model);
    expect(text).toBe('storey=s-ground&room=r-kitchen&sel=n-cooker&mode=xray&layers=plumb:cold_water&cutz=1100&cutv=x,5000,flip');
    expect(decodeState(text, model)).toEqual(s);
  });
  it('drops ids that do not exist', () => {
    expect(decodeState('storey=s-nowhere&room=r-gone&sel=n-gone&mode=weird&hide=walls,moon', model)).toEqual({ ...initialState(), hide: ['walls'] });
  });
});

describe('names, rooms and storeys', () => {
  const terraced = () => parseGeometry(JSON.parse(readFileSync(new URL('../../examples/terraced-house/derived/geometry.json', import.meta.url), 'utf8')));
  it('uses the name in the language of the interface when the file has one', () => {
    const geo = structuredClone(model.geo);
    geo.rooms.find((r) => r.id === 'r-kitchen')!.names = { de: 'Küche' };
    const m = new Model(geo);
    expect(m.label('r-kitchen', 'de')).toBe('Küche');
    expect(m.label('r-kitchen', 'en')).toBe('Kitchen');
    expect(m.label('w-living-kitchen', 'de')).toContain('Küche');
  });
  it('finds the rooms of an element from its place', () => {
    const geo = terraced();
    for (const e of geo.elements) e.room = null;
    const m = new Model(geo);
    expect(m.entities.get('e-kitchen-joists')!.rooms).toEqual(['r-kitchen']);
    expect(m.entities.get('e-parlour-beam')!.rooms).toEqual(['r-parlour']);
  });
  it('finds the room of a device that names none', () => {
    const geo = terraced();
    for (const s of geo.systems) for (const n of s.nodes) if (n.id === 'n-kitchen-sink') (n as { room: string | null }).room = null;
    expect(new Model(geo).entities.get('n-kitchen-sink')!.rooms).toEqual(['r-kitchen']);
  });
  it('follows a riser from the ground floor to the storey above', () => {
    const m = new Model(terraced());
    const riser = m.geo.systems.flatMap((s) => s.segments).find((s) => s.to.startsWith('n-radiator-studio/'))!.id;
    const { run } = m.trace(riser)!;
    expect(m.storeysOf([riser])).toEqual(['s-upper', 's-attic']);
    expect(run).toContain('n-boiler');
    expect(m.storeysOf(run)).toEqual(['s-ground', 's-upper', 's-attic']);
  });
});

describe('walking', () => {
  const kitchen = model.geo.rooms.find((r) => r.id === 'r-kitchen')!;
  it('is stopped by a wall and keeps its distance', () => {
    const w = new Walker(model);
    w.placeIn(kitchen);
    w.feet = [9000, 1500, 0];
    w.move(0, -5000); // south wall, inner face at y = 360
    expect(w.feet[1]).toBeCloseTo(580, 0);
  });
  it('goes through the passage to the living room', () => {
    const w = new Walker(model);
    w.feet = [7600, 2200, 0]; // passage from y = 1380 to 3140
    w.move(-2000, 0);
    expect(w.feet[0]).toBeCloseTo(5600, 0);
    expect(model.roomAt([w.feet[0], w.feet[1], 0])!.id).toBe('r-living');
  });
  it('stays out of the eaves', () => {
    const attic = new Model(parseGeometry(JSON.parse(readFileSync(new URL('../../examples/terraced-house/derived/geometry.json', import.meta.url), 'utf8'))));
    const w = new Walker(attic);
    w.placeIn(attic.geo.rooms.find((r) => r.id === 'r-studio')!);
    expect(w.headroom(w.feet[0], w.feet[1], 5297)).toBeGreaterThan(1850);
    // Slope from 500 mm at y = 205 to 2286 mm at y = 1971: 1700 mm are reached at y = 1392.
    w.feet = [2500, 3000, 5297];
    w.move(0, -5000);
    expect(w.feet[1]).toBeGreaterThan(1385);
    expect(w.feet[1]).toBeLessThan(1500);
  });
  it('climbs the stair', () => {
    const w = new Walker(model);
    // Two flights with a landing: turn in the middle of the landing, not on its edge.
    const line = model.geo.stairs[0].walking_line.map((p) => (p[2] === 1400 ? [p[0], p[1] + 450] : p));
    w.feet = [line[0][0], line[0][1] - 150, 0];
    for (const p of [...line.slice(1), line.at(-1)!]) for (let i = 0; i < 60; i++) w.move((p[0] - w.feet[0]) * 0.2, (p[1] - w.feet[1]) * 0.2);
    expect(w.feet[2]).toBeGreaterThan(2600);
  });
});

describe('format', () => {
  it('follows unit and language', () => {
    expect(new Format('m', 'de').length(3423.4)).toBe('3,423 m');
    expect(new Format('cm', 'en').length(3423.4)).toBe('342.3 cm');
    expect(new Format('cm', 'de').quantity({ value: 360, sigma: 5.2, provenance: 'plan', determined: true })).toBe('36,0 cm ± 0,5 cm');
  });
});

describe('steps within a storey', () => {
  /** Three steps in the kitchen: treads of 300 mm and a landing of 900 mm, 540 mm high, up towards y = 3000. */
  const kitchen = (type = 'core:step', state = 'existing') => {
    const raw = JSON.parse(readFileSync(new URL('../../examples/detached-house/derived/geometry.json', import.meta.url), 'utf8'));
    const box = (y0: number, y1: number, top: number) => {
      const ring = (z: number) => [[0, y0, z], [1200, y0, z], [1200, y1, z], [0, y1, z]];
      return { role: 'body', bottom: ring(0), top: ring(top) };
    };
    raw.types['core:step'] = { ...raw.types['core:step'], category: 'element', group: 'stair', names: { en: 'Step', de: 'Stufe' } };
    raw.types['core:object'] = { ...raw.types['core:object'], category: 'element', group: 'furniture', names: { en: 'Object' } };
    raw.objects = { ...raw.objects, steps: { parts: [{ color: 'wood', solids: [box(0, 900, 540), box(1200, 1500, 180), box(900, 1200, 360)] }] } };
    raw.elements = [{
      id: 'e-steps', name: null, type, storey: 's-ground', storeys: ['s-ground'], room: 'r-kitchen', position: [9200, 3500, 0], direction: [-1, 0], size: [1200, 1500, 540],
      size_provenance: 'survey', axis: null, spacing: null, solids: [], sigma: 5, object: 'steps', props: {}, state, provenance: 'survey', determined: true,
      assumed: ['risers'], steps: { risers: 3, rise: 180, going: 300, landing: 900 },
    }];
    return new Model(parseGeometry(raw));
  };
  const walk = (m: Model, from: [number, number], by: [number, number]) => {
    const w = new Walker(m);
    w.feet = [from[0], from[1], 0];
    for (let i = 0; i < 40; i++) w.move(by[0] / 40, by[1] / 40);
    return w.feet;
  };
  it('are walked up and down, but not into from the side', () => {
    const top = walk(kitchen(), [8600, 1600], [0, 1400]);
    expect(top[1]).toBeGreaterThan(2800);
    expect(top[2]).toBeCloseTo(540, 0);
    expect(walk(kitchen(), [7600, 3100], [900, 0])[0]).toBeLessThan(7800);
  });
  it('are not there while they are planned, and furniture is no step', () => {
    expect(walk(kitchen('core:step', 'planned'), [8600, 1600], [0, 1400])[2]).toBeCloseTo(0, 0);
    expect(walk(kitchen('core:object'), [8600, 1600], [0, 1400])[2]).toBeCloseTo(0, 0);
  });
  it('are called steps', () => {
    expect(kitchen().label('e-steps', 'en')).toBe('Steps Kitchen');
    expect(kitchen().label('e-steps', 'de')).toBe('Stufen Küche');
  });
});
