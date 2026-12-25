import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { type P3, parseGeometry, type Segment } from '../src/contract.ts';
import { sharesOf } from '../src/disciplines.ts';
import { around, bankHeights, closest, depthRange, enteredSizes, passing, runsOf, seenOnTerrain, terrainAt, USUAL_SHAFT } from '../src/ground.ts';
import { Model } from '../src/model.ts';
import { buildParts } from '../src/scene/parts.ts';
import { decodeState, encodeState } from '../src/state.ts';

const load = (id: string) => new Model(parseGeometry(JSON.parse(readFileSync(new URL(`../../examples/${id}/derived/geometry.json`, import.meta.url), 'utf8'))));
const model = load('detached-house');
const line = (id: string) => model.entities.get(id)!.data as Segment;

describe('the ground', () => {
  it('shows a bank, and dashed where the ground lies deeper than the walls that are recorded', () => {
    const geo = JSON.parse(readFileSync(new URL('../../examples/detached-house/derived/geometry.json', import.meta.url), 'utf8'));
    const own = (e: { entity: { id: string }; color: string }) => e.entity.id === geo.site.id && e.color === 'concrete';
    const before = buildParts(new Model(parseGeometry(structuredClone(geo)))).filter(own).length;
    for (const f of geo.site.terrain.facets) for (const p of f) p[2] -= 1000;
    const { solids: _, line: top, closed: _c, height, width: _w, ...rest } = geo.site.barriers[0];
    geo.site.banks = [{ ...rest, id: 'e-bank', type: 'site:bank', top, foot: top, facets: [geo.site.terrain.facets[0]], length: 1000, height, pitch_deg: 45 }];
    const parts = buildParts(new Model(parseGeometry(geo)));
    expect(parts.filter(own).length).toBe(before + 1);
    expect(parts.some((p) => p.entity.id === 'e-bank' && p.role === 'area')).toBe(true);
  });
  it('tells the size of a shaft only where somebody entered one', () => {
    const plumbing = readFileSync(new URL('../../registry/types/plumb.yaml', import.meta.url), 'utf8');
    expect(plumbing.split('\n').find((x) => x.includes('"plumb:inspection_chamber"'))).toContain(`size: [${USUAL_SHAFT.join(', ')}]`);
    expect(enteredSizes([600, 600, 1000])).toEqual([false, false, false]);
    expect(enteredSizes([800, 600, 1000])).toEqual([true, false, false]);
  });
  it('finds the place somebody looks at on a slope, and none beside the plot', () => {
    // rises by 100 mm per metre in x
    const slope: P3[][] = [[[0, 0, 0], [4000, 0, 400], [4000, 3000, 400], [0, 3000, 0]]];
    expect(seenOnTerrain(slope, [1000, 2500, 9000], [0, 0, -1])!.map(Math.round)).toEqual([1000, 2500, 100]);
    const aslant = seenOnTerrain(slope, [0, 1000, 2100], [1, 0, -1])!;
    expect(aslant[0]).toBeCloseTo(2100 / 1.1, 6);
    expect(aslant[2]).toBeCloseTo(aslant[0] / 10, 6);
    expect(seenOnTerrain(slope, [5000, 1000, 2000], [0, 0, -1])).toBeNull();
    expect(seenOnTerrain(slope, [1000, 1000, 2000], [0, 0, 1])).toBeNull();
    const site = model.geo.site!;
    const [x, y] = model.geo.points.filter((p) => p.id === 'p-rain-1').map((p) => [p.x!, p.y!])[0];
    expect(seenOnTerrain(site.terrain.facets, [x, y, 50000], [0, 0, -1])![2]).toBeCloseTo(terrainAt(site, [x, y])!, 3);
  });
  it('interpolates the depth between two points and keeps it unknown next to one that nobody measured', () => {
    const [a, b, c] = [{ point: 'a', terrain: 0, depth: 400, sigma: 30 }, { point: 'b', terrain: 0, depth: 800, sigma: 50 }, { point: 'c', terrain: 0, depth: null, sigma: 20 }];
    const s = { ...line('g-power-garage'), polyline: [[0, 0, -400], [1000, 0, -800], [2000, 0, 0]], ground: [a, b, c] } as Segment;
    expect(closest(model, s, [500, 300])).toMatchObject({ distance: 300, depth: 600, sigma: 50 });
    expect(closest(model, s, [1500, 0])).toMatchObject({ distance: 0, depth: null });
    expect(closest(model, s, [1500, 0])!.step).toBeUndefined();
    expect(depthRange(s.ground!)).toEqual({ min: 400, max: 800, gaps: true, onSite: false });
  });
  it('tells no depth between two points with a wall or bank in between', () => {
    const [a, b] = [{ point: 'a', terrain: 0, depth: 600, sigma: 30, step_after: true }, { point: 'b', terrain: 900, depth: 600, sigma: 30 }];
    const s = { ...line('g-power-garage'), polyline: [[0, 0, -600], [1000, 0, 300]], ground: [a, b] } as Segment;
    expect(closest(model, s, [500, 0])).toMatchObject({ depth: null, step: true });
    expect(closest(model, s, [-100, 0])!.depth).toBe(600);
    expect(closest(model, s, [1100, 0])!.depth).toBe(600);
    expect(depthRange(s.ground!)).toMatchObject({ min: 600, max: 600, gaps: true });
    expect(depthRange([b, a].map((g) => ({ ...g, step_after: undefined })) as never)).toMatchObject({ gaps: false });
  });
  it('says that a wall lies between the place and a line', () => {
    const ground = [{ point: 'a', terrain: 0, depth: 600, sigma: 30 }, { point: 'b', terrain: 0, depth: 600, sigma: 30 }];
    const s = { ...line('g-power-garage'), polyline: [[0, 0, -600], [3000, 0, -600]], ground } as Segment;
    const wall = { id: 'e-w', type: 'site:garden_wall', state: 'existing', closed: false, line: [[0, 400, 0], [3000, 400, 0]] };
    const behind = (y: number, change = {}) => closest(new Model({ ...model.geo, site: { ...model.geo.site!, barriers: [{ ...wall, ...change } as never], banks: [] } }), s, [1500, y])!.behindStep ?? false;
    expect([behind(900), behind(300), behind(900, { state: 'planned' }), behind(900, { props: { 'site.level': true } }), behind(900, { type: 'site:fence' })]).toEqual([true, false, false, false, false]);
    expect(behind(900, { type: 'site:fence', foot: [[0, 500, 0], [3000, 500, 0]] })).toBe(true);
  });
  it('takes over the weaker source, the state and an uncertain place', () => {
    const ground = [{ point: 'a', terrain: 0, depth: 750, sigma: 30, depth_provenance: 'survey' }, { point: 'b', terrain: 0, depth: 750, sigma: 30, depth_provenance: 'assumed' }];
    const s = { ...line('g-power-garage'), state: 'planned', polyline: [[0, 0, -750], [1000, 0, -750]], ground } as Segment;
    expect(closest(model, s, [500, 0])).toMatchObject({ depth: 750, source: 'assumed', state: 'planned', certain: true });
    expect(depthRange(s.ground!)).toMatchObject({ onSite: false });
    expect(depthRange([s.ground![0]])).toMatchObject({ onSite: true });
    const loose = new Model({ ...model.geo, points: model.geo.points.map((p) => (p.id === 'p-power-1' ? { ...p, determined: false } : p)) });
    const at = line('g-power-garage').polyline[line('g-power-garage').ground!.findIndex((g) => g?.point === 'p-power-1')];
    expect(around(loose, at).find((x) => x.id === 'g-power-garage')).toMatchObject({ certain: false });
  });
  it('lists a trench without lines, and a device whose depth nobody knows', () => {
    const site = model.geo.site!;
    const [trench] = site.trenches;
    const bare = new Model({ ...model.geo, site: { ...site, trenches: [{ ...trench, segments: [] }] },
      systems: model.geo.systems.map((s) => ({ ...s, segments: [], nodes: s.nodes.filter((n) => n.id === 'n-garden-hydrant').map((n) => ({ ...n, size: [40, 40, 20], mounting_height: 0, position: [n.position[0], n.position[1], n.ground!.terrain], ground: { ...n.ground!, depth: null } })) })) } as typeof model.geo);
    expect(around(bare, trench.line[0])).toMatchObject([{ id: trench.id, empty: true }]);
    const tap = model.geo.systems.flatMap((s) => s.nodes).find((n) => n.id === 'n-garden-hydrant')!;
    expect(around(bare, tap.position)).toMatchObject([{ id: 'n-garden-hydrant', depth: null }]);
  });
  it('lists a line whose uncertain part may lie here, though its nearest part does not', () => {
    const g = (point: string, sigma: number) => ({ point, terrain: 0, depth: 500, sigma, depth_provenance: 'survey' });
    const s = { ...line('g-power-garage'), polyline: [[0, 1100, 0], [30000, 1100, 0], [30000, -1150, 0], [0, -1150, 0]], ground: [g('a', 5), g('b', 5), g('c', 400), g('d', 400)] } as unknown as Segment;
    expect(closest(model, s, [500, 0], 1000)).toMatchObject({ distance: 1150, sigma: 400 });
    expect(closest(model, { ...s, polyline: s.polyline.slice(0, 2), ground: s.ground!.slice(0, 2) }, [500, 0], 1000)).toBeNull();
  });
  it('counts to the corner of a device, and keeps a trench that alone has a depth', () => {
    const cistern = model.geo.systems.flatMap((s) => s.nodes).find((n) => n.id === 'n-cistern')!;
    const corner = [cistern.position[0] + cistern.size[0] / 2 + 600, cistern.position[1] + cistern.size[1] / 2 + 600];
    expect(around(model, corner).map((x) => x.id)).toContain('n-cistern');
    const unknown = new Model({ ...model.geo, systems: model.geo.systems.map((s) => ({ ...s, segments: s.segments.map((x) => ({ ...x, ground: x.ground?.map((g) => g && { ...g, depth: null }) })) })) } as typeof model.geo);
    const trench = model.geo.site!.trenches.find((x) => x.ground.some((g) => g?.depth))!;
    const at = trench.line[trench.ground.findIndex((g) => g?.depth)];
    expect(around(model, at).map((x) => x.id)).not.toContain(trench.id);
    expect(around(unknown, at).map((x) => x.id)).toContain(trench.id);
  });
  it('lists what somebody came across, also at a single spot', () => {
    const ground = [{ point: 'p-lawn-1', terrain: 0, depth: 300, sigma: 30, depth_provenance: 'survey' }];
    const seen = new Model({ ...model.geo, site: { ...model.geo.site!, found: [{ id: 'found-1', kind: 'cable', spots: [[5000, -7000, -300]], ground }] } } as typeof model.geo);
    expect(around(seen, [5000, -7400])).toMatchObject([{ id: 'found-1', found: true, distance: 400, depth: 300 }]);
    expect(passing(seen, [5000, -7400], around(seen, [5000, -7400]))).toEqual([]);
    expect(passing(seen, [5000, -10000], [])).toEqual([{ id: 'found-1', distance: 3000 }]);
    expect(passing(seen, [5000, -17500], [])).toEqual([]);
    const far = { id: 'found-2', kind: 'pipe', spots: [[-15000, 5000, 0], [15000, 5000, 0]], ground: [ground[0], ground[0]] };
    const two = new Model({ ...model.geo, site: { ...model.geo.site!, found: [far, { ...far, spots: [[0, 20000, 0]], ground }] } } as typeof model.geo);
    expect(passing(two, [0, 0], []).map((x) => [x.id, Math.round(x.distance)])).toEqual([['found-2', 15811]]);
  });
  it('lists the known part of a line, and nothing in its gap', () => {
    const g = (point: string) => ({ point, terrain: 0, depth: 600, sigma: 30, depth_provenance: 'survey' });
    const x = { id: 'g-lost', name: null, kind: 'line', type: 'elec:cable', state: 'existing', missing: [{ id: 'p-wall', name: null, kind: 'point' }],
      runs: [{ line: [[0, -20000, -600], [2000, -20000, -600]], ground: [g('a'), g('b')] }, { line: [[8000, -20000, -600]], ground: [g('c')] }] };
    const seen = new Model({ ...model.geo, site: { ...model.geo.site!, unplaced: [x] } } as unknown as typeof model.geo);
    expect(around(seen, [1000, -20500])).toMatchObject([{ id: 'g-lost', partly: true, distance: 500, depth: 600 }]);
    expect(around(seen, [8000, -20700])).toMatchObject([{ id: 'g-lost', partly: true, distance: 700, depth: 600 }]);
    expect(around(seen, [5000, -20000])).toEqual([]);
  });
  it('never lists the part of a line inside the house', () => {
    const inside = line('g-power-gate').polyline[1];
    expect(closest(model, line('g-power-gate'), inside)!.distance).toBeGreaterThan(500);
    expect(closest(model, line('g-power-garage'), inside)!.id).toBe('g-power-garage');
  });
  it('tells what lies around a place between house and valves', () => {
    const [x, y] = line('g-irrigation-main').polyline[3];
    const found = around(model, [x, y, 0]);
    expect(found[0]).toMatchObject({ id: 'g-irrigation-main', distance: 0, depth: 450 });
    expect(around(model, [5000, -7000, 0])).toEqual([]);
  });
  it('knows the height of the terrain, and none below the house', () => {
    const { site } = model.geo;
    expect(terrainAt(site!, [10600.7, -9995.4])).toBeCloseTo(-600, 0);
    expect(terrainAt(site!, [5000, 4000])).toBeNull();
  });
});

describe('the plot in the model', () => {
  it('cuts a line where it leaves the house', () => {
    expect(runsOf(line('g-power-gate')).map((r) => r.outside)).toEqual([false, true]);
    expect(sharesOf(model, line('g-hydrant'))).toEqual([{ storey: '', room: null, length: expect.closeTo(line('g-hydrant').length, 0) }]);
  });
  it('gives things outside no storey and no room', () => {
    expect(model.entities.get('n-cistern')).toMatchObject({ storey: null, rooms: [] });
    expect(model.label('n-valve-box', 'de')).toBe('Ventilkasten');
    expect(model.storeysOf(['g-hydrant'])).toEqual([]);
  });
  it('draws nothing of a plot for a building without one', () => {
    expect(buildParts(load('terraced-house')).filter((p) => p.outside)).toEqual([]);
    expect(buildParts(model).filter((p) => p.outside).map((p) => p.role)).toEqual(expect.arrayContaining(['ground', 'area', 'barrier', 'object', 'trench', 'coverage', 'tube']));
  });
  it('keeps scope and see-through ground in the link', () => {
    const s = decodeState('scope=plot&ground=clear', model);
    expect(s).toMatchObject({ scope: 'plot', earth: true });
    expect(encodeState(s, model)).toBe('scope=plot&ground=clear');
    expect(decodeState('scope=plot&ground=clear', load('terraced-house'))).toMatchObject({ scope: 'all', earth: false });
  });
});

describe('a campus', () => {
  const campus = load('office');
  const parts = buildParts(campus);
  const of = (id: string) => parts.filter((p) => p.entity.id === id);
  it('shows what stands on the plot in the shape of its template, at its place', () => {
    const car = of('e-car-1');
    expect(car.length).toBe(2); // white, and black for windows and wheels
    const xs = car.flatMap((p) => p.mesh.position.filter((_, i) => i % 3 === 0));
    expect(Math.min(...xs)).toBeGreaterThan(71000); // the first charging space reaches from 71 m to 73.5 m
    expect(Math.max(...xs)).toBeLessThan(73500);
  });
  it('paints the lines between parking spaces and the ground of those that are kept for somebody', () => {
    expect(of('e-parking-a2').map((p) => p.color)).toEqual(expect.arrayContaining(['road_paint', 'road_green']));
    expect(of('e-parking-b1').map((p) => p.color)).not.toContain('road_green');
  });
});

it('gives both heights of a bank that is higher at one end', () => {
  const foot: P3[] = [[0, 0, -200], [9000, 0, -200]];
  expect(bankHeights({ top: [[0, 3000, 1800], [9000, 3000, 1100]], foot })).toEqual([1300, 2000]);
});
