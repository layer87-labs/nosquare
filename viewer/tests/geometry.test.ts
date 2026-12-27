import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { type P3, parseGeometry, type Solid } from '../src/contract.ts';
import { featureEdges, objectEdges } from '../src/geometry/edges.ts';
import { emptyMesh, meshVolume, piecesOf, pushPrism, clampSolid, shaft, solidVolume, uncoveredSides } from '../src/geometry/mesh.ts';
import { openingParts } from '../src/geometry/opening.ts';
import { mergedOutline, sliceSolid } from '../src/geometry/slice.ts';
import { inRing, Model } from '../src/model.ts';
import { Covered } from '../src/scene/covered.ts';
import { buildParts, wallBases } from '../src/scene/parts.ts';
import { cleanPolyline, pushTube } from '../src/geometry/tube.ts';

const load = (name: string) =>
  parseGeometry(JSON.parse(readFileSync(new URL(`../../examples/${name}/derived/geometry.json`, import.meta.url), 'utf8')));
const house = load('detached-house');
const box = (x0: number, y0: number, z0: number, x1: number, y1: number, z1: number): Solid => ({
  role: 'body',
  bottom: [[x0, y0, z0], [x1, y0, z0], [x1, y1, z0], [x0, y1, z0]],
  top: [[x0, y0, z1], [x1, y0, z1], [x1, y1, z1], [x0, y1, z1]],
});
/** A wall 3000 long, 200 thick, 2500 high with a window 1000 × 1200, sill 900. */
const wall = [
  box(0, 0, 0, 1000, 200, 2500),
  box(1000, 0, 0, 2000, 200, 900),
  box(1000, 0, 2100, 2000, 200, 2500),
  box(2000, 0, 0, 3000, 200, 2500),
];

describe('walls', () => {
  it('has the volume of the wall minus the opening', () => {
    expect(wall.reduce((v, s) => v + solidVolume(s), 0)).toBeCloseTo(3000 * 200 * 2500 - 1000 * 200 * 1200, 0);
  });

  it('wall living/kitchen of the example: 3.795 × 0.205 × 2.8 m minus the passage 1.76 × 2.135 m', () => {
    const w = house.walls.find((x) => x.id === 'w-living-kitchen')!;
    const volume = (solids: Solid[]) => solids.reduce((v, s) => v + solidVolume(s), 0) / 1e9;
    const m3 = volume(w.solids.filter((s) => s.top[0][2] > 0));
    expect(m3).toBeCloseTo(3.795 * 0.205 * 2.8 - 1.76 * 0.205 * 2.135, 4);
    expect(m3).toBeCloseTo(1.408, 3);
    // beside the passage it goes down through 200 mm of floor to the raw slab
    expect(volume(w.solids.filter((s) => s.top[0][2] <= 0))).toBeCloseTo((3.795 - 1.76) * 0.205 * 0.2, 4);
  });

  it('drops only the faces where two pieces of a wall touch', () => {
    const mesh = emptyMesh();
    const side = uncoveredSides(wall);
    for (const s of wall) pushPrism(mesh, s, { side });
    let area = 0;
    for (let i = 0; i < mesh.position.length; i += 9) {
      const [ax, ay, az, bx, by, bz, cx, cy, cz] = mesh.position.slice(i, i + 9);
      area += Math.hypot((by - ay) * (cz - az) - (bz - az) * (cy - ay), (bz - az) * (cx - ax) - (bx - ax) * (cz - az), (bx - ax) * (cy - ay) - (by - ay) * (cx - ax)) / 2;
    }
    // Two faces with the hole, top, bottom, two ends, four reveals.
    expect(area).toBeCloseTo(2 * (3000 * 2500 - 1000 * 1200) + 2 * 3000 * 200 + 2 * 200 * 2500 + 200 * (2 * 1000 + 2 * 1200), 0);
    // Still a closed body, so the enclosed volume is unchanged.
    expect(meshVolume(mesh)).toBeCloseTo(1_260_000_000, 0);
  });

  it('draws the outline and the opening, no seams between the pieces', () => {
    const edges = objectEdges(wall);
    const total = edges.reduce((l, [a, b]) => l + Math.hypot(b[0] - a[0], b[1] - a[1], b[2] - a[2]), 0);
    // 12 edges of the box, 12 of the hole.
    expect(total).toBeCloseTo(4 * (3000 + 200 + 2500) + 4 * (1000 + 200 + 1200), 0);
  });

  it('shows the joint between two storeys only as such', () => {
    const edges = featureEdges([
      { owner: 1, group: 0, solid: box(0, 0, 0, 1000, 200, 2500) },
      { owner: 2, group: 1, solid: box(0, 0, 2500, 1000, 200, 5000) },
    ]);
    const total = (list: [P3, P3][]) => list.reduce((l, [a, b]) => l + Math.hypot(b[0] - a[0], b[1] - a[1], b[2] - a[2]), 0);
    expect(total(edges.get(1)!.plain)).toBeCloseTo(2 * 1200 + 4 * 2500, 0);
    expect(total(edges.get(1)!.joint)).toBeCloseTo(2 * 1200, 0);
  });

  it('cuts a chimney at the floors', () => {
    expect(solidVolume(clampSolid(box(0, 0, 0, 400, 400, 9000), 2700, 5300)!)).toBeCloseTo(400 * 400 * 2600, 0);
    expect(clampSolid(box(0, 0, 0, 400, 400, 2000), 2700, 5300)).toBeNull();
  });

  it('follows a skewed end and a sloped top', () => {
    const s: Solid = {
      role: 'body',
      bottom: [[0, 0, 0], [2000, 0, 0], [2200, 300, 0], [0, 300, 0]],
      top: [[0, 0, 1000], [2000, 0, 1000], [2200, 300, 1600], [0, 300, 1600]],
    };
    // Integral of (1000 + 2y)·(2000 + 2y/3) over y from 0 to 300.
    expect(solidVolume(s) / 1e6).toBeCloseTo(822, 3);
  });
});

describe('pipes', () => {
  it('starts and ends exactly at the ports and keeps its width in a bend', () => {
    const line: P3[] = [[0, 0, 0], [1000, 0, 0], [1000, 500, 0]];
    const mesh = emptyMesh();
    pushTube(mesh, line, [20], 4);
    const xs = mesh.position.filter((_, i) => i % 3 === 0);
    const ys = mesh.position.filter((_, i) => i % 3 === 1);
    const half = 20 / 2 / Math.SQRT2;
    expect(Math.min(...xs)).toBeCloseTo(0, 5);
    expect(Math.max(...ys)).toBeCloseTo(500, 5);
    expect(Math.max(...xs)).toBeCloseTo(1000 + half, 5);
    expect(Math.min(...ys)).toBeCloseTo(-half, 5);
    // Square section 200 mm², centre line 1500 mm.
    expect(meshVolume(mesh)).toBeCloseTo(200 * 1500, 0);
  });

  it('every segment of the example ends at its ports', () => {
    const ports = new Map<string, P3>(house.systems.flatMap((s) => s.nodes.flatMap((n) => n.ports.map((p): [string, P3] => [`${n.id}/${p.id}`, p.position]))));
    for (const g of house.systems.flatMap((s) => s.segments)) {
      const line = cleanPolyline(g.polyline);
      expect(line[0], g.id).toEqual(ports.get(g.from));
      expect(line.at(-1), g.id).toEqual(ports.get(g.to));
    }
    const cooker = house.systems.flatMap((s) => s.segments).find((g) => g.id === 'g-circuit-cooker-1')!;
    expect(cooker.polyline[0]).toEqual([6965, 6060, 1400]);
    expect(cooker.polyline.at(-1)).toEqual([10360, 1460, 400]);
  });
});

describe('section', () => {
  it('cuts a sloped prism into the expected quadrilateral', () => {
    const s = box(0, 0, 0, 1000, 200, 1000);
    s.top = [[0, 0, 1000], [1000, 0, 2000], [1000, 200, 2000], [0, 200, 1000]];
    const rings = sliceSolid(s, { normal: [0, 0, 1], d: 1500 });
    expect(rings).toHaveLength(1);
    const xs = rings[0].map((p) => p[0]);
    expect(Math.min(...xs)).toBeCloseTo(500, 0);
    expect(Math.max(...xs)).toBeCloseTo(1000, 0);
  });

  it('misses a solid that lies on one side', () => {
    expect(sliceSolid(box(0, 0, 0, 1, 1, 1), { normal: [0, 0, 1], d: 5 })).toEqual([]);
  });

  it('leaves no gap in a roof that is cut beside its window', () => {
    // The window goes through at a right angle to the slope, so its lower ring lies further down it than the upper one.
    const ring: P3[] = [[-300, -500, 3700], [11000, -500, 3700], [11000, 4360, 7588], [-300, 4360, 7588]];
    const hole: P3[] = [[5900, 725, 4680], [6560, 725, 4680], [6560, 1650, 5420], [5900, 1650, 5420]];
    const slope = (7588 - 3700) / 4860;
    const depth = 384;
    const roof = { role: 'body', top: ring, bottom: ring.map(([x, y, z]): P3 => [x, y, z - depth]) };
    const pieces = piecesOf(roof, [shaft(ring, hole, 300)]);
    for (const x of [1000, 4000, 7000, 8500, 9650]) {
      const cuts = pieces.flatMap((s) => sliceSolid(s, { normal: [1, 0, 0], d: x }));
      for (let y = -480; y < 4350; y += 25)
        for (const part of [0.1, 0.5, 0.9]) {
          const z = 3700 + (y + 500) * slope - depth * part;
          expect(cuts.filter((cut) => inRing(cut.map(([, b, c]): P3 => [b, c, 0]), y, z)), `x ${x}, y ${y}, z ${z}`).toHaveLength(1);
        }
    }
  });
});

describe('openings', () => {
  const living = house.openings.find((o) => o.id === 'op-living-south')!;
  it('window parts stay within the hole', () => {
    const parts = openingParts(living);
    const all = [...parts.frame, ...parts.glass].flatMap((s) => [...s.bottom, ...s.top]);
    expect(Math.min(...all.map((p) => p[0]))).toBeCloseTo(4705, 3);
    expect(Math.max(...all.map((p) => p[0]))).toBeCloseTo(6215, 3);
    expect(Math.min(...all.map((p) => p[2]))).toBeCloseTo(0, 3);
    expect(Math.max(...all.map((p) => p[2]))).toBeCloseTo(2260, 3);
    for (const s of [...parts.frame, ...parts.glass]) expect(solidVolume(s)).toBeGreaterThan(0);
  });

  it('an open door leaf keeps its size and leaves the wall on the swing side', () => {
    const door = house.openings.find((o) => o.type === 'core:door' && o.hinge !== null && o.swing !== null)!;
    const { leafOpen, leafClosed } = openingParts(door);
    expect(solidVolume(leafOpen[0])).toBeCloseTo(solidVolume(leafClosed[0]), 0);
    const face = door.swing === 0 ? door.quad_inside : door.quad_outside;
    const other = door.swing === 0 ? door.quad_outside : door.quad_inside;
    const out = [face[0][0] - other[0][0], face[0][1] - other[0][1]];
    const len = Math.hypot(out[0], out[1]);
    const reach = Math.max(...leafOpen[0].bottom.map((p) => ((p[0] - face[0][0]) * out[0] + (p[1] - face[0][1]) * out[1]) / len));
    expect(reach).toBeGreaterThan(500);
  });
});

describe('a roof terrace over walls', () => {
  // The terrace covers x 0..6000, y 0..5000 of the ground floor, whose walls end in the plane of its floor.
  const z = house.storeys[1].elevation.value!;
  const deck: P3[] = [[0, 0, z], [6000, 0, z], [6000, 5000, z], [0, 5000, z]];
  const room = structuredClone(house.rooms.find((r) => r.storey === 's-upper')!);
  room.floor.facets = [deck];
  const covered = new Covered({ ...house, rooms: [room] });
  it('hides the edges of wall tops below it and leaves the rest in sight', () => {
    const { open, under } = covered.split('s-ground', [[[1000, 1000, z], [9000, 1000, z]], [[1000, 1000, 0], [9000, 1000, 0]]]);
    expect(under).toEqual([[[1000, 1000, z], [6000, 1000, z]]]);
    expect(open).toEqual([[[6000, 1000, z], [9000, 1000, z]], [[1000, 1000, 0], [9000, 1000, 0]]]);
  });
  it('does not hide the edges of its own storey', () => {
    expect(covered.split('s-upper', [[[1000, 1000, z], [2000, 1000, z]]]).under).toEqual([]);
  });
  it('knows which side of its slab lies in the face of an outer wall', () => {
    expect(covered.onWall('s-upper', [500, 0, z], [5500, 0, z], z)).toBe(true);
    expect(covered.onWall('s-upper', [500, -300, z], [5500, -300, z], z)).toBe(false);
  });
  it('draws no wall top in the plane of a floor above', () => {
    const model = new Model(house);
    const tops = buildParts(model).filter((p) => p.role === 'wall' && p.levels[0] === 0 && !p.when);
    const inPlane = tops.filter((p) => p.mesh.position.some((v, i) => i % 9 === 2 && Math.abs(v - z) < 1 && p.mesh.normal[i] > 0.9));
    expect(tops.length).toBeGreaterThan(10);
    expect(inPlane.map((p) => p.entity.id)).toEqual([]);
  });
});

describe('floors under walls', () => {
  /** A file of version 1.0, where slabs end at the walls. */
  const older = {
    ...house,
    slabs: house.slabs.map((s) => ({ ...s, solids: s.solids.filter((x) => x.role !== 'under_wall') })),
    walls: house.walls.map((w) => {
      const floor = house.storeys.find((s) => s.id === w.storey)!.elevation.value!;
      return { ...w, solids: w.solids.filter((x) => x.top.some((p) => p[2] > floor)) };
    }),
  };
  it('takes them from the file when it has them', () => {
    expect(wallBases(new Model(house))).toEqual([]);
    const below = buildParts(new Model(house)).filter((p) => p.role === 'slab' && p.solids?.every((s) => s.role === 'under_wall'));
    expect(new Set(below.map((p) => `${p.levels} ${p.when}`))).toEqual(new Set(['0 undefined', '1 cut']));
  });
  it('closes the gap in the ground slab below an inner wall, under the door as well', () => {
    const base = wallBases(new Model(older)).find((b) => b.wall === 'w-living-kitchen')!;
    // Wall 3.795 × 0.205 m, slab 0.25 m with 0.2 m of floor on it.
    expect(base.solids.reduce((v, s) => v + solidVolume(s), 0) / 1e9).toBeCloseTo(3.795 * 0.205 * 0.45, 5);
  });
  it('leaves out upper walls that stand on a wall, fills below those that do not', () => {
    const upper = wallBases(new Model(older)).filter((b) => b.storey === 's-upper').map((b) => b.wall);
    expect(upper).toContain('w-bedroom-child-1');
    expect(upper).not.toContain('w-bedroom-out-1');
  });
  it('draws touching and overlapping cut faces as one shape', () => {
    const plane = { normal: [0, -1, 0] as P3, d: -100 };
    const rings = [box(0, 0, -250, 1000, 200, 0), box(1000, 0, -250, 1200, 200, 0), box(1000, 0, -10, 1200, 200, 2500)].flatMap((s) => sliceSolid(s, plane));
    expect(rings).toHaveLength(3);
    const length = mergedOutline(rings, plane.normal).reduce((l, [a, b]) => l + Math.hypot(b[0] - a[0], b[1] - a[1], b[2] - a[2]), 0);
    // An L: 1200 wide and 2750 high.
    expect(length).toBeCloseTo(2 * (1200 + 2750), 0);
  });
  it('gives a ceiling void a part of its own kind', () => {
    const solid = box(400, 400, 2400, 3000, 3000, 2500);
    const extra = { ...structuredClone(load('terraced-house').elements[0]), id: 'e-void', type: 'core:ceiling_void', storey: 's-ground', storeys: ['s-ground'], room: null, solids: [solid] };
    const model = new Model({ ...house, elements: [...house.elements, extra] });
    expect(buildParts(model).filter((p) => p.entity.id === 'e-void').map((p) => [p.role, p.color])).toEqual([['void', 'void']]);
    expect(model.entities.get('e-void')!.rooms).toEqual(['r-living']);
  });
});

describe('roof windows', () => {
  const parts = buildParts(new Model(house));
  it('are holes in the roof, closed all round', () => {
    const plane = house.roofs[0].planes.find((p) => p.id === 'south')!;
    expect(plane.holes).toHaveLength(1);
    const mesh = emptyMesh(); // without the tiles and boards that lie on the body
    for (const p of parts.filter((x) => x.entity.kind === 'roof' && x.look !== 'on')) for (const k of ['position', 'normal', 'shade'] as const) mesh[k].push(...p.mesh[k]);
    const whole = house.roofs[0].planes.reduce((n, p) => n + solidVolume({ role: 'body', bottom: p.underside, top: p.ring }), 0);
    // 0.66 × 1.18 m twice and 0.55 × 0.78 m, all 0.30 m deep
    expect((whole - meshVolume(mesh)) / 1e9).toBeCloseTo((2 * 0.66 * 1.18 + 0.55 * 0.78) * 0.3, 2);
  });
  it('are holes in the ceiling of the room as well', () => {
    const area = (id: string) => {
      const { position: p } = parts.find((x) => x.entity.id === id && x.role === 'ceiling')!.mesh;
      let sum = 0;
      for (let i = 0; i < p.length; i += 9) sum += Math.abs((p[i + 3] - p[i]) * (p[i + 7] - p[i + 1]) - (p[i + 6] - p[i]) * (p[i + 4] - p[i + 1])) / 2e6;
      return sum;
    };
    // the window has its size along the slope, which is 1.2806 times as long as its plan
    expect(area('r-bedroom')).toBeCloseTo(4.9 * 3.795, 1);
    expect(area('r-child-1')).toBeCloseTo(4.955 * 3.795 - (0.66 * 1.18) / 1.280625, 1);
  });
  it('leave when the roof does, and so do the panels', () => {
    const panels = parts.filter((x) => x.entity.id === 'e-solar-1' && !x.cross && !x.below && x.color !== 'solar_frame');
    expect(panels).toHaveLength(25); // one by one: those in the shade look different
    expect(new Set(panels.map((x) => [x.role, x.color, x.entity.status.state].join()))).toEqual(new Set(['element,solar,planned']));
    const frame = parts.filter((x) => x.entity.id === 'e-solar-1' && x.color === 'solar_frame');
    expect(frame.map((x) => [x.role, x.entity.status.state].join())).toEqual(['element,planned']); // the same kind, so it goes with them
  });
});
