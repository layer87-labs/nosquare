import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { type Geometry, type P3, parseGeometry, type Solid } from '../src/contract.ts';
import { cross, emptyMesh, length, pushPrism, sub, uncoveredSides } from '../src/geometry/mesh.ts';
import { Model } from '../src/model.ts';
import type { Part } from '../src/scene/batch.ts';
import { cutFaces } from '../src/scene/caps.ts';
import { buildParts } from '../src/scene/parts.ts';
import { makeStyler } from '../src/scene/styles.ts';
import { initialState, type ViewState } from '../src/state.ts';

const LOFT = 5450;
const read = (): Geometry => JSON.parse(readFileSync(new URL('../../examples/detached-house/derived/geometry.json', import.meta.url), 'utf8'));
const box = ([x0, y0, z0]: P3, [x1, y1, z1]: P3): Solid => ({
  role: 'body', bottom: [[x0, y0, z0], [x1, y0, z0], [x1, y1, z0], [x0, y1, z0]], top: [[x0, y0, z1], [x1, y0, z1], [x1, y1, z1], [x0, y1, z1]],
});

/** The detached house with a loft above the attic storey: a room, and members that reach both. */
function withLoft(ceiling: number): Model {
  const geo = read();
  const upper = geo.storeys.find((s) => s.id === 's-upper')!;
  geo.storeys.push({ ...upper, id: 's-loft', elevation: { ...upper.elevation, value: LOFT } });
  const room = geo.rooms.find((r) => r.id === 'r-bedroom')!;
  const at = (z: number) => room.polygon.map((p): P3 => [p[0], p[1], z]);
  geo.rooms.push({ ...room, id: 'r-loft', storey: 's-loft', floor: { ...room.floor, facets: [at(LOFT)] }, ceiling: { ...room.ceiling, facets: [at(ceiling)] } });
  for (const e of geo.elements) if (/^e-(rafters|ridge-posts)/.test(e.id)) e.storeys = ['s-upper', 's-loft'];
  const posts = geo.elements.find((e) => e.id === 'e-ridge-posts')!;
  geo.elements.push({ ...posts, id: 'e-column', solids: [box([3000, 3000, 2800], [3140, 3140, 7010])] });
  return new Model(parseGeometry(geo));
}
const plain = new Model(parseGeometry(read()));

function drawn(model: Model, patch: Partial<ViewState>, level: number | null = null, hidden: string[] = []): Part[] {
  const style = makeStyler({ state: { ...initialState(), ...patch }, model, theme: 'light', level, traced: new Set(), hover: null, cutaway: new Set(), hidden: new Set(hidden), lit: new Set(), overrides: new Map() });
  return buildParts(model).map((p) => ({ state: p.entity.status.state, solids: [], ...p }) as unknown as Part).filter((p) => style(p).visible);
}
const ids = (parts: Part[]) => new Set(parts.map((p) => p.entity.id));

describe('a storey alone', () => {
  it('closes a wall that reaches above the next floor', () => {
    const plane = { normal: [0, 0, 1] as P3, d: LOFT + 4 };
    const walls = cutFaces(drawn(withLoft(7190), {}, 1).filter((p) => p.role === 'wall'), plane);
    expect(walls.length).toBeGreaterThan(0);
    // the face lies in the plane and is as large as the wall there is wide
    for (const { part, rings } of walls) {
      for (const ring of rings) {
        for (const p of ring) expect(p[2]).toBeCloseTo(LOFT + 4, 1);
        expect(part.solids.some((s) => Math.max(...s.top.map((p) => p[2])) > LOFT + 4)).toBe(true);
      }
    }
  });
  it('has no faces to close where nothing is cut', () => {
    expect(cutFaces(drawn(plain, {}, 0), { normal: [0, 0, 1], d: 20000 })).toEqual([]);
    expect(cutFaces(drawn(plain, {}, 0), { normal: [0, 0, -1], d: 20000 })).toEqual([]);
  });

  const HUNG = ['g-gutter-south', 'g-gutter-north', 'n-gutter-south-end', 'n-gutter-south-outlet', 'n-gutter-north-end', 'n-gutter-north-outlet'];
  it('shows nothing that hangs on the roof', () => {
    for (const parts of [drawn(plain, {}, 1), drawn(plain, { cover: false })]) for (const id of HUNG) expect(ids(parts)).not.toContain(id);
    const all = ids(drawn(plain, {}));
    for (const id of HUNG) expect(all).toContain(id);
  });
  it('hangs nothing on a roof that is hidden in the layers or on its card', () => {
    const roofs = plain.geo.roofs.map((r) => r.id);
    for (const parts of [drawn(plain, { hide: ['roofs'] }), drawn(plain, {}, null, roofs)]) for (const id of HUNG) expect(ids(parts)).not.toContain(id);
    for (const id of HUNG) expect(ids(drawn(plain, {}, null, roofs.slice(1)))).toContain(id);
  });
  it('keeps the gutter for who asks for the rain water', () => {
    const rain = plain.geo.systems.find((s) => s.segments.some((g) => g.id === 'g-gutter-south'))!.id;
    for (const id of HUNG) expect(ids(drawn(plain, { systems: [rain] }, 1))).toContain(id);
    expect(ids(drawn(plain, { sel: 'n-gutter-south-end' }, 1))).toContain('n-gutter-south-end');
  });
  it('leaves of a downpipe what runs down the wall', () => {
    const pipe = (patch: Partial<ViewState>, level: number | null) => drawn(plain, patch, level).filter((p) => p.entity.id === 'g-downpipe-south');
    const reach = (parts: Part[]) => {
      expect(parts.length).toBe(1);
      const { position } = (parts[0] as unknown as { mesh: { position: number[] } }).mesh;
      return Math.min(...position.filter((_, i) => i % 3 === 1)); // the gutter lies at y = -575, the pipe at the wall at -112
    };
    expect(reach(pipe({}, null))).toBeLessThan(-570);
    expect(reach(pipe({ cover: false }, null))).toBeGreaterThan(-200);
    expect(reach(pipe({}, 1))).toBeGreaterThan(-200);
    expect(reach(pipe({}, 0))).toBeGreaterThan(-200);
  });

  it('leaves out members above its own rooms, however high the storey above is', () => {
    const house = withLoft(7540); // higher than every rafter
    const attic = ids(drawn(house, {}, 1));
    for (const id of ['e-rafters-south', 'e-rafters-north', 'e-ridge-posts']) expect(attic).not.toContain(id);
    const loft = ids(drawn(house, {}, 2));
    for (const id of ['e-rafters-south', 'e-ridge-posts']) expect(loft).toContain(id);
  });
  it('keeps a column that stands in the room and goes on into the next storey', () => {
    expect(ids(drawn(withLoft(7540), {}, 1))).toContain('e-column');
  });
  it('keeps a level beam that hangs below the ceiling and is listed in the storey above too', () => {
    const beam = (z0: number, z1: number) => {
      const geo = read();
      for (const r of geo.rooms) if (r.storey === 's-ground') r.ceiling.facets = r.ceiling.facets.map((f) => f.map((p): P3 => [p[0], p[1], 2500]));
      const posts = geo.elements.find((e) => e.id === 'e-ridge-posts')!;
      geo.elements.push({ ...posts, id: 'e-beam', type: 'core:beam', storeys: ['s-ground', 's-upper'], solids: [box([1000, 2000, z0], [5000, 2140, z1])] });
      return new Model(parseGeometry(geo));
    };
    const low = beam(2300, 2650);
    expect(ids(drawn(low, {}, 0))).toContain('e-beam');
    expect(ids(drawn(beam(2550, 2750), {}, 0))).not.toContain('e-beam'); // lies on the ceiling
  });
});

describe('a section', () => {
  it('shows a beam in front of the slab it lies in', () => {
    const e = [...plain.entities.values()];
    const part = (kind: string, role: string, solid: Solid) => ({ entity: e.find((x) => x.kind === kind), role, solids: [solid], levels: [0] }) as unknown as Part;
    const slab = part('slab', 'slab', box([0, 0, 2500], [5000, 4000, 2800]));
    const beam = part('element', 'element', box([500, 1950, 2500], [4500, 2050, 2700]));
    const chase = part('element', 'void', box([1000, 1900, 2500], [1200, 2100, 2800]));
    const plane = { normal: [0, -1, 0] as P3, d: -2000 };
    for (const order of [[slab, beam, chase], [chase, beam, slab]]) {
      const cuts = cutFaces(order, plane);
      expect(cuts.map((c) => c.part)).toEqual([chase, beam, slab]);
      expect(new Set(cuts.map((c) => c.layer)).size).toBe(3);
    }
  });
});

describe('a leaning wall', () => {
  /** A piece of a wall that leans by 100 mm per metre, from x0 to x1 and z0 to z1. */
  const piece = (x0: number, x1: number, z0: number, z1: number): Solid => {
    const ring = (z: number): P3[] => [[x0, z / 10, z], [x1, z / 10, z], [x1, 200 + z / 10, z], [x0, 200 + z / 10, z]];
    return { role: 'body', bottom: ring(z0), top: ring(z1) };
  };
  it('has no faces inside, also where a neighbour is lower', () => {
    const solids = [piece(0, 1000, 0, 2000), piece(1000, 2000, 0, 800)];
    const side = uncoveredSides(solids);
    const quad = (s: Solid, i: number): [P3, P3, P3, P3] => [s.bottom[i], s.bottom[(i + 1) % 4], s.top[(i + 1) % 4], s.top[i]];
    expect(side(3, quad(solids[1], 3))).toEqual([]);
    const [rest, ...more] = side(1, quad(solids[0], 1));
    expect(more).toEqual([]);
    expect(rest).toEqual([[1000, 80, 800], [1000, 280, 800], [1000, 400, 2000], [1000, 200, 2000]]);
    expect(side(0, quad(solids[0], 0))).toEqual([quad(solids[0], 0)]);
  });
});

describe('a sloping plate', () => {
  const area = (position: number[]) => {
    let sum = 0;
    for (let i = 0; i < position.length; i += 9) {
      const [a, b, c] = [0, 3, 6].map((k) => position.slice(i + k, i + k + 3) as P3);
      sum += length(cross(sub(b, a), sub(c, a))) / 2;
    }
    return sum / 1e6;
  };
  /** 5 m long, 4.6 m deep, 25 mm thick, 600 mm of fall, cut at the heights of its corners as in geometry.json. */
  const bands = (falling: boolean, along: 'x' | 'y'): Solid[] => {
    const [near, far] = falling ? [2675, 2075] : [2075, 2675];
    const depth = (z: number, up: number) => Math.min(4600, Math.max(0, ((z - up - near) / (far - near)) * 4600));
    const zs = [2075, 2100, 2675, 2700];
    return zs.slice(1).map((top, i) => {
      const ring = (z: number): P3[] => {
        const [d0, d1] = [depth(z, 0), depth(z, 25)].sort((a, b) => a - b);
        const flat: P3[] = [[0, d0, z], [5000, d0, z], [5000, d1, z], [0, d1, z]];
        return along === 'x' ? flat : flat.map((p): P3 => [-p[1], p[0], z]);
      };
      return { role: 'body', bottom: ring(zs[i]), top: ring(top) };
    });
  };
  for (const along of ['x', 'y'] as const) {
    for (const falling of [true, false]) {
      it(`is drawn whole, ${falling ? 'falling' : 'rising'}, along ${along}`, () => {
        const solids = bands(falling, along);
        const [whole, seen] = [emptyMesh(), emptyMesh()];
        const side = uncoveredSides(solids);
        for (const s of solids) {
          pushPrism(whole, s);
          pushPrism(seen, s, { side });
        }
        expect(area(seen.position)).toBeCloseTo(area(whole.position), 3);
        expect(area(seen.position)).toBeGreaterThan(2 * 5 * Math.hypot(4.6, 0.6)); // both large faces
      });
    }
  }
  it('leaves out a leaning face that two pieces share', () => {
    const piece = (x: number): Solid => ({ role: 'body', bottom: [[x, 0, 0], [x + 1000, 0, 0], [x + 1000, 500, 0], [x, 500, 0]], top: [[x + 200, 0, 800], [x + 1200, 0, 800], [x + 1200, 500, 800], [x + 200, 500, 800]] });
    const solids = [piece(0), piece(1000)];
    const [whole, seen] = [emptyMesh(), emptyMesh()];
    for (const s of solids) {
      pushPrism(whole, s);
      pushPrism(seen, s, { side: uncoveredSides(solids) });
    }
    expect(area(whole.position) - area(seen.position)).toBeCloseTo(2 * 0.5 * Math.hypot(0.2, 0.8), 6);
  });
});
