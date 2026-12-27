import { readFileSync } from 'node:fs';
import { describe, expect, it, vi } from 'vitest';
import { type Geometry, type P3, parseGeometry, type Roof } from '../src/contract.ts';
import { cross, dot, sub } from '../src/geometry/mesh.ts';
import { sliceSolid } from '../src/geometry/slice.ts';
import { inRing, Model } from '../src/model.ts';
import { coveringColor, edgeLook, lookFacts, patternOf, rafterDepth } from '../src/rooflook.ts';
import type { Part } from '../src/scene/batch.ts';
import { buildParts } from '../src/scene/parts.ts';
import { cutFaces } from '../src/scene/caps.ts';
import { Eaves, PATTERNS } from '../src/scene/roofs.ts';
import { makeStyler, shown } from '../src/scene/styles.ts';
import { initialState, type ViewState } from '../src/state.ts';

/** The detached house: a gable roof with clay tiles, 300 mm over the gable walls and 500 mm over the others. */
function house(change: (roof: Roof, geo: Geometry) => void = () => {}): Model {
  const geo = JSON.parse(readFileSync(new URL('../../examples/detached-house/derived/geometry.json', import.meta.url), 'utf8')) as Geometry;
  change(geo.roofs[0], geo);
  return new Model(parseGeometry(geo));
}
type Drawn = Part & { mesh: { position: number[]; look?: number[] }; dashed?: boolean };
const partsOf = (model: Model) => (buildParts(model) as unknown as Drawn[]).filter((p) => p.entity.kind === 'roof').map((p) => ({ ...p, state: p.state ?? p.entity.status.state, solids: p.solids ?? [] }));
function drawn(model: Model, patch: Partial<ViewState> = {}, theme: 'light' | 'dark' = 'light') {
  const style = makeStyler({ state: { ...initialState(), ...patch }, model, theme, level: null, traced: new Set(), hover: null, cutaway: new Set(), hidden: new Set(), lit: new Set(), overrides: new Map() });
  return partsOf(model).map((p) => ({ ...p, style: style(p) })).filter((p) => p.style.visible);
}
const colors = (parts: Drawn[]) => [...new Set(parts.map((p) => p.color))].sort();
const kinds = (parts: Drawn[]) => [...new Set(parts.flatMap((p) => p.mesh.look?.filter((_, i) => i % 3 === 2) ?? []))].filter((k) => k > 0).sort();
const points = (p: Drawn) => Array.from({ length: p.mesh.position.length / 3 }, (_, i) => p.mesh.position.slice(i * 3, i * 3 + 3) as P3);

describe('a roof of which nobody has said more than its tiles', () => {
  const parts = drawn(house());
  it('has tiles, wood in front and below, and the plaster of the rooms inside', () => {
    expect(colors(parts)).toEqual(['ceiling', 'roof', 'trim_wood']);
    expect(kinds(parts)).toEqual([PATTERNS.tiles, PATTERNS.boards]);
  });
  it('stays where it was measured: only tiles stand out, by 2 cm at the sides and less than a hand above', () => {
    const all = partsOf(house());
    const [plain, dressed] = [all.filter((p) => !p.look), all.filter((p) => p.look === 'on')].map((x) => x.flatMap(points));
    for (const k of [0, 1, 2]) {
      const [low, high] = [Math.min(...plain.map((p) => p[k])), Math.max(...plain.map((p) => p[k]))];
      expect(Math.min(...dressed.map((p) => p[k]))).toBeGreaterThan(low - 20);
      expect(Math.max(...dressed.map((p) => p[k]))).toBeLessThan(high + (k === 2 ? 90 : 20));
    }
  });
  it('has boards below only where the roof hangs over', () => {
    const boards = parts.filter((x) => x.color === 'trim_wood' && x.mesh.look).flatMap(points);
    expect(boards.length).toBeGreaterThan(0);
    expect(boards.filter(([x, y]) => x > 1 && x < 10719 && y > 1 && y < 8719)).toEqual([]);
  });
});

describe('where one does not look at the roof as it is', () => {
  for (const [name, patch] of [['x-ray', { mode: 'xray' }], ['colours that tell the source', { color: 'provenance' }]] as [string, Partial<ViewState>][]) {
    it(`${name}: no trim and no edge rows`, () => {
      const parts = drawn(house((r) => (r.trim = { front: 'none', below: 'open' })), patch);
      expect(parts.length).toBeGreaterThan(0);
      expect(parts.filter((p) => p.look === 'on')).toEqual([]);
      expect(parts.some((p) => p.look === 'off')).toBe(true);
    });
  }
  it('the structure alone: no roof over it', () => expect(drawn(house(), { structure: 'only' })).toEqual([]));
  it('the fascia has the colour of the roof there', () => {
    const color = (mode: ViewState['mode']) => {
      const all = drawn(house(), { mode });
      return [all.find((p) => p.color === 'trim_wood' && p.bare === 'roof')!, all.find((p) => p.color === 'roof')!].map((p) => p.style.color);
    };
    const [xray, solid] = [color('xray'), color('solid')];
    expect(xray[0]).toEqual(xray[1]);
    expect(solid[0]).not.toEqual(solid[1]);
  });
});

it('open eaves show rafters and the boards on them', () => {
  const parts = drawn(house((r) => (r.trim = { front: 'none', below: 'open' })));
  expect(parts.some((p) => p.look === 'off')).toBe(false);
  const wood = parts.filter((p) => p.look === 'on' && p.color === 'trim_wood');
  expect(wood.some((p) => p.mesh.look)).toBe(true); // the boards
  expect(wood.length).toBe(1); // the rafters of this house are recorded, so none are invented
  const bare = drawn(house((r, geo) => {
    r.trim = { front: 'none', below: 'open' };
    geo.elements = geo.elements.filter((e) => !/rafter/.test(e.type));
  }));
  expect(bare.filter((p) => p.look === 'on' && p.color === 'trim_wood').length).toBe(1 + 2); // the boards, and the rafters of each side
  expect(colors(parts)).toContain('facade'); // the wall goes on between the rafters
});

it('one edge can differ', () => {
  const parts = drawn(house((r) => {
    r.trim = { front: 'wood' };
    r.planes[0].trims = [{ side: 0, front: 'metal' }];
  }));
  expect(colors(parts)).toEqual(['ceiling', 'roof', 'trim_metal', 'trim_wood']);
});

it('ridge, eaves and verge are told apart', () => {
  const model = house();
  const [roof] = model.geo.roofs;
  const eaves = new Eaves(model);
  const side = eaves.side(roof, roof.planes[0])!;
  expect([0, 1, 2, 3].map((k) => eaves.runs(side, k).map((r) => r.at).join())).toEqual(['free', 'free', 'joint', 'free']);
});

it('no tile at the edge shows its back from above', () => {
  const model = house();
  const [plane] = model.geo.roofs[0].planes;
  const n = cross(sub(plane.ring[1], plane.ring[0]), sub(plane.ring[3], plane.ring[0]));
  const rows = partsOf(model).filter((p) => p.look === 'on' && p.color === 'roof').flatMap((p) => {
    const at = points(p);
    return Array.from({ length: at.length / 3 }, (_, i) => at.slice(i * 3, i * 3 + 3));
  });
  expect(rows.length).toBeGreaterThan(100);
  const high = (p: P3) => dot(sub(p, plane.ring[0]), n) / Math.hypot(...n);
  const south = rows.filter((t) => t.every((p) => p[1] < 4000 && high(p) > 3));
  expect(south.length).toBeGreaterThan(50);
  expect(south.filter((t) => dot(cross(sub(t[1], t[0]), sub(t[2], t[0])), n) < -1e3)).toEqual([]);
});

it('a roof whose look fails is drawn without it', () => {
  const quiet = vi.spyOn(console, 'error').mockImplementation(() => {});
  const broken = vi.spyOn(Eaves.prototype, 'runs').mockImplementation(() => {
    throw new Error('broken');
  });
  const parts = drawn(house());
  broken.mockRestore();
  expect(colors(parts)).toEqual(['ceiling', 'roof']);
  expect(quiet).toHaveBeenCalled();
  quiet.mockRestore();
});

it('a flat roof is plain, and a planned roof is not faint', () => {
  const flat = drawn(house((r) => r.planes.forEach((p) => {
    p.material = null;
    p.pitch_deg = 3;
  })));
  expect(kinds(flat)).toEqual([]);
  expect(colors(flat)).toContain('trim_metal');
  for (const p of drawn(house((r) => (r.state = 'planned')), { states: ['existing', 'planned'] })) {
    expect(p.style.alpha).toBe(1);
    expect(p.dashed).toBeFalsy();
  }
});

it('colours: named ones, own ones and those of the material', () => {
  const model = house();
  const [roof] = model.geo.roofs;
  const p = roof.planes[0];
  expect(coveringColor(model, roof, p)).toBe('roof');
  expect(coveringColor(model, { ...roof, covering_color: 'anthracite' }, p)).toBe('roof_anthracite');
  expect(coveringColor(model, { ...roof, covering_color: '#336699' }, p)).toBe('~#336699');
  const [light, dark] = [shown('~#336699', 'light'), shown('~#336699', 'dark')];
  light.forEach((v, i) => expect(dark[i]).toBeLessThan(v));
  expect(['slate', 'standing seam zinc', 'concrete roof tiles', 'bitumen sheet', 'gravel', null].map((m) => patternOf(model, m, 30))).toEqual(['slate', 'seam', 'tiles', 'sheet', 'gravel', 'tiles']);
});

it('what was entered, and what is drawn without it', () => {
  const [roof] = house().geo.roofs;
  const p = roof.planes[0];
  expect(edgeLook(roof, p, 0)).toMatchObject({ front: 'wood', below: 'slope' });
  const trim = { front: 'wood', below: 'level', color: 'white' } as const;
  const said: Roof = { ...roof, trim, planes: [{ ...p, trims: [{ side: 0, ...trim, instead: 'opening' }] }] };
  expect(edgeLook(said, said.planes[0], 0)).toMatchObject({ below: 'slope', frontColor: 'roof_white' });
  expect(lookFacts(said)).toMatchObject({ differ: 0, instead: ['opening'], covering: ['clay tiles'] });
  expect(lookFacts(roof)).toMatchObject({ trim: null, color: null });
});

it('a dormer with a gable has a sheet in its valleys that ends level, and boards down to the roof below', () => {
  const model = house((roof, geo) => {
    const planes = [[[5200, 300, 5000], [7000, 300, 6200], [7000, 2629.75, 6200], [5200, 1129.75, 5000]], [[7000, 300, 6200], [8800, 300, 5000], [8800, 1129.75, 5000], [7000, 2629.75, 6200]]] as P3[][];
    geo.roofs.push({ ...structuredClone(roof), id: 'e-gable', planes: planes.map((ring, i) => ({ ...structuredClone(roof.planes[0]), id: `side-${i}`, ring, underside: ring.map(([x, y, z]): P3 => [x, y, z - 360]), holes: [], pitch_deg: 33.7 })) });
  });
  const parts = drawn(model).filter((p) => p.entity.id === 'e-gable');
  const sheet = parts.filter((p) => p.color === 'metal').flatMap(points);
  expect(sheet.length).toBe(2 * 2 * 6); // two valleys, each on both sides, of two triangles
  const heights = sheet.map((p) => p[2]);
  for (const end of [5000, 6200]) expect(heights.filter((z) => Math.abs(z - end) < 12).length).toBe(sheet.length / 2);
  // 5000 mm is above the other roof along the whole edge, but its lower part is hidden there from about the middle on
  const front = (color: string) => parts.filter((p) => p.color === color && !p.mesh.look).flatMap((p) => points(p)).filter((p) => Math.abs(p[0] - 5200) < 0.5);
  const reach = (color: string) => Math.max(...front(color).map((p) => p[1]));
  expect(reach('trim_wood')).toBeGreaterThan(1100);
});

it('a planned roof hides the one below it only with the plan', () => {
  const model = house((roof, geo) => geo.roofs.push({ ...structuredClone(roof), id: 'e-new', state: 'planned' }));
  const seen = (patch: Partial<ViewState>) => [...new Set(drawn(model, patch).map((p) => p.entity.id))].sort();
  expect(seen({})).toEqual(['e-roof']);
  expect(seen({ states: ['existing', 'planned'] })).toEqual(['e-new', 'e-roof']);
});

describe('the boards at the eaves', () => {
  type Rafter = Geometry['elements'][number];
  const rafters = (geo: Geometry) => geo.elements.filter((e) => e.type === 'core:rafter' && e.id.endsWith('south'));
  /** Distance of a place from the covering in the south at right angles, and how far it lies up the slope. */
  const place = (roof: Roof) => {
    const [a, b, c] = roof.planes[0].ring;
    const n = cross(sub(b, a), sub(c, b));
    const long = Math.hypot(...n);
    const unit = n.map((x) => x / long) as P3;
    return (p: P3) => ({ deep: -dot(sub(p, a), unit), up: dot(sub(p, a), [0, unit[2], -unit[1]]) });
  };
  const wood = (model: Model) => drawn(model).filter((p) => p.color === 'trim_wood').flatMap(points).filter((p) => p[1] < 1);
  const reach = (model: Model) => {
    const at = place(model.geo.roofs[0]);
    return Math.max(...wood(model).map((p) => at(p).deep));
  };
  const lined = (change: (geo: Geometry) => void = () => {}) => house((roof, geo) => { // 120 mm more of insulation and plasterboard inside
    for (const p of roof.planes) {
      p.thickness = { ...p.thickness, value: 420 };
      const more = 120 / Math.cos((p.pitch_deg * Math.PI) / 180);
      p.underside = p.underside.map(([x, y, z]): P3 => [x, y, z - more]);
    }
    change(geo);
  });
  const depth = (model: Model, plan = false) => rafterDepth(model, model.geo.roofs[0], model.geo.roofs[0].planes[0], plan);

  it('go down square to the roof, then parallel to it up to the wall', () => {
    const model = house();
    const at = place(model.geo.roofs[0]);
    const places = wood(model).map((p) => ({ ...at(p), y: p[1] }));
    expect(Math.min(...places.map((p) => p.up))).toBeGreaterThan(-1);
    const lowest = places.filter((p) => p.up < 1);
    expect(Math.max(...lowest.map((p) => p.deep))).toBeCloseTo(300, 0);
    expect(Math.min(...lowest.map((p) => p.deep))).toBeCloseTo(0, 0);
    const below = places.filter((p) => p.deep > 299);
    expect(Math.max(...below.map((p) => p.y))).toBeCloseTo(0, 0);
    expect(Math.max(...places.map((p) => p.deep))).toBeLessThan(301);
  });
  it('stay plumb where the cut is plumb', () => {
    const model = house((roof) => roof.planes.forEach((p) => (p.underside = p.ring.map(([x, y, z]): P3 => [x, y, z - 384.2]))));
    const front = wood(model).filter((p) => p[1] < -499);
    expect(Math.min(...front.map((p) => p[2]))).toBeCloseTo(3312, 0);
  });
  it('end below the rafters, not below what lines the roof inside, and the wall goes on up to them', () => {
    expect(depth(lined())).toBeCloseTo(276.6, 0);
    expect(reach(lined())).toBeCloseTo(296.6, 0);
    const wall = drawn(lined()).filter((p) => p.color === 'facade').flatMap(points);
    expect(wall.some((p) => Math.abs(p[1]) < 1 && p[0] > 1000)).toBe(true);
    expect(drawn(lined(), { mode: 'xray' }).filter((p) => p.look === 'on')).toEqual([]);
  });
  it('go by the deepest of the rafters that reach the eaves', () => {
    const move = (e: Rafter, by: (p: P3) => P3) => e.solids.forEach((s) => (s.bottom = s.bottom.map(by)));
    const two = lined((geo) => rafters(geo).forEach((e) => move({ ...e, solids: e.solids.slice(8) } as Rafter, ([x, y, z]) => [x, y, z - 50])));
    expect(depth(two)).toBeCloseTo(276.6 + 50 * Math.cos((38.66 * Math.PI) / 180), 0);
    expect(reach(two)).toBeCloseTo(depth(two)! + 20, 0);
  });
  it('are as deep as the roof where no rafter reaches the eaves', () => {
    const short = lined((geo) => rafters(geo).forEach((e) => e.solids.forEach((s) => {
      for (const ring of [s.bottom, s.top]) ring.forEach((p, i) => p[1] < 1000 && (ring[i] = [p[0], p[1] + 1000, p[2] + 800]));
    })));
    expect(depth(short)).toBeNull();
    expect(reach(short)).toBeCloseTo(420, 0);
  });
  it('go by the layers when there are some', () => {
    const layer = (fn: string, value: number | null) => ({ id: fn, function: fn, material: 'x', thickness: { value, sigma: null, provenance: 'plan', determined: value !== null }, remainder: false });
    const layers = (rafter: number | null) => lined((geo) => (geo.roofs[0].planes[0].layers = [layer('boards', 100), layer('rafters', rafter), layer('membrane', null), layer('covering', 60)] as unknown as Roof['planes'][number]['layers']));
    expect(depth(layers(200))).toBe(260);
    expect(depth(layers(null))).toBeCloseTo(276.6, 0); // by the rafters that are recorded
  });
  /** The cut faces at x = 5000 from the south, as places in the section. */
  const cut = (model: Model, patch: Partial<ViewState> = {}) => cutFaces(drawn(model, patch), { normal: [1, 0, 0], d: 5000 }).flatMap((c) => c.rings).flat();
  it('are where a section ends in front of the wall, and over the house it shows all of the roof', () => {
    const model = lined();
    const at = place(model.geo.roofs[0]);
    const deepest = (ps: P3[]) => Math.max(...ps.map((p) => at(p).deep));
    const front = cut(model).filter((p) => p[1] < -1);
    expect(deepest(front)).toBeCloseTo(296.6, 0);
    expect(deepest(cut(model).filter((p) => p[1] > -1 && p[1] < 2000))).toBeCloseTo(420, 0);
    expect(cut(model).some((p) => Math.abs(p[1]) < 1 && at(p).deep > 419)).toBe(true); // straight down on the wall
    expect(deepest(cut(model, { mode: 'xray' }).filter((p) => p[1] < -1))).toBeCloseTo(420, 0); // there the body itself
  });
  it('are not there with open eaves, so a section ends at the rafters or between them at the sheathing', () => {
    const open = lined((geo) => (geo.roofs[0].trim = { below: 'open' }));
    const at = place(open.geo.roofs[0]);
    expect(Math.max(...cut(open).filter((p) => p[1] < -1).map((p) => at(p).deep))).toBeCloseTo(55, 0);
    const own = lined((geo) => {
      geo.roofs[0].trim = { below: 'open' };
      geo.elements = geo.elements.filter((e) => !/rafter/.test(e.type));
    });
    const through = [...Array(12)].map((_, i) => cutFaces(drawn(own), { normal: [1, 0, 0], d: 5000 + i * 70 }).flatMap((c) => c.rings).flat().filter((p) => p[1] < -1)).map((ps) => Math.round(Math.max(...ps.map((p) => at(p).deep))));
    expect([...new Set(through)].sort((a, b) => a - b)).toEqual([55, 420]); // nobody knows the rafters: as deep as the roof
  });
  it('do not go by rafters that are gone, and by planned ones only with the plan', () => {
    const all = (state: string) => lined((geo) => rafters(geo).forEach((e) => (e.state = state as Rafter['state'])));
    expect([depth(all('removed')), depth(all('removed'), true)]).toEqual([null, null]);
    expect(reach(all('removed'))).toBeCloseTo(420, 0);
    const planned = all('planned');
    expect(depth(planned)).toBeNull();
    expect(depth(planned, true)).toBeCloseTo(276.6, 0);
    const deep = (patch: Partial<ViewState>) => {
      const at = place(planned.geo.roofs[0]);
      return Math.max(...drawn(planned, patch).filter((p) => p.color === 'trim_wood').flatMap(points).filter((p) => p[1] < 1).map((p) => at(p).deep));
    };
    expect(deep({})).toBeCloseTo(420, 0);
    expect(deep({ states: ['existing', 'planned'] })).toBeCloseTo(296.6, 0);
    const both = lined((geo) => { geo.roofs[0].state = 'planned'; rafters(geo).forEach((e) => (e.state = 'planned')); });
    expect(depth(both)).toBeCloseTo(276.6, 0); // a planned roof is only there with its planned rafters
  });
  it('are drawn with the rafters below them that are there', () => {
    const count = (state: string, patch: Partial<ViewState> = {}) => drawn(house((roof, geo) => {
      roof.trim = { below: 'open' };
      for (const e of geo.elements) if (/rafter/.test(e.type)) e.state = state as Rafter['state'];
    }), patch).filter((p) => p.look === 'on' && p.solids.some((s) => s.top.every(([, , z], i) => z > s.bottom[i][2])) && p.color !== 'roof').length;
    expect(count('existing')).toBe(0);
    expect(count('removed')).toBeGreaterThan(0);
    expect(count('planned')).toBeGreaterThan(0);
    expect(count('planned', { states: ['existing', 'planned'] })).toBe(0);
  });
  it('leave no gap below the row of tiles at the eaves', () => {
    const model = house();
    const roof = model.geo.roofs[0];
    const at = place(roof);
    const [a, b, c] = roof.planes[0].ring;
    const n = cross(sub(b, a), sub(c, b));
    const width = Math.abs(b[0] - a[0]);
    const closed = drawn(model).filter((p) => p.color === 'roof' && p.look === 'on').flatMap((p) => {
      const ps = points(p);
      return Array.from({ length: ps.length / 3 }, (_, i) => ps.slice(i * 3, i * 3 + 3));
    }).filter((t) => dot(cross(sub(t[1], t[0]), sub(t[2], t[0])), n) < 0 && t.every((p) => at(p).up > -7 && at(p).up < 1) && Math.max(...t.map((p) => at(p).up)) - Math.min(...t.map((p) => at(p).up)) > 5);
    // each piece has two such triangles, together as wide as the eaves is long twice
    expect(closed.reduce((sum, t) => sum + Math.max(...t.map((p) => p[0])) - Math.min(...t.map((p) => p[0])), 0)).toBeCloseTo(2 * width, -1);
  });
  it('have no line below a level box where the roof ended without it', () => {
    const model = house((roof) => {
      const p = roof.planes[0];
      const [low, inner] = [3300, -312.6];
      roof.trim = { front: 'wood', below: 'level' };
      p.trims = [{ side: 0, front: 'wood', below: 'level', box: { bottom: [[-300, -500, low], [11020, -500, low], [11020, 0, low], [-300, 0, low]], top: [[-300, -500, 3696.2], [11020, -500, 3696.2], [11020, 0, 3712], [-300, 0, 3712]] } as NonNullable<Roof['cheeks']>[number] }];
      expect(p.underside[0][1]).toBeCloseTo(inner, 0);
    });
    const lines = (patch: Partial<ViewState>) => drawn(model, patch).filter((p) => p.color === 'roof').flatMap((p) => (p as unknown as { edges: [P3, P3][] }).edges);
    const old = (l: [P3, P3][]) => l.filter((x) => x.some((p) => Math.abs(p[1] + 312.6) < 1));
    expect(old(lines({}))).toEqual([]);
    expect(old(lines({ mode: 'xray' })).length).toBeGreaterThan(0);
  });
});

describe('a section through a roof', () => {
  interface Invented { name: string; storeys: Partial<Geometry['storeys'][number]>[]; walls: Partial<Geometry['walls'][number]>[]; roofs: Roof[] }
  const all = JSON.parse(readFileSync(new URL('../../geometry/testdata/roofs-over-walls.json', import.meta.url), 'utf8')) as Invented[];
  type Kind = 'open' | 'lined';
  const dress = (r: Roof, kind: Kind) => {
    if (kind === 'open') r.trim = { below: 'open' };
    else for (const p of r.planes) {
      const layer = (fn: string, share: number) => ({ id: fn, function: fn, material: 'x', thickness: { ...p.thickness, value: p.thickness.value! * share }, remainder: false });
      p.layers = [layer('boards', 0.5), layer('rafters', 0.3), layer('covering', 0.2)] as unknown as Roof['planes'][number]['layers'];
    }
  };
  const invented = (h: Invented, kind: Kind) => house((_, geo) => {
    const [storey, wall] = [geo.storeys[0], geo.walls[0]];
    for (const [k, v] of Object.entries(geo)) if (Array.isArray(v)) (geo as unknown as Record<string, unknown[]>)[k] = [];
    delete geo.site;
    geo.storeys = h.storeys.map((s, order) => ({ ...storey, rooms: [], outline_parts: [], ...s, order }));
    geo.walls = h.walls.map((w) => ({ ...wall, faces: [], openings: [], layers: [], ...w }));
    geo.roofs = structuredClone(h.roofs);
    for (const r of geo.roofs) dress(r, kind);
  });
  /** What lies above a place of a section, from below to above. */
  const over = (rings: P3[][], u: (p: P3) => number, at: number) => {
    const found = rings.flatMap((ring) => {
      const z = ring.flatMap((p, i) => {
        const q = ring[(i + 1) % ring.length];
        const [a, b] = [u(p) - at, u(q) - at];
        return a > 0 !== b > 0 ? [p[2] + ((q[2] - p[2]) * a) / (a - b)] : [];
      }).sort((a, b) => a - b);
      return z.flatMap((low, i) => (i % 2 || i + 1 >= z.length ? [] : [[low, z[i + 1]]]));
    }).sort((a, b) => a[0] - b[0]);
    const whole: number[][] = [];
    for (const [low, high] of found) {
      const last = whole.at(-1);
      if (last && low <= last[1] + 1) last[1] = Math.max(last[1], high);
      else whole.push([low, high]);
    }
    return whole;
  };
  /** The roof as it looks and as it was recorded, cut by a plane. */
  const both = (model: Model) => {
    const parts = partsOf(model).filter((p) => p.role === 'roof');
    const [looks, is] = [parts.filter((p) => p.look !== 'off'), parts.filter((p) => p.look !== 'on')];
    return (plane: { normal: P3; d: number }) => [looks, is].map((some) => cutFaces(some, plane).flatMap((c) => c.rings));
  };

  it.each(all.flatMap((h) => (['open', 'lined'] as const).map((kind) => [h.name, kind, h] as const)))('leaves no gap over a wall: %s, %s', (_, kind, h) => {
    const model = invented(h, kind);
    const cut = both(model);
    const gaps = new Set<string>();
    let looked = 0;
    for (const w of model.geo.walls.filter((w) => w.state !== 'removed' && w.state !== 'planned')) for (const s of w.solids) {
      const sides = s.bottom.map((a, i) => [a, s.bottom[(i + 1) % s.bottom.length]]);
      const [a, b] = sides.reduce((x, y) => (Math.hypot(...sub(y[1], y[0])) > Math.hypot(...sub(x[1], x[0])) ? y : x));
      const long = Math.hypot(b[0] - a[0], b[1] - a[1]);
      const along: P3 = [(b[0] - a[0]) / long, (b[1] - a[1]) / long, 0];
      const across = (p: P3) => p[1] * along[0] - p[0] * along[1];
      for (const t of [0.13, 0.87]) {
        const plane = { normal: along, d: dot(along, a) + t * long };
        const wall = sliceSolid(s, plane);
        if (!wall.length) continue;
        const [low, high] = [Math.min(...wall.flat().map(across)), Math.max(...wall.flat().map(across))];
        const [looks, is] = cut(plane);
        for (const v of [0.05, 0.5, 0.95]) {
          const at = low + (high - low) * v + 0.013;
          const top = over(wall, across, at).at(-1)?.[1] ?? NaN;
          for (const [from, to] of over(is, across, at).filter(([from]) => Math.abs(from - top) < 20)) { // the wall carries it
            looked++;
            if (!over(looks, across, at).some(([x, y]) => Math.abs(x - from) < 2 && Math.abs(y - to) < 2)) gaps.add(w.id!);
          }
        }
      }
    }
    expect(looked).toBeGreaterThan(40);
    expect([...gaps]).toEqual([]);
  });

  it('has the opening of a roof window as it is, also when the roof is lined', () => {
    for (const kind of ['open', 'lined'] as const) {
      const cut = both(house((roof) => dress(roof, kind)));
      for (const x of [5300, 7600, 9100]) {
        const [looks, is] = cut({ normal: [1, 0, 0], d: x });
        for (let y = 23; y < 8700; y += 60) {
          const [a, b] = [looks, is].map((rings) => over(rings, (p) => p[1], y).flat());
          expect(a.length, `${kind} ${x} ${y}`).toBe(b.length);
          a.forEach((z, i) => expect(z).toBeCloseTo(b[i], 0));
        }
      }
    }
  });

  it('has boards and rafters only in front of the house, also where a roof begins above the next floor or the attic stands back', () => {
    for (const [name, id] of [['walls of the attic that stand back', 'e-roof'], ['a wing whose eaves lie above the next floor', 'e-wing']]) {
      const model = invented(all.find((h) => h.name === name)!, 'open');
      const ring = model.geo.storeys[0].outline!;
      const middle = ring.reduce((m, p) => [m[0] + p[0] / ring.length, m[1] + p[1] / ring.length], [0, 0]);
      const inside = (p: P3) => inRing(ring, p[0], p[1]) && inRing(ring, p[0] + 100 * Math.sign(p[0] - middle[0]), p[1]) && inRing(ring, p[0], p[1] + 100 * Math.sign(p[1] - middle[1]));
      const boards = drawn(model).filter((p) => p.entity.id === id && p.mesh.look?.includes(PATTERNS.boards)).flatMap(points);
      expect(boards.filter(inside), name).toEqual([]);
    }
  });

  it('is closed below where the edge of a roof is flush with the wall', () => {
    const model = invented(all.find((h) => h.name.startsWith('a wing whose eaves'))!, 'open');
    const wing = model.geo.roofs.find((r) => r.id === 'e-wing')!;
    const front = drawn(model).filter((p) => p.entity.id === 'e-wing' && p.color === 'trim_wood').flatMap(points);
    const [a, b] = wing.planes[0].underside;
    expect(front.some((p) => Math.hypot(...sub(p, a)) < 2 || Math.hypot(...sub(p, b)) < 2)).toBe(true);
  });

  it('is that of a roof on posts where no wall stands below it', () => {
    for (const outline of [true, false]) {
      const model = house((roof, geo) => {
        roof.trim = { below: 'open' };
        geo.walls = [];
        geo.elements = [];
        if (!outline) for (const s of geo.storeys) [s.outline, s.outline_parts] = [null, []];
      });
      const plaster = drawn(model).filter((p) => p.color === 'ceiling' && p.look !== 'on').map(points).filter((ps) => ps.some((_, i) => i % 3 === 0 && inRing(ps.slice(i, i + 3), 4000, 2500)));
      expect(plaster).toEqual([]);
      const cut = both(model);
      const high = [0, 1, 2, 3, 4, 5, 6, 7].flatMap((i) => over(cut({ normal: [1, 0, 0], d: 5000 + 90 * i })[0], (p) => p[1], 2500).map(([low, up]) => Math.round((up - low) * Math.cos((38.66 * Math.PI) / 180))));
      expect([...new Set(high)].sort((a, b) => a - b)).toEqual([55, 300]); // the sheathing, and a rafter below it
      const boards = drawn(model).filter((p) => p.mesh.look?.includes(PATTERNS.boards)).flatMap(points);
      expect(Math.min(...boards.map((p) => p[1]))).toBeLessThan(0);
      expect(Math.max(...boards.map((p) => p[2]))).toBeGreaterThan(7000); // up to the ridge
    }
  });
});
