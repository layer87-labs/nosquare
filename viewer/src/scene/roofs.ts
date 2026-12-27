import type { P3, Roof, Solid } from '../contract.ts';
import { objectEdges } from '../geometry/edges.ts';
import { add, cross, dot, emptyMesh, lerp, type Mesh, piecesOf, pushPrism, pushRing, pushShaft, pushTriangle, ringNormal, scale, shaft, type Shaft, sub, triangulate, uncoveredSides, unit } from '../geometry/mesh.ts';
import { type Cover, coverOf, part as partFacets, partLine } from '../geometry/cover.ts';
import { type Entity, inRing, type Model } from '../model.ts';
import { coveringColor, coveringOf, type EdgeLook, edgeLook, FLAT, flat, isRafter, type Pattern, patternOf, rafterDepth, type RoofPlane } from '../rooflook.ts';
import type { Plane } from '../geometry/slice.ts';
import type { PartInput } from './batch.ts';

/**
 * Roofs as they look: a pattern on the covering, boards or sheets in front and below, and real shapes only along the edges.
 * What nobody has entered is drawn as is usual; it is a picture and measures nothing.
 */

/** Numbers of the patterns in the shader, see engine.ts. */
export const PATTERNS: Record<Pattern | 'boards', number> = { plain: 0, tiles: 1, slate: 2, seam: 3, sheet: 4, gravel: 5, green: 6, boards: 7 };

const TILE = { wide: 300, high: 340 }; // mm, as in the shader
const SEAM = 500;
const RAFTERS = { wide: 80, apart: 750, sheathing: 55 };
const BOARD = 20; // mm, below the rafters
const INSIDE = 60; // mm, above the underside
const OUT = 30; // mm beyond an edge, where its neighbour is looked for
const JOINS = 45; // mm of height between two sides that go on in each other
const STEP = 250; // mm between two places of an edge that are looked at
const REACHES = 50; // mm below the roof, where a wall still counts as one that carries it
const LIFT = 4; // mm, clear of the surface below

type V2 = [number, number];
/** A piece of an edge, as shares of it, and what is beyond it. */
interface Run { from: number; to: number; at: 'free' | 'against' | 'joint' | 'lies'; by?: Side }

/** One side of a roof with its own directions: along the eaves, up the slope and out of it. */
interface Side {
  roof: Roof;
  plane: RoofPlane;
  key: string;
  top: P3[];
  origin: P3;
  u: P3;
  v: P3;
  n: P3;
  width: number;
  box: [number, number, number, number];
  thick: number;
}

const height = (s: Side, x: number, y: number) => s.origin[2] - ((x - s.origin[0]) * s.n[0] + (y - s.origin[1]) * s.n[1]) / s.n[2];
const boxOf = (ring: P3[]): Side['box'] => [Math.min(...ring.map((p) => p[0])), Math.min(...ring.map((p) => p[1])), Math.max(...ring.map((p) => p[0])), Math.max(...ring.map((p) => p[1]))];
const within = ([a, b, c, d]: Side['box'], x: number, y: number, by = 0) => x >= a - by && y >= b - by && x <= c + by && y <= d + by;

function sideOf(roof: Roof, plane: RoofPlane): Side | null {
  const top = plane.ring;
  let n = unit(ringNormal(top));
  if (n[2] < 0) n = scale(n, -1);
  if (n[2] < 0.05) return null;
  const slope = Math.hypot(n[0], n[1]);
  const u: P3 = slope < 0.01 ? longest(top) : [-n[1] / slope, n[0] / slope, 0];
  const v = cross(n, u);
  const start = top.reduce((a, b) => (dot(sub(b, a), v) < 0 ? b : a));
  const along = top.map((p) => dot(sub(p, start), u));
  const origin = add(start, scale(u, Math.min(...along)));
  return { roof, plane, key: `${roof.id}/${plane.id}`, top, origin, u, v, n, width: Math.max(...along) - Math.min(...along), box: boxOf(top), thick: plane.thickness.value ?? 0 };
}

function longest(ring: P3[]): P3 {
  const sides = ring.map((p, i) => sub(ring[(i + 1) % ring.length], p));
  const s = sides.reduce((a, b) => (Math.hypot(b[0], b[1]) > Math.hypot(a[0], a[1]) ? b : a));
  return unit([s[0], s[1], 0]);
}

/** Level and at right angles to an edge of a side, towards the side. */
function inward(s: Side, k: number): P3 {
  const [a, b] = [s.top[k], s.top[(k + 1) % s.top.length]];
  const turn = (ringNormal(s.top)[2] < 0 ? -1 : 1) / (Math.hypot(b[0] - a[0], b[1] - a[1]) || 1);
  return [-turn * (b[1] - a[1]), turn * (b[0] - a[0]), 0];
}

/** Places on the top of a wall, a little inside of it. */
function placesOn(top: P3[]): P3[] {
  const middle = scale(top.reduce((a, p) => add(a, p), [0, 0, 0] as P3), 1 / top.length);
  return top.flatMap((p, i) => [p, lerp(p, top[(i + 1) % top.length], 0.5)]).map((p) => lerp(p, middle, 0.05));
}

/** What the edges of the roofs meet, and which part of a roof lies over the house. */
export class Eaves {
  private readonly sides: Side[];
  private readonly walls: { state: string; storey: string; places: P3[]; ring: P3[]; box: Side['box']; low: number; high: number }[];
  private readonly covers: { ring: P3[]; low: number; high: number; walls: Eaves['walls']; cover: Cover }[];

  constructor(model: Model) {
    const { geo } = model;
    this.sides = geo.roofs.flatMap((r) => r.planes.map((p) => sideOf(r, p))).filter((s) => s !== null);
    this.walls = geo.walls.flatMap((w) => w.solids.map((s) => ({ state: w.state, storey: w.storey, places: placesOn(s.top), ring: s.bottom, box: boxOf(s.bottom), low: Math.min(...s.bottom.map((p) => p[2])), high: Math.max(...s.top.map((p) => p[2])) })));
    this.covers = geo.storeys.flatMap((s, i) => {
      const low = s.elevation.value;
      const walls = this.walls.filter((w) => w.storey === s.id);
      return [s.outline, ...(s.outline_parts ?? [])].filter((r) => !!r && r.length > 2).map((r) => ({
        ring: r!.map((p): P3 => [p[0], p[1], 0]), low: low ?? Infinity, high: geo.storeys[i + 1]?.elevation.value ?? Infinity, walls, cover: coverOf([r!.map((p): P3 => [p[0], p[1], 0])]),
      }));
    });
  }

  side(roof: Roof, plane: RoofPlane) {
    return this.sides.find((s) => s.roof === roof && s.plane === plane) ?? null;
  }

  /**
   * What of a side lies over the house: beyond it one sees its underside from outside. The outline of a storey counts when
   * the side lies in that storey, or when walls of the storey reach up to it, as those of a wing whose roof begins above the
   * next floor. Without any wall there is no house, only a roof on posts. Null when walls stand below and nobody knows the outline.
   */
  house(s: Side): Cover[] | null {
    const zs = s.plane.underside.map((p) => p[2]);
    const [low, high] = [Math.min(...zs), Math.max(...zs)];
    const there = this.walls.filter((w) => !this.absent(w.state, s.roof));
    const reaches = (w: Eaves['walls'][number]) => w.places.some(([x, y, z]) => within(s.box, x, y) && inRing(s.top, x, y) && w.low < height(s, x, y) && z > height(s, x, y) - s.thick / s.n[2] - REACHES);
    const covers = this.covers.filter((c) => {
      const on = there.filter((w) => w.low < high && w.places.some((p) => inRing(c.ring, p[0], p[1])));
      return on.length > 0 && ((c.low <= high && c.high > low) || on.some((w) => c.walls.includes(w) && reaches(w)));
    }).map((c) => c.cover);
    return covers.length || !there.some(reaches) ? covers : null;
  }

  private absent(state: string, roof: Roof) {
    return (state === 'removed' && roof.state !== 'removed') || (state === 'planned' && roof.state !== 'planned');
  }

  private look(s: Side, p: P3, out: V2): Pick<Run, 'at' | 'by'> {
    const [x, y] = [p[0] + out[0] * OUT, p[1] + out[1] * OUT];
    const [top, under] = [height(s, x, y), height(s, x, y) - s.thick / s.n[2]];
    for (const o of this.sides) {
      if (o === s || !within(o.box, x, y) || (o.roof !== s.roof && this.absent(o.roof.state, s.roof)) || !inRing(o.top, x, y)) continue;
      const z = height(o, x, y);
      const near = OUT * (Math.hypot(o.n[0], o.n[1]) / o.n[2]) + JOINS;
      if (Math.abs(z - p[2]) <= near) return { at: inRing(o.top, p[0] - out[0] * OUT, p[1] - out[1] * OUT) ? 'lies' : 'joint', by: o };
      if (z > under && z - o.thick / o.n[2] < top) return { at: 'against', by: o };
    }
    for (const w of this.walls) {
      if (within(w.box, x, y) && !this.absent(w.state, s.roof) && w.high > under + 20 && w.low < top - 20 && inRing(w.ring, x, y)) return { at: 'against' };
    }
    return { at: 'free' };
  }

  /** What lies beyond an edge, piece by piece. */
  runs(s: Side, k: number): Run[] {
    const [a, b] = [s.top[k], s.top[(k + 1) % s.top.length]];
    const long = Math.hypot(b[0] - a[0], b[1] - a[1]);
    if (long < 5) return [];
    const [x, y] = inward(s, k);
    const out: V2 = [-x, -y];
    const at = (t: number) => this.look(s, lerp(a, b, t), out);
    const same = (p: Pick<Run, 'at' | 'by'>, q: Pick<Run, 'at' | 'by'>) => p.at === q.at && p.by === q.by;
    const n = Math.min(80, Math.max(3, Math.ceil(long / STEP)));
    const runs: Run[] = [];
    for (let i = 0; i < n; i++) {
      const t = (i + 0.5) / n;
      const found = at(t);
      const last = runs.at(-1);
      if (last && same(last, found)) continue;
      let from = 0;
      if (last) {
        let [low, high] = [t - 1 / n, t];
        for (let j = 0; j < 8; j++) {
          const middle = (low + high) / 2;
          if (same(at(middle), last)) low = middle;
          else high = middle;
        }
        from = last.to = high;
      }
      runs.push({ ...found, from, to: 1 });
    }
    return runs.filter((r) => (r.to - r.from) * long > 5);
  }
}

/** A mesh whose faces know where they lie on their side of the roof. */
class Skin {
  readonly mesh: Mesh = emptyMesh();
  constructor(private readonly at?: (p: P3) => V2, private readonly kind = 0) {}
  private done(from: number) {
    if (!this.at || !this.kind) return;
    const p = this.mesh.position;
    const look = (this.mesh.look ??= []);
    while (look.length < from) look.push(0);
    for (let i = from; i < p.length; i += 3) look.push(...this.at([p[i], p[i + 1], p[i + 2]]), this.kind);
  }
  ring(ring: P3[], flip = false, shade = 1, holes: P3[][] = []) {
    const from = this.mesh.position.length;
    pushRing(this.mesh, ring, shade, flip, holes);
    this.done(from);
  }
  quad(a: P3, b: P3, c: P3, d: P3, shade = 1) {
    const from = this.mesh.position.length;
    pushTriangle(this.mesh, a, b, c, shade);
    pushTriangle(this.mesh, a, c, d, shade);
    this.done(from);
  }
}

export interface RoofInput {
  model: Model;
  eaves: Eaves;
  roof: Roof;
  entity: Entity;
  levels: number[];
  dashed: boolean;
  /** Whether planned rafters are there. */
  plan: boolean;
}

interface Dressed {
  side: Side;
  solid: Solid & { shafts?: Shaft[] };
  color: string;
  pattern: Pattern;
  runs: Run[][];
  looks: EdgeLook[];
  open: boolean;
  /** What lies over the house; null when nobody knows. */
  house: Cover[] | null;
  /** How far the rafters reach under the covering, square to it. */
  deep: number;
  /** Where the trim ends below, when that is less than the roof is thick: what lines it inside does not go on outside. */
  thin: number | null;
}

/** The parts of a roof that is not of glass. `below` is what is left of its underside where the rafters can be seen, by colour. */
export function roofParts({ model, eaves, roof, entity, levels, dashed, plan }: RoofInput): { parts: PartInput[]; below: Map<string, P3[][]> } {
  const parts: PartInput[] = [];
  const base = { entity, role: 'roof' as const, levels };
  const push = (color: string, mesh: Mesh, extra: Partial<PartInput> = {}) => {
    if (mesh.position.length || extra.edges?.length || extra.solids?.length) parts.push({ ...base, color, mesh, edges: [], dashed: false, ...extra });
  };
  const flush: PartInput[] = [];
  const sides: Dressed[] = [];
  const seen = new Map<string, P3[][]>();
  for (const p of roof.planes.filter((p) => p.ring.length === p.underside.length)) {
    const side = eaves.side(roof, p);
    const shafts = p.holes?.map((h) => shaft(p.ring, h, p.thickness.value ?? 0));
    const solid = { role: 'body', bottom: p.underside, top: p.ring, ...(shafts?.length ? { shafts } : {}) } as Dressed['solid'];
    const color = coveringColor(model, roof, p);
    if (!side) {
      const mesh = emptyMesh();
      pushPrism(mesh, solid);
      flush.push({ ...base, color, mesh, edges: objectEdges([solid]), dashed, solids: [solid] });
      continue;
    }
    const looks = p.ring.map((_, k) => edgeLook(roof, p, k));
    const runs = p.ring.map((_, k) => eaves.runs(side, k));
    const house = eaves.house(side);
    const open = !!house && side.thick > RAFTERS.sheathing + 40 && looks.some((l, k) => l.below === 'open' && runs[k].some((r) => r.at === 'free'));
    const deep = Math.min(side.thick, rafterDepth(model, roof, p, plan) ?? side.thick);
    const lined = !!house && side.thick - deep > 2 * BOARD && !flat(roof) && !p.trims?.some((t) => t.box); // a box ends at the roof as it is
    sides.push({ side, solid, color, pattern: patternOf(model, coveringOf(p), p.pitch_deg), runs, looks, open, house, deep, thin: open ? RAFTERS.sheathing : lined ? deep + BOARD : null });
  }

  for (const color of new Set(sides.map((s) => s.color))) {
    const mine = sides.filter((s) => s.color === color);
    body(mine, color);
  }
  for (const s of sides) edgeRows(s);
  return { parts: [...parts, ...flush], below: seen };

  /** Covering, front and underside of all sides of one colour: without joints where they meet. */
  function body(mine: Dressed[], color: string) {
    const solids = mine.map((s) => s.solid);
    const uncovered = solids.length > 1 ? uncoveredSides(solids) : undefined;
    const lines = (some: Dressed[]) => [...objectEdges(some.map((s) => s.solid)), ...some.flatMap((s) => (s.solid.shafts ?? []).flatMap((x) => x.top.map((p, i): [P3, P3] => [p, x.top[(i + 1) % x.top.length]])))];
    const bodies = (some: Dressed[], convex = false) => some.flatMap(({ solid }) => (solid.shafts || convex ? piecesOf(solid, solid.shafts ?? []) : [solid]));
    const cut = bodies(mine);
    const top = emptyMesh();
    for (const s of mine) {
      const { side } = s;
      const stretch = s.pattern === 'seam' ? (Math.max(1, Math.round(side.width / SEAM)) * SEAM) / side.width : 1; // whole sheets
      const skin = new Skin((p) => [dot(sub(p, side.origin), side.u) * stretch, dot(sub(p, side.origin), side.v)], PATTERNS[s.pattern]);
      skin.ring(s.solid.top, false, 1, s.solid.shafts?.map((x) => x.top));
      join(top, skin.mesh);
    }
    const thinner = mine.filter((s) => s.thin !== null);
    const otherLines = thinner.length > 0 || mine.some((s) => s.side.plane.trims?.some((t) => t.box));
    push(color, top, { edges: otherLines ? [] : lines(mine), solids: otherLines ? [] : cut, dashed });
    if (otherLines) { // the trim ends at the boards on the rafters or below them, or a box hides where the roof ends
      push(color, emptyMesh(), { edges: lines(mine), solids: cut, dashed, look: 'off' });
      const thin = (s: Dressed): Dressed => ({ ...s, solid: { ...s.solid, bottom: underside(s) } });
      push(color, emptyMesh(), { edges: beside(lines(mine.map(thin)), mine), solids: bodies(mine.filter((s) => s.thin === null)), dashed, look: 'on' });
      for (const s of thinner) push(color, emptyMesh(), { solids: bodies([s], true), front: { above: planeBelow(s), house: s.house! }, dashed, look: 'on' });
    }

    const fronts = new Map<string, Mesh>();
    const front = (token: string) => fronts.get(token) ?? fronts.set(token, emptyMesh()).get(token)!;
    const full = new Map<string, Mesh>(); // of open eaves, for the views that show the body alone
    for (const s of mine) {
      const { bottom, top } = s.solid;
      const ends = underside(s);
      bottom.forEach((a, k) => {
        const j = (k + 1) % bottom.length;
        const quad: [P3, P3, P3, P3] = [a, bottom[j], top[j], top[k]];
        const piece = (mesh: Mesh, from: number, to: number, thin = false) => {
          const [r, t] = [lerp(quad[3], quad[2], to), lerp(quad[3], quad[2], from)];
          const [p, q] = thin ? [lerp(ends[k], ends[j], from), lerp(ends[k], ends[j], to)] : [lerp(quad[0], quad[1], from), lerp(quad[0], quad[1], to)];
          pushTriangle(mesh, p, q, r);
          pushTriangle(mesh, p, r, t);
        };
        const free = s.runs[k].filter((r) => r.at === 'free');
        if (!free.length) {
          for (const [p, q, r, t] of uncovered ? uncovered(k, quad) : [quad]) {
            pushTriangle(front(color), p, q, r);
            pushTriangle(front(color), p, r, t);
          }
          return;
        }
        for (const r of s.runs[k]) {
          const token = r.at === 'free' || (r.at === 'against' && r.by) ? s.looks[k].frontColor : color; // a roof may hide only the lower part
          if (r.at === 'joint' && r.by!.roof === roof && r.by!.plane !== s.side.plane && mine.some((m) => m.side === r.by)) continue; // inside of the body
          if (s.thin === null) piece(front(token), r.from, r.to);
          else {
            // where the trim ends over the house there is nothing in front of the wall to look at, and the front goes on down to it
            const [p, q] = [r.from, r.to].map((t) => add(lerp(ends[k], ends[j], t), scale(inward(s.side, k), 2)));
            const over = partLine([p, q], s.house ?? []);
            const share = (x: P3) => r.from + ((r.to - r.from) * Math.hypot(x[0] - p[0], x[1] - p[1])) / (Math.hypot(q[0] - p[0], q[1] - p[1]) || 1);
            for (const [a, b] of over.free) piece(front(token), share(a), share(b), true);
            for (const { line: [a, b] } of over.under) piece(front(token), share(a), share(b));
            piece(full.get(color) ?? full.set(color, emptyMesh()).get(color)!, r.from, r.to);
          }
        }
      });
    }
    for (const [token, mesh] of fronts) push(token, mesh, { bare: color });
    for (const [token, mesh] of full) push(token, mesh, { look: 'off' });

    const inside = emptyMesh(); // plaster seen from below
    const outside = new Map<string, Mesh>();
    const whole = emptyMesh();
    const shadow = emptyMesh();
    for (const s of mine) {
      const shafts = s.solid.shafts ?? [];
      for (const x of shafts) pushShaft(inside, x);
      const from = [...s.solid.bottom, ...shafts.flatMap((x) => x.bottom)];
      const facets = triangulate(s.solid.bottom, shafts.map((x) => x.bottom)).map((t) => t.map((i) => from[i]));
      const house = s.house ?? [];
      const plain = !s.house || (flat(roof) && !roof.trim && !s.side.plane.trims);
      const { free, under } = plain ? { free: [], under: facets.map((ring) => ({ ring })) } : partFacets(facets, house);
      for (const x of under) pushRing(inside, x.ring, 1, true);
      if (s.open) seen.set(color, [...(seen.get(color) ?? []), ...under.map((x) => x.ring)]);
      if (!free.length) continue;
      const look = below(s);
      const skin = new Skin(onSide(s.side), look.material === 'plaster' ? 0 : PATTERNS.boards);
      let visible = free;
      if (s.thin !== null) {
        for (const ring of free) pushRing(whole, ring, 1, true);
        visible = partFacets(trimmed(s), house).free;
      }
      for (const ring of visible) skin.ring(ring, true, s.open ? 0.92 : 1);
      // Nobody sees this one, inside of the roof. The shadow of the underside alone would begin a little below it on the wall.
      if (!s.open && s.side.thick > 2 * INSIDE) for (const ring of visible) pushRing(shadow, ring.map((p): P3 => [p[0], p[1], p[2] + INSIDE / s.side.n[2]]), 1, true);
      join(outside.get(look.belowColor) ?? outside.set(look.belowColor, emptyMesh()).get(look.belowColor)!, skin.mesh);
      if (s.open) rafters(s, house, look.belowColor);
      if (s.thin !== null) wallBelow(s, house);
    }
    push('ceiling', inside);
    push('ceiling', whole, { look: 'off' });
    push('ceiling', shadow, { look: 'on' });
    for (const [token, mesh] of outside) push(token, mesh, { bare: 'ceiling', ...(thinner.length ? { look: 'on' as const } : {}) });
  }

  /** The underside is one surface: it looks like that of its longest free edge at the eaves, else of any. */
  function below(s: Dressed): EdgeLook {
    const long = (k: number) => Math.hypot(...sub(s.side.top[(k + 1) % s.side.top.length], s.side.top[k])) * s.runs[k].reduce((n, r) => n + (r.at === 'free' ? r.to - r.from : 0), 0);
    const kinds = s.looks.map((look, k) => ({ look, weight: long(k) * (kindOf(s.side, k) === 'eaves' ? 10 : 1) }));
    return kinds.reduce((a, b) => (b.weight > a.weight ? b : a)).look;
  }

  /** Rafters where they can be seen in front of the walls. */
  function rafters(s: Dressed, house: Cover[], color: string) {
    const { side } = s;
    const known = model.geo.elements.some((x) => isRafter(x, roof, plan) && x.solids.some((r) => r.top.some((p) => within(side.box, p[0], p[1]) && inRing(side.top, p[0], p[1]) && Math.abs(height(side, p[0], p[1]) - p[2]) < side.thick * 2)));
    const low = Math.max(0, ...s.solid.bottom.map((p, k) => (kindOf(side, k) === 'eaves' ? dot(sub(p, side.origin), side.v) : 0)));
    const at = (u: number, v: number, n: number) => add(add(add(side.origin, scale(side.u, u)), scale(side.v, v)), scale(side.n, n));
    const solids: Solid[] = [];
    const count = Math.max(1, Math.round((side.width - RAFTERS.wide - 20) / RAFTERS.apart));
    for (let i = 0; i <= count && !known; i++) {
      const u = 10 + RAFTERS.wide / 2 + ((side.width - RAFTERS.wide - 20) * i) / count;
      for (const [from, to] of spans(side, u, RAFTERS.wide / 2)) {
        const line: [P3, P3] = [at(u, from, 0), at(u, to, 0)];
        const flatLine = line.map((p): P3 => [p[0], p[1], 0]) as [P3, P3];
        const long = Math.hypot(...sub(flatLine[1], flatLine[0])) || 1;
        for (const [a, b] of house.length ? partLine(flatLine, house).free : [flatLine]) {
          const v = (p: P3) => from + ((to - from) * Math.hypot(...sub(p, flatLine[0]))) / long;
          const [v0, v1] = [v(a), v(b)];
          if (v1 - v0 < 60) continue;
          const start = v0 < 1 ? low : v0;
          const end = v1 < to - 1 ? v1 + 60 : v1; // into the wall
          const [h, w] = [-s.deep, RAFTERS.wide / 2];
          solids.push({ role: 'body', bottom: [at(u - w, start, h), at(u + w, start, h), at(u + w, end, h), at(u - w, end, h)], top: [at(u - w, v0 + 5, -RAFTERS.sheathing), at(u + w, v0 + 5, -RAFTERS.sheathing), at(u + w, end, -RAFTERS.sheathing), at(u - w, end, -RAFTERS.sheathing)] });
        }
      }
    }
    const mesh = emptyMesh();
    for (const x of solids) pushPrism(mesh, x, { noTop: true });
    push(color, mesh, { edges: objectEdges(solids), solids, look: 'on' });
  }

  /** The wall ends below the roof with all its layers, so it goes on up to the trim. */
  function wallBelow(s: Dressed, house: Cover[]) {
    const { side } = s;
    const own = coverOf([underside(s).map((p): P3 => [p[0], p[1], 0])]); // beyond it the front goes down to the wall
    const wall = emptyMesh();
    for (const c of house) {
      for (const rim of c.rim) {
        for (const { line: [a, b] } of partLine(rim, [own]).under) {
          const z = (p: P3, up: number): P3 => [p[0], p[1], height(side, p[0], p[1]) - (side.thick - up) / side.n[2]];
          const up = side.thick - s.thin!;
          pushTriangle(wall, z(a, 0), z(b, 0), z(b, up));
          pushTriangle(wall, z(a, 0), z(b, up), z(a, up));
        }
      }
    }
    push('facade', wall, { look: 'on' });
  }

  /** Real shapes along the edges: a row of tiles, ridge tiles, sheets in the valleys, and a box below. */
  function edgeRows(s: Dressed) {
    const rows = emptyMesh();
    const { side } = s;
    const n = side.top.length;
    const tiled = s.pattern === 'tiles';
    const metal = emptyMesh();
    for (let k = 0; k < n; k++) {
      const [a, b] = [side.top[k], side.top[(k + 1) % n]];
      const kind = kindOf(side, k);
      for (const r of s.runs[k]) {
        const [p, q] = [lerp(a, b, r.from), lerp(a, b, r.to)];
        if (r.at === 'free' && kind === 'eaves' && tiled) eavesRow(rows, side, p, q);
        else if (r.at === 'free' && kind !== 'eaves' && (tiled || s.pattern === 'slate' || s.pattern === 'seam')) vergeRow(rows, side, p, q, tiled && kind === 'verge');
        else if ((r.at === 'joint' || r.at === 'lies') && side.plane.pitch_deg >= FLAT) {
          const o = r.by!;
          const [mine, theirs] = [away(side, p, q, -1), r.at === 'lies' ? away(o, p, q, 1, mineOut(side, p, q)) : away(o, p, q, 1, mineOut(side, p, q))];
          const bend = dot(theirs, side.n);
          if (bend < -0.08 && r.at === 'joint' && (o.roof !== roof || side.key < o.key)) ridge(rows, p, q, [mine, side.n], [theirs, o.n], tiled);
          else if (bend > 0.08 && (r.at === 'lies' || o.roof !== roof || side.key < o.key)) valley(metal, p, q, [mine, side.n], [theirs, o.n]);
        }
      }
      const t = side.plane.trims?.find((t) => t.side === k);
      if (t?.box) {
        const { box } = t;
        const along = unit(sub(b, a));
        const deep = cross([0, 0, 1], along);
        const skin = new Skin((p) => [dot(sub(p, a), along), dot(sub(p, a), deep)], s.looks[k].material === 'plaster' ? 0 : PATTERNS.boards);
        skin.ring(box.bottom, true);
        const sidesOf = emptyMesh();
        pushPrism(sidesOf, box, { noTop: true, noBottom: true });
        push(s.looks[k].belowColor, skin.mesh, { look: 'on' });
        push(s.looks[k].frontColor, sidesOf, { edges: objectEdges([box]), look: 'on' });
      }
    }
    if (s.pattern === 'seam') seams(rows, side);
    push(s.color, rows, { look: 'on' });
    push('metal', metal, { look: 'on' });
  }
}

/** Where the trim ends below, corner by corner: on the way from the covering to the underside, so it is cut like the eaves. */
const underside = (s: Dressed): P3[] => s.solid.top.map((p, i) => (s.thin === null ? s.solid.bottom[i] : lerp(p, s.solid.bottom[i], s.thin / s.side.thick)));

/** The lower side of the trim with the holes of its windows, in triangles. */
function trimmed(s: Dressed): P3[][] {
  const ends = underside(s);
  const holes = (s.solid.shafts ?? []).map((x) => x.top.map((p, i) => lerp(p, x.bottom[i], s.thin! / s.side.thick)));
  const all = [...ends, ...holes.flat()];
  return triangulate(ends, holes).map((t) => t.map((i) => all[i]));
}

/** The plane in which the trim ends below; above it lies the covering. */
function planeBelow(s: Dressed): Plane {
  const n = scale(s.side.n, -1);
  return { normal: n, d: dot(n, s.side.origin) + s.thin! };
}

const onSide = (s: Side) => (p: P3): V2 => [dot(sub(p, s.origin), s.u), dot(sub(p, s.origin), s.v)];

function join(to: Mesh, from: Mesh) {
  const at = to.position.length;
  for (let i = 0; i < from.position.length; i++) {
    to.position.push(from.position[i]);
    to.normal.push(from.normal[i]);
  }
  for (const x of from.shade) to.shade.push(x);
  if (!from.look) return;
  const look = (to.look ??= []);
  while (look.length < at) look.push(0);
  for (const x of from.look) look.push(x);
}

/** Lines of a roof without what its boxes hide: where the underside ends at the eaves, and the lower edge of a verge beside a box. */
function beside(lines: [P3, P3][], sides: Dressed[]): [P3, P3][] {
  const same = (p: P3, q: P3) => Math.hypot(...sub(p, q)) < 2;
  for (const { side, solid } of sides) {
    for (const { side: k, box } of side.plane.trims ?? []) {
      if (!box) continue;
      const [corners, tops] = [k, (k + 1) % solid.top.length].reduce<[P3[], P3[]]>(([c, t], i) => [[...c, solid.bottom[i]], [...t, solid.top[i]]], [[], []]);
      const hidden = (p: P3) => corners.some((c) => same(p, c));
      lines = lines.flatMap(([a, b]): [P3, P3][] => {
        if (!hidden(a) && !hidden(b)) return [[a, b]];
        const [low, high] = hidden(a) ? [a, b] : [b, a];
        if (hidden(high) || tops.some((t) => same(high, t))) return [];
        const way = unit(sub(high, low));
        const back = Math.max(0, ...box.top.map((p) => ({ far: dot(sub(p, low), way), p })).filter(({ far, p }) => Math.hypot(...sub(p, add(low, scale(way, far)))) < 5).map((x) => x.far));
        return [[add(low, scale(way, back)), high]];
      });
    }
  }
  return lines;
}

/** Straight out of a side over one of its edges, in its plane. */
function mineOut(s: Side, p: P3, q: P3): P3 {
  const out = unit(cross(sub(q, p), s.n));
  return ringNormal(s.top)[2] < 0 ? scale(out, -1) : out;
}

/** The way along a side at right angles to an edge: into it, or beyond it when it belongs to a neighbour. */
function away(s: Side, p: P3, q: P3, sign: 1 | -1, out?: P3): P3 {
  if (sign < 0) return scale(mineOut(s, p, q), -1);
  const d = unit(cross(sub(q, p), s.n));
  return dot([d[0], d[1], 0], [out![0], out![1], 0]) < 0 ? scale(d, -1) : d;
}

export function kindOf(s: Side, k: number): 'eaves' | 'verge' | 'upper' {
  const up = dot(mineOut(s, s.top[k], s.top[(k + 1) % s.top.length]), s.v);
  return up < -0.7 ? 'eaves' : up > 0.7 ? 'upper' : 'verge';
}

/** Where a line up the slope lies on a side, and clear of its windows: from and to in mm. */
function spans(s: Side, u: number, half: number): V2[] {
  const at = onSide(s);
  const crossings = (ring: P3[], u: number) => {
    const hits: number[] = [];
    ring.map(at).forEach((a, i, all) => {
      const b = all[(i + 1) % all.length];
      if (a[0] <= u !== b[0] <= u) hits.push(a[1] + ((b[1] - a[1]) * (u - a[0])) / (b[0] - a[0]));
    });
    return hits.sort((a, b) => a - b);
  };
  const pairs = (h: number[]) => h.flatMap((x, i): V2[] => (i % 2 || i + 1 >= h.length ? [] : [[x, h[i + 1]]]));
  const [left, right] = [pairs(crossings(s.top, u - half)), pairs(crossings(s.top, u + half))];
  let found = left.flatMap(([a, b]) => right.map(([c, d]): V2 => [Math.max(a, c), Math.min(b, d)])).filter(([a, b]) => b > a);
  for (const hole of s.plane.holes ?? []) {
    const us = hole.map((p) => at(p)[0]);
    if (u + half < Math.min(...us) || u - half > Math.max(...us)) continue;
    const vs = hole.map((p) => at(p)[1]);
    const [low, high] = [Math.min(...vs), Math.max(...vs)];
    found = found.flatMap(([a, b]): V2[] => [[a, Math.min(b, low)], [Math.max(a, high), b]]).filter(([a, b]) => b > a);
  }
  return found;
}

/** The lowest course of tiles, with its wave. The covering still ends where it was measured. */
function eavesRow(to: Mesh, s: Side, p: P3, q: P3) {
  const skin = new Skin(onSide(s), PATTERNS.tiles);
  const at = onSide(s);
  let [a, b] = [at(p), at(q)];
  if (b[0] < a[0]) [a, b] = [b, a];
  const point = (u: number, up: number, n: number) => {
    const v = a[1] + ((b[1] - a[1]) * (u - a[0])) / (b[0] - a[0]);
    return add(add(add(s.origin, scale(s.u, u)), scale(s.v, v + up)), scale(s.n, n));
  };
  const SEGMENTS = 6;
  const wave = (u: number) => 11 + 9 * Math.sin((u / TILE.wide) * 2 * Math.PI);
  const step = TILE.wide / SEGMENTS;
  const front = emptyMesh();
  for (let u = a[0]; u < b[0] - 1; ) {
    const next = Math.min(b[0], (Math.floor(u / step + 1e-6) + 1) * step);
    const [l, r] = [wave(u), wave(next)];
    const back = Math.min(TILE.high, 330);
    skin.quad(point(u, 0, l + LIFT), point(next, 0, r + LIFT), point(next, back, LIFT), point(u, back, LIFT));
    pushTriangle(front, point(u, -6, l - 20), point(next, -6, r - 20), point(next, 0, r + LIFT), 0.8);
    pushTriangle(front, point(u, -6, l - 20), point(next, 0, r + LIFT), point(u, 0, l + LIFT), 0.8);
    // from below, or the sky would show between the tile and the board
    pushTriangle(front, point(u, 0, l - 22), point(next, 0, r - 22), point(next, -6, r - 20), 0.7);
    pushTriangle(front, point(u, 0, l - 22), point(next, -6, r - 20), point(u, -6, l - 20), 0.7);
    u = next;
  }
  join(to, skin.mesh);
  join(to, front);
}

/** Tiles or a sheet that fold over the side of the covering. */
function vergeRow(mesh: Mesh, s: Side, p: P3, q: P3, stepped: boolean) {
  const at = onSide(s);
  const [lower, upper] = at(p)[1] <= at(q)[1] ? [p, q] : [q, p];
  const long = Math.hypot(...sub(upper, lower));
  const out = mineOut(s, p, q);
  const turn = dot(cross(sub(upper, lower), s.n), out) > 0; // up the slope, with the outside at the right
  const course = stepped ? TILE.high / Math.max(0.3, Math.abs(dot(unit(sub(upper, lower)), s.v))) : long;
  const first = stepped ? (Math.ceil((at(lower)[1] + 1) / TILE.high) * TILE.high - at(lower)[1]) / Math.max(0.3, Math.abs(dot(unit(sub(upper, lower)), s.v))) : long;
  const drop = Math.min(70, s.thick * 0.6 || 40);
  const quad = (a: P3, b: P3, c: P3, d: P3, shade: number) => {
    if (!turn) [b, d] = [d, b];
    pushTriangle(mesh, a, b, c, shade);
    pushTriangle(mesh, a, c, d, shade);
  };
  for (let from = 0, to = Math.min(first, long); from < long - 1; from = to, to = Math.min(long, to + course)) {
    const [a, b] = [lerp(lower, upper, from / long), lerp(lower, upper, to / long)];
    const [high, low] = stepped ? [26, 12] : [8, 8];
    const x = (e: P3, side: number, n: number) => add(add(e, scale(out, side)), scale(s.n, n));
    quad(x(a, 9, -drop), x(b, 9, -drop), x(b, 9, low), x(a, 9, high), 0.9);
    quad(x(a, 9, high), x(b, 9, low), x(b, -120, low), x(a, -120, high), 1);
    quad(x(b, -120, 0), x(a, -120, 0), x(a, -120, high), x(b, -120, low), 0.8);
    if (stepped || from === 0) quad(x(a, 9, -drop), x(a, 9, high), x(a, 0, high), x(a, 0, -drop), 0.8);
    if (stepped || from === 0) quad(x(a, 9, 0), x(a, 9, high), x(a, -120, high), x(a, -120, 0), 0.8);
  }
}

type Slope = [away: P3, up: P3];

/** Tiles over a ridge or a hip, or one sheet; their feet lie on both sides. */
function ridge(mesh: Mesh, p: P3, q: P3, one: Slope, other: Slope, stepped: boolean) {
  const long = Math.hypot(...sub(q, p));
  if (long < 50) return;
  const up = unit(add(one[1], other[1]));
  const profile = (at: P3, size: number): P3[] => {
    const on = ([d, n]: Slope, away: number, lift: number) => add(add(at, scale(d, away)), scale(n, lift));
    if (!stepped) return [on(one, 120, 2), on(one, 118, 12), add(at, scale(up, 14)), on(other, 118, 12), on(other, 120, 2)];
    return [on(one, 120 * size, 2), on(one, 104 * size, 34 * size), on(one, 52 * size, 60 * size), add(at, scale(up, 74 * size)), on(other, 52 * size, 60 * size), on(other, 104 * size, 34 * size), on(other, 120 * size, 2)];
  };
  const [low, high] = p[2] <= q[2] ? [p, q] : [q, p];
  const count = stepped ? Math.max(1, Math.round(long / 333)) : 1;
  const flip = dot(cross(sub(high, low), one[0]), up) > 0;
  const triangle = (a: P3, b: P3, c: P3, shade: number) => (flip ? pushTriangle(mesh, a, c, b, shade) : pushTriangle(mesh, a, b, c, shade));
  for (let i = 0; i < count; i++) {
    const [a, b] = [profile(lerp(low, high, i / count), 1), profile(lerp(low, high, (i + 1) / count), stepped ? 0.86 : 1)];
    for (let k = 0; k + 1 < a.length; k++) {
      triangle(a[k], a[k + 1], b[k + 1], 1);
      triangle(a[k], b[k + 1], b[k], 1);
    }
    for (let k = 1; k + 1 < a.length; k++) {
      triangle(a[0], a[k + 1], a[k], 0.8);
      if (i === count - 1) triangle(b[0], b[k], b[k + 1], 0.8);
    }
  }
}

/** A sheet in a valley, on both sides of it. It ends level, along the eaves and the ridge. */
function valley(mesh: Mesh, p: P3, q: P3, one: Slope, other: Slope) {
  const wide = 70;
  const long = Math.hypot(...sub(q, p));
  if (long < 50) return;
  const along = scale(sub(q, p), 1 / long);
  for (const [d, n] of [one, other]) {
    const back = Math.abs(along[2]) > 0.1 ? Math.max(-long, Math.min(long, (-d[2] * wide) / along[2])) : 0;
    const x = (at: P3, away: number, by: number) => add(add(add(at, scale(d, away)), scale(along, by)), scale(n, LIFT + 2));
    const ring = [x(p, 0, 0), x(q, 0, 0), x(q, wide, back), x(p, wide, back)];
    pushRing(mesh, ring, 1, dot(ringNormal(ring), n) < 0);
  }
}

/** Standing seams, which one sees from close by. */
function seams(mesh: Mesh, s: Side) {
  const count = Math.max(1, Math.round(s.width / SEAM));
  if (count > 400) return;
  const at = (u: number, v: number, n: number) => add(add(add(s.origin, scale(s.u, u)), scale(s.v, v)), scale(s.n, n));
  for (let i = 1; i < count; i++) {
    const u = (s.width * i) / count;
    for (const [a, b] of spans(s, u, 4)) {
      if (b - a < 20) continue;
      const quad = (w: P3, x: P3, y: P3, z: P3, shade: number) => {
        pushTriangle(mesh, w, x, y, shade);
        pushTriangle(mesh, w, y, z, shade);
      };
      quad(at(u - 4, a, 25), at(u + 4, a, 25), at(u + 4, b, 25), at(u - 4, b, 25), 1.06);
      quad(at(u - 4, b, 0), at(u - 4, a, 0), at(u - 4, a, 25), at(u - 4, b, 25), 0.85);
      quad(at(u + 4, a, 0), at(u + 4, b, 0), at(u + 4, b, 25), at(u + 4, a, 25), 0.85);
      quad(at(u - 4, a, 0), at(u + 4, a, 0), at(u + 4, a, 25), at(u - 4, a, 25), 0.8);
    }
  }
}
