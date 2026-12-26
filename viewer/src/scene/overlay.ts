import { foundShape, labelled } from './found.ts';
import { BufferGeometry, Float32BufferAttribute, Group, LineBasicMaterial, LineDashedMaterial, LineSegments, QuadraticBezierCurve3, Vector3 } from 'three';
import { drawnHeight, type OverRoof } from './parts.ts';
import type { P2, P3, Room } from '../contract.ts';
import { AROUND, terrainAt } from '../ground.ts';
import type { Lang } from '../i18n.ts';
import { dict } from '../i18n.ts';
import { degrees, roomTemperature } from '../live.ts';
import { inRing, Model } from '../model.ts';
import type { Format } from '../units.ts';
import type { Engine } from './engine.ts';
import { accent } from './styles.ts';

interface Label {
  /** Places in order of preference; the first free one is taken. */
  at: (() => Vector3)[];
  el: HTMLElement;
  kind: 'room' | 'dim' | 'measure' | 'storey' | 'grid' | 'place';
  priority: number;
  width: number;
  height: number;
}

/** Everything drawn on top of the building: room names, dimension lines, measurements, control relations. */
export class Overlay {
  readonly group = new Group();
  readonly root = document.createElement('div');
  readonly measurements: [Vector3, Vector3][] = [];
  /** Ends of measurements that lie on a solar panel: how high it stands is only drawn. */
  readonly onPanel = new WeakMap<Vector3, OverRoof>();
  pending: Vector3 | null = null;
  cursor: Vector3 | null = null;
  /** Place in the garden that was asked about, mm. */
  spot: P3 | null = null;
  /** Place that a page asks about, with the radius around it, mm. */
  asking: { at: P2; radius: number } | null = null;
  private labels: Label[] = [];

  constructor(private readonly engine: Engine) {
    this.root.className = 'overlay';
    this.root.setAttribute('aria-hidden', 'true');
    this.group.renderOrder = 10;
  }

  /** Rebuilds labels and lines from the state. Cheap: a few dozen objects. */
  update(format: Format, lang: Lang) {
    const { engine } = this;
    const { state, model } = engine;
    this.clear();
    const t = dict[lang];
    const left = new Set(model.leftOut);

    if (state.labels && state.view !== 'walk' && !state.room && state.scope !== 'plot') {
      const alone = engine.level !== null;
      if (alone || state.view === 'top' || state.mode !== 'solid' || state.explode) {
        for (const r of model.geo.rooms) {
          const level = model.order.get(r.storey) ?? 0;
          if (alone ? level !== engine.level : (state.view === 'top' && level !== model.storeyIds.length - 1) || left.has(r.storey)) continue;
          if (!alone && !state.explode && state.view !== 'top') continue;
          const c = centroid(r.polygon);
          // Seen at an angle the floor hides behind walls: put the name at ceiling height then.
          const z = (model.storey(r.storey)?.elevation.value ?? 0) + (state.view === 'top' ? 0 : r.clear_height.max);
          const area = r.area.value ? format.quantity({ ...r.area, value: state.raw && r.raw ? r.raw.area : r.area.value, sigma: null }, 'area') : '';
          const warm = roomTemperature(model, engine.live, r.id);
          this.label('room', [c[0], c[1], z], level, model.name(r, lang), [area, warm ? degrees(warm, lang) : ''].filter(Boolean).join(' · '), r.area.value ?? 0);
        }
      }
      if (state.explode && !alone) {
        for (const s of model.geo.storeys) {
          if (left.has(s.id)) continue;
          const p = (s.outline ?? []).reduce((a, b) => (b[0] + b[1] < a[0] + a[1] ? b : a), s.outline?.[0] ?? [0, 0]);
          this.label('storey', [p[0] - 600, p[1] - 600, s.elevation.value ?? 0], model.order.get(s.id) ?? 0, model.name(s, lang), '', 1e6);
        }
      }
    }

    if (state.labels && state.view !== 'walk') {
      const looking = { mode: state.mode, alone: engine.level !== null, cut: state.cutZ !== null || state.cutV !== null, room: state.room, sel: state.sel };
      for (const f of (model.geo.found ?? []).filter((f) => labelled(f, looking))) {
        for (const tip of foundShape(f).open) {
          const [first, last] = [f.points[0], f.points.at(-1)!];
          const end = Math.hypot(first.p[0] - tip[0], first.p[1] - tip[1]) < Math.hypot(last.p[0] - tip[0], last.p[1] - tip[1]) ? first : last;
          const level = model.floating(end.storey) ?? model.levelAt(tip[2]);
          if (engine.level === null ? left.has(end.storey ?? '') : level !== engine.level) continue;
          this.label('dim', [tip[0], tip[1], tip[2] + 120], level, `${f.number} · ${t.goesOn}`, '', 2e5);
        }
      }
    }

    const room = state.room ? model.entities.get(state.room) : undefined;
    if (state.dims && room?.kind === 'room' && state.view !== 'walk') this.dimensions(room.data, format, state.raw);
    if (state.controls) this.relations(state.sel);
    if (state.view === 'top' && !state.room) this.grid();

    if (this.asking && engine.level === null) {
      const { at, radius } = this.asking;
      const p: P3 = [...at, (model.geo.site ? terrainAt(model.geo.site, at) : null) ?? 0];
      if (radius) this.circle(p, radius);
      this.label('place', p, 0, '', '', 1e9);
    }
    if (this.spot && engine.level === null) this.asked(this.spot);
    for (const [a, b] of this.measurements) this.measured(a, b, format, t);
    if (this.pending && this.cursor) this.measured(this.pending, this.cursor, format, t);
    else if (this.pending ?? this.cursor) this.cross((this.pending ?? this.cursor)!);
  }

  private dimensions(r: Room, format: Format, raw: boolean) {
    const polygon = raw && r.raw ? r.raw.polygon : r.polygon;
    const { engine } = this;
    const elevation = engine.model.storey(r.storey)?.elevation.value ?? 0;
    const z = Math.max(elevation, ...r.floor.facets.flat().map((p) => p[2])) + 12;
    const level = engine.model.order.get(r.storey) ?? 0;
    const corners = Model.corners(polygon);
    const lines: number[] = [];
    const add = (a: P3, b: P3) => lines.push(...engine.toWorld(a, level).toArray(), ...engine.toWorld(b, level).toArray());
    const about = r.determined ? '' : '≈ ';
    corners.forEach((a, i) => {
      const b = corners[(i + 1) % corners.length];
      const len = Math.hypot(b[0] - a[0], b[1] - a[1]);
      if (len < 120) return;
      const d: P2 = [(b[0] - a[0]) / len, (b[1] - a[1]) / len];
      const n: P2 = [-d[1], d[0]]; // into the room: rings run counter-clockwise
      const gap = Math.min(320, len * 0.35);
      const at = (s: number, k: number, up = 0): P3 => [a[0] + d[0] * s + n[0] * k, a[1] + d[1] * s + n[1] * k, z + up];
      add(at(0, gap), at(len, gap));
      for (const s of [0, len]) {
        add(at(s, 60), at(s, gap + 70));
        const e = s === 0 ? 1 : -1;
        add(at(s - 45 * e, gap - 45), at(s + 45 * e, gap + 45));
      }
      const mid = at(len / 2, gap);
      if (inRing(polygon, mid[0], mid[1])) this.label('dim', mid, level, about + format.short(len), '', len);
    });
    this.lines(lines, accent(engine.theme));

    // Height in the corner at the back, where no wall is cut away.
    const back = [...corners].sort((p, q) => q[0] * 0.4 + q[1] - (p[0] * 0.4 + p[1]))[0];
    const c = centroid(r.polygon);
    const k = 110 / (Math.hypot(c[0] - back[0], c[1] - back[1]) || 1);
    const [hx, hy] = [back[0] + (c[0] - back[0]) * k, back[1] + (c[1] - back[1]) * k];
    const height: number[] = [];
    const vertical = (z0: number, z1: number) => height.push(...engine.toWorld([hx, hy, z0], level).toArray(), ...engine.toWorld([hx, hy, z1], level).toArray());
    const top = this.ceilingAt(r.id, hx, hy) ?? elevation + r.clear_height.max;
    vertical(z, top);
    this.lines(height, accent(engine.theme));
    this.label('dim', [hx, hy, (z + top) / 2], level, `↕ ${about}${format.short(raw && r.raw?.clear_height ? r.raw.clear_height : top - z + 12)}`, '', 1e5);

    const groups = new Map<string, { text: string; spots: P3[] }>();
    for (const o of engine.model.geo.openings) {
      if (!o.rooms.includes(r.id) || !o.width.value || !o.height.value) continue;
      const quad = o.rooms[0] === r.id ? o.quad_inside : o.quad_outside;
      const m: P3 = [(quad[0][0] + quad[2][0]) / 2, (quad[0][1] + quad[2][1]) / 2, (quad[0][2] + quad[2][2]) / 2];
      const text = `${format.short(o.width.value)} × ${format.short(o.height.value)}`;
      const key = `${text} ${wallLine(quad[0], quad[1])}`;
      groups.set(key, { text, spots: [...(groups.get(key)?.spots ?? []), m] });
    }
    // Equal openings along one side of the room share a label, placed at the one closest to the middle that is free.
    for (const { text, spots } of groups.values()) {
      const c = [0, 1].map((k) => spots.reduce((n, p) => n + p[k], 0) / spots.length);
      const off = (p: P3) => Math.hypot(p[0] - c[0], p[1] - c[1]);
      const [first, ...others] = [...spots].sort((a, b) => off(a) - off(b));
      this.label('dim', first, level, spots.length > 1 ? `${spots.length} × ${text}` : text, '', 10 + spots.length, 'minor', others);
    }
  }
  private ceilingAt(room: string, x: number, y: number): number | null {
    const r = this.engine.model.geo.rooms.find((q) => q.id === room)!;
    for (const f of r.ceiling.facets) {
      if (!inRing(f, x, y)) continue;
      const [a, b, c] = [f[0], f[1], f[2]];
      const u = [b[0] - a[0], b[1] - a[1], b[2] - a[2]];
      const v = [c[0] - a[0], c[1] - a[1], c[2] - a[2]];
      const n = [u[1] * v[2] - u[2] * v[1], u[2] * v[0] - u[0] * v[2], u[0] * v[1] - u[1] * v[0]];
      return Math.abs(n[2]) < 1e-6 ? a[2] : a[2] - (n[0] * (x - a[0]) + n[1] * (y - a[1])) / n[2];
    }
    return null;
  }

  /** Named axes with their bubbles, as on a plan. */
  private grid() {
    const { engine } = this;
    const level = engine.level ?? engine.model.storeyIds.length - 1;
    const z = (engine.model.geo.storeys.find((s) => engine.model.order.get(s.id) === level)?.elevation.value ?? 0) + 5;
    const points: number[] = [];
    for (const { name, line } of engine.model.geo.grid) {
      const [a, b] = [line[0], line[line.length - 1]];
      const len = Math.hypot(b[0] - a[0], b[1] - a[1]) || 1;
      const out = (p: P2, sign: number): P3 => [p[0] + (sign * (b[0] - a[0]) * 1200) / len, p[1] + (sign * (b[1] - a[1]) * 1200) / len, z];
      const [from, to] = [out(a, -1), out(b, 1)];
      points.push(...engine.toWorld(from, level).toArray(), ...engine.toWorld(to, level).toArray());
      this.label('grid', from, level, name, '', 5e5);
    }
    this.lines(points, engine.theme === 'dark' ? '#71717a' : '#a1a1aa', true);
  }

  /** The place that was clicked, with the circle in which lines are listed. */
  private asked(at: P3) {
    const e = this.engine.state.sel ? this.engine.model.entities.get(this.engine.state.sel) : undefined;
    if (e?.kind !== 'plot' && e?.kind !== 'area') return this.cross(this.engine.toWorld(at));
    this.circle(at, AROUND);
    this.cross(this.engine.toWorld(at));
  }
  private circle(at: P3, radius: number) {
    const points: number[] = [];
    const spot = (k: number) => {
      const a = (k / 36) * 2 * Math.PI;
      const [x, y] = [at[0] + radius * Math.cos(a), at[1] + radius * Math.sin(a)];
      const z = this.engine.model.geo.site ? terrainAt(this.engine.model.geo.site, [x, y]) : null;
      return this.engine.toWorld([x, y, (z ?? at[2]) + 60]).toArray();
    };
    for (let k = 0; k < 36; k++) points.push(...spot(k), ...spot(k + 1));
    this.lines(points, accent(this.engine.theme));
  }

  private relations(selected: string | null) {
    const { engine } = this;
    const { model } = engine;
    const place = (id: string) => {
      const e = model.entities.get(id);
      if (e?.kind !== 'node') return null;
      const level = model.order.get(e.data.storey) ?? 0;
      if (engine.level !== null && level !== engine.level) return null;
      return engine.toWorld(e.data.position, level);
    };
    const mine = selected ? new Set([...model.controlsOf(selected).acts, ...model.controlsOf(selected).actedBy]) : null;
    const list = mine?.size ? [...mine] : model.controls;
    const points: number[] = [];
    for (const c of list) {
      const a = place(c.from);
      const b = place(c.to);
      if (!a || !b) continue;
      const mid = a.clone().add(b).multiplyScalar(0.5);
      mid.z = Math.max(a.z, b.z) + 0.25 + a.distanceTo(b) * 0.18;
      const curve = new QuadraticBezierCurve3(a, mid, b).getPoints(18);
      for (let i = 0; i < curve.length - 1; i++) points.push(...curve[i].toArray(), ...curve[i + 1].toArray());
    }
    this.lines(points, engine.theme === 'dark' ? '#f0abfc' : '#a21caf', true);
  }

  private measured(a: Vector3, b: Vector3, format: Format, t: (typeof dict)['en']) {
    this.cross(a);
    this.cross(b);
    this.lines([...a.toArray(), ...b.toArray()], accent(this.engine.theme));
    const d = b.clone().sub(a);
    const flat = Math.hypot(d.x, d.y) * 1000;
    const height = Math.abs(d.z) * 1000;
    const detail = [
      ...(flat > 5 && height > 5 ? [t.horizontal + ' ' + format.length(flat), t.vertical + ' ' + format.length(height)] : []),
      ...(drawnHeight(this.onPanel.get(a), this.onPanel.get(b)) ? [t.solar.drawnOnly] : []),
    ].join(' · ');
    const mid = a.clone().add(b).multiplyScalar(0.5);
    this.push('measure', [() => mid], format.length(d.length() * 1000), detail, 1e7);
  }
  private cross(p: Vector3) {
    const s = 0.06;
    const l: number[] = [];
    for (const v of [new Vector3(s, 0, 0), new Vector3(0, s, 0), new Vector3(0, 0, s)]) l.push(...p.clone().sub(v).toArray(), ...p.clone().add(v).toArray());
    this.lines(l, accent(this.engine.theme));
  }

  private lines(points: number[], color: string, dashed = false) {
    if (!points.length) return;
    const g = new BufferGeometry();
    g.setAttribute('position', new Float32BufferAttribute(points, 3));
    const base = { color, depthTest: false, transparent: true };
    const l = new LineSegments(g, dashed ? new LineDashedMaterial({ ...base, dashSize: 0.09, gapSize: 0.05 }) : new LineBasicMaterial(base));
    if (dashed) l.computeLineDistances();
    l.renderOrder = 10;
    l.frustumCulled = false;
    this.group.add(l);
  }

  private label(kind: Label['kind'], p: P3, level: number, text: string, sub: string, priority: number, extra = '', others: P3[] = []) {
    this.push(kind, [p, ...others].map((q) => () => this.engine.toWorld(q, level)), text, sub, priority, extra);
  }
  private push(kind: Label['kind'], at: Label['at'], text: string, sub: string, priority: number, extra = '') {
    const el = document.createElement('div');
    el.className = `label label-${kind} ${extra}`;
    el.textContent = text;
    if (sub) {
      const s = document.createElement('span');
      s.textContent = sub;
      el.append(s);
    }
    this.root.append(el);
    this.labels.push({ kind, at, el, priority, width: 0, height: 0 });
  }

  /** Puts labels at their projected place; of two that overlap the more important one stays. */
  place() {
    const taken: [number, number, number, number][] = [];
    const { x: w, y: h } = this.engine.viewport;
    for (const l of [...this.labels].sort((a, b) => b.priority - a.priority)) {
      if (!l.width) {
        l.width = l.el.offsetWidth;
        l.height = l.el.offsetHeight;
      }
      l.el.style.visibility = 'hidden';
      for (const at of l.at) {
        const s = this.engine.toScreen(at());
        const box: [number, number, number, number] = [s.x - l.width / 2 - 4, s.y - l.height / 2 - 2, s.x + l.width / 2 + 4, s.y + l.height / 2 + 2];
        const free = s.front && box[2] > 0 && box[3] > 0 && box[0] < w && box[1] < h && !taken.some((t) => box[0] < t[2] && box[2] > t[0] && box[1] < t[3] && box[3] > t[1]);
        if (!free) continue;
        taken.push(box);
        l.el.style.visibility = 'visible';
        l.el.style.transform = `translate(${Math.round(s.x)}px, ${Math.round(s.y)}px) translate(-50%, -50%)`;
        break;
      }
    }
  }

  private clear() {
    for (const c of this.group.children as LineSegments[]) {
      c.geometry.dispose();
      (c.material as LineBasicMaterial).dispose();
    }
    this.group.clear();
    this.root.replaceChildren();
    this.labels = [];
  }
  dispose() {
    this.clear();
  }
}

/** Names the line through two points by direction (whole degrees) and distance from the origin (steps of 200 mm). */
function wallLine(a: ArrayLike<number>, b: ArrayLike<number>): string {
  let angle = Math.atan2(b[1] - a[1], b[0] - a[0]);
  if (angle < -0.01) angle += Math.PI;
  if (angle > Math.PI - 0.01) angle -= Math.PI;
  return `${Math.round((angle * 180) / Math.PI / 3)} ${Math.round((a[0] * -Math.sin(angle) + a[1] * Math.cos(angle)) / 200)}`;
}

/** Point well inside a ring for a label: the centroid, or the middle of the widest free stretch when it lies outside. */
export function centroid(ring: P2[]): P2 {
  let [x, y, area] = [0, 0, 0];
  ring.forEach((a, i) => {
    const b = ring[(i + 1) % ring.length];
    const c = a[0] * b[1] - b[0] * a[1];
    area += c;
    x += (a[0] + b[0]) * c;
    y += (a[1] + b[1]) * c;
  });
  const p: P2 = [x / (3 * area), y / (3 * area)];
  if (inRing(ring, p[0], p[1])) return p;
  const ys = ring.map((q) => q[1]);
  let best = { len: 0, at: p };
  for (let i = 1; i < 8; i++) {
    const yy = Math.min(...ys) + ((Math.max(...ys) - Math.min(...ys)) * i) / 8 + 0.37;
    const cuts = ring.flatMap((a, j) => {
      const b = ring[(j + 1) % ring.length];
      return a[1] > yy !== b[1] > yy ? [a[0] + ((yy - a[1]) / (b[1] - a[1])) * (b[0] - a[0])] : [];
    }).sort((a, b) => a - b);
    for (let j = 0; j + 1 < cuts.length; j += 2) {
      if (cuts[j + 1] - cuts[j] > best.len) best = { len: cuts[j + 1] - cuts[j], at: [(cuts[j] + cuts[j + 1]) / 2, yy] };
    }
  }
  return best.at;
}
