import type { Layer, P2, Provenance, Quantity, SolarField, Solid } from './contract.ts';
import type { Model } from './model.ts';
import { bounds, raftersUnder, slope, weakest, type Rafter } from './rafters.ts';

/** One batten where it lies below panels: where it begins and ends, and its middle at both ends, mm on the side of the roof. */
export interface Strip { at: [number, number]; from: number; to: number }
export interface Batten {
  layer: Layer;
  /** null: nobody has entered it. */
  thickness: Quantity | null;
  width: Quantity | null;
  spacing: Quantity | null;
  /** Counter battens lie on the recorded rafters, battens are counted from the lower edge. null: nobody knows the places. */
  placed: 'rafters' | 'lower_edge' | null;
  basis: Provenance;
  strips: Strip[];
  /** Without a recorded width a line in the middle. */
  solids: Solid[];
}
export interface Battens {
  /** Somebody has entered the layers of this side of the roof. */
  layers: boolean;
  counter: Batten | null;
  battens: Batten | null;
}

/** mm: how wide a batten of unknown width is drawn, as a line. */
const LINE = 8;
const LEAST = 50;

/** The recorded battens below a field of solar panels. The same rules as BattensUnder in geometry/battens.go, which feeds the drawing. */
export function battensUnder(model: Model, field: SolarField): Battens | null {
  const rafters = raftersUnder(model, field);
  const plane = model.geo.roofs.find((r) => r.id === field.roof)?.planes.find((x) => x.id === field.plane);
  const grid = plane && slope(plane.ring);
  if (!rafters || !grid) return null;
  const layers = plane.layers ?? [];
  const low = bounds(plane.ring.map(grid.of))[0];
  const panels = field.panels.map((p) => bounds(p.solid.bottom.map(grid.of)).map((q): P2 => [q[0] - low[0], q[1] - low[1]]));
  const gap = field.gap / 2 + 1;
  const below = (axis: 0 | 1, at: number): P2[] => {
    const parts = panels.filter(([a, b]) => a[axis] - gap <= at && at <= b[axis] + gap).map(([a, b]): P2 => [a[1 - axis], b[1 - axis]]).sort((a, b) => a[0] - b[0]);
    const joined: P2[] = [];
    for (const p of parts) {
      const last = joined.at(-1);
      if (last && p[0] <= last[1] + 2 * gap) last[1] = Math.max(last[1], p[1]);
      else joined.push(p);
    }
    return joined;
  };
  const make = (layer: Layer): Batten => {
    const thickness = layer.remainder ? null : entered(layer.thickness);
    return { layer, thickness, width: entered(layer.width), spacing: entered(layer.spacing), placed: null, basis: 'assumed', strips: [], solids: [] };
  };
  const solids = (b: Batten, across: boolean): Solid[] => {
    // the layers outside of it, as far as anybody knows how thick they are
    const deep = layers.slice(layers.indexOf(b.layer) + 1).reduce((sum, l) => sum + (l.thickness.value ?? 0), 0);
    const half = (b.width?.value ?? LINE) / 2;
    return b.strips.map((s) => {
      const corners: P2[] = [[s.at[0] - half, s.from], [s.at[0] + half, s.from], [s.at[1] + half, s.to], [s.at[1] - half, s.to]];
      const ring = corners.map((p): P2 => (across ? [p[1] + low[0], p[0] + low[1]] : [p[0] + low[0], p[1] + low[1]]));
      return { role: 'body', top: ring.map((p) => grid.at(p, deep)), bottom: ring.map((p) => grid.at(p, deep + (b.thickness?.value ?? 1))) };
    });
  };

  const outside = outsideRafters(layers);
  const counter = outside.findLast((l) => l.function === 'counter_battens');
  const battens = outside.findLast((l) => l.function === 'battens');
  const result: Battens = { layers: layers.length > 0, counter: counter ? make(counter) : null, battens: battens ? make(battens) : null };
  if (result.counter && !rafters.upwards && rafters.under.length) {
    const b = result.counter;
    const roof = model.geo.roofs.find((r) => r.id === field.roof)!;
    b.placed = 'rafters';
    b.basis = weakest(roof.determined ? roof.provenance : 'assumed', ...rafters.under.map((x) => x.provenance));
    b.strips = rafters.under.flatMap((x) => below(0, x.at).map((p): P2 => [Math.max(p[0], x.from), Math.min(p[1], x.to)]).filter(([a, b]) => a < b).map(([from, to]) => ({ at: [placeOf(x, from), placeOf(x, to)], from, to })));
    b.solids = solids(b, false);
  }
  const step = result.battens?.spacing?.value ?? 0;
  if (result.battens && step >= Math.max(LEAST, result.battens.width?.value ?? 0)) {
    const b = result.battens;
    b.placed = 'lower_edge';
    const high = Math.max(...panels.map((p) => p[1][1]));
    for (let at = (b.width?.value ?? 0) / 2; at < high; at += step) b.strips.push(...below(1, at).map((p): Strip => ({ at: [at, at], from: p[0], to: p[1] })));
    b.solids = solids(b, true);
  }
  return result;
}

/** Where the middle of a rafter lies at a point of its length. */
const placeOf = (r: Rafter, at: number) => (r.ends && r.to > r.from ? r.ends[0] + ((r.ends[1] - r.ends[0]) * (at - r.from)) / (r.to - r.from) : r.at);
const entered = (q: Quantity | undefined): Quantity | null => (q && q.value !== null ? q : null);

/** Those outside the rafters: boards in a room can hang on battens too. Without rafters among the layers only what lies right below the covering is sure. */
function outsideRafters(layers: Layer[]): Layer[] {
  let start = layers.findLastIndex((l) => l.function === 'rafters') + 1;
  if (!start) {
    if (layers.at(-1)?.function !== 'covering') return [];
    start = layers.length - 1;
    while (start > 0 && ['battens', 'counter_battens', 'air'].includes(layers[start - 1].function)) start--;
  }
  return layers.slice(start).filter((l) => l.function === 'battens' || l.function === 'counter_battens');
}
