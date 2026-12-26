import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { type Geometry, type P3, parseGeometry, type Solid } from '../src/contract.ts';
import { BURIED, facesOf, linesOff, uncovered } from '../src/geometry/flush.ts';
import { emptyMesh, length, pushPrism, ringNormal } from '../src/geometry/mesh.ts';
import { Model } from '../src/model.ts';
import type { Part } from '../src/scene/batch.ts';
import { buildParts } from '../src/scene/parts.ts';
import { makeStyler } from '../src/scene/styles.ts';
import { initialState, type ViewState } from '../src/state.ts';

const box = ([x0, y0, z0]: P3, [x1, y1, z1]: P3): Solid => ({
  role: 'body', bottom: [[x0, y0, z0], [x1, y0, z0], [x1, y1, z0], [x0, y1, z0]], top: [[x0, y0, z1], [x1, y0, z1], [x1, y1, z1], [x0, y1, z1]],
});
const area = (rings: P3[][]) => rings.reduce((n, r) => n + length(ringNormal(r)) / 2, 0);
const example = (change: (geo: Geometry) => void = () => {}) => {
  const geo: Geometry = JSON.parse(readFileSync(new URL('../../examples/detached-house/derived/geometry.json', import.meta.url), 'utf8'));
  change(geo);
  return new Model(parseGeometry(geo));
};
function rafters(model: Model, patch: Partial<ViewState> = {}, hidden: string[] = []): Part[] {
  const style = makeStyler({ state: { ...initialState(), ...patch }, model, theme: 'light', level: null, traced: new Set(), hover: null, cutaway: new Set(), hidden: new Set(hidden), lit: new Set(), overrides: new Map() });
  return buildParts(model).map((p) => ({ state: p.entity.status.state, solids: [], ...p }) as unknown as Part).filter((p) => p.entity.id === 'e-rafters-south' && style(p).visible);
}
const surface = (part: Part) => {
  const { position } = (part as unknown as { mesh: { position: number[] } }).mesh;
  return Array.from({ length: position.length / 9 }, (_, i) => [0, 3, 6].map((k): P3 => [position[i * 9 + k], position[i * 9 + k + 1], position[i * 9 + k + 2]]));
};
const atVerge = (part: Part) => area(surface(part).filter((t) => t.every((p) => Math.abs(p[0] + 300) < 1)));
const whole = (part: Part) => {
  const mesh = emptyMesh();
  for (const s of part.solids) pushPrism(mesh, s);
  return mesh.position.length;
};

describe('faces in one plane', () => {
  const roof = facesOf(box([0, 0, 0], [1000, 1000, 300]));
  const left = (...x: P3[]) => uncovered(x, roof, new Set());

  it('leave only what goes beyond the other one', () => {
    expect(area(left([0, 500, 100], [0, 400, 100], [0, 400, 200], [0, 500, 200])!)).toBe(0);
    expect(area(left([0, 500, -100], [0, 400, -100], [0, 400, 200], [0, 500, 200])!)).toBeCloseTo(100 * 100, 0);
  });

  it('stay when they look the other way, lie elsewhere or only touch', () => {
    expect(left([400, 400, 0], [500, 400, 0], [500, 500, 0], [400, 500, 0])).toBeNull(); // the top of a rafter below the roof
    expect(left([30, 500, 100], [30, 400, 100], [30, 400, 200], [30, 500, 200])).toBeNull();
    expect(left([0, 500, -100], [0, 400, -100], [0, 400, 0], [0, 500, 0])).toBeNull();
  });

  it('stay where the roof has a hole', () => {
    const at = (z: number): P3[] => [[200, 200, z], [800, 200, z], [800, 800, z], [200, 800, z]];
    const holed = facesOf(box([0, 0, 0], [1000, 1000, 300]), [{ top: at(300), bottom: at(0) }]);
    expect(area(uncovered([[0, 400, 300], [1000, 400, 300], [1000, 500, 300], [0, 500, 300]], holed, new Set())!)).toBeCloseTo(600 * 100, 0);
  });

  it('take the lines on them along', () => {
    const lines = linesOff([[0, 500, -100], [0, 500, 200]], roof);
    expect(lines).toHaveLength(1);
    expect(lines[0][1][2]).toBeCloseTo(-2, 0);
    expect(linesOff([[20, 500, 100], [20, 500, 200]], roof, BURIED)).toEqual([]); // from far away it would show through
    expect(linesOff([[100, 500, 100], [100, 500, 200]], roof, BURIED)).toHaveLength(1);
    expect(linesOff([[400, 400, 0], [500, 400, 0]], roof, BURIED)).toHaveLength(1); // of a rafter under the roof
    expect(linesOff([[-500, 500, 100], [500, 500, 100]], roof)).toEqual([[[-500, 500, 100], [500, 500, 100]]]); // through the surface
  });
});

describe('a rafter at the verge', () => {
  it('is left to the roof as long as that is solid', () => {
    const drawn = rafters(example());
    expect(drawn.length).toBeGreaterThan(0);
    for (const p of drawn) {
      expect(atVerge(p)).toBe(0);
      for (const x of surface(p).flat()) expect(x[0]).toBeGreaterThan(-295); // the sides that end there would show as a line
    }
    for (const [a, b] of drawn.flatMap((p) => (p as unknown as { edges: [P3, P3][] }).edges)) expect(Math.abs(a[0] + 300) + Math.abs(b[0] + 300)).toBeGreaterThan(2);
  });

  it('is whole when the roof is away, hidden or see-through', () => {
    for (const drawn of [rafters(example(), { cover: false }), rafters(example(), {}, ['e-roof']), rafters(example(), { mode: 'xray' }), rafters(example(), { structure: 'only' })]) {
      expect(drawn.length).toBeGreaterThan(0);
      for (const p of drawn) expect((p as unknown as { mesh: { position: number[] } }).mesh.position).toHaveLength(whole(p));
      expect(drawn.reduce((n, p) => n + atVerge(p), 0)).toBeGreaterThan(1e6);
    }
  });

  it('is drawn as usual when it lies further in', () => {
    const model = example((geo) => {
      for (const e of geo.elements) if (e.id === 'e-rafters-south') e.solids = [box([3000, 2000, 5000], [3080, 2500, 5100])]; // in the middle of the slope, deep below it
    });
    for (const p of rafters(model)) expect(p.flush).toBeUndefined();
  });
});
