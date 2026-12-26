import type { Segment } from './contract.ts';
import { type Entity, type Model, nodeOf } from './model.ts';

export const GUTTER = 'plumb:gutter';
export const RAIN_PIPE = 'plumb:rain_pipe';

const BRACKET = 'plumb:gutter_bracket';
/** A drop below an outlet is shorter, mm; what runs straight down for longer does so at the wall. */
const DROP = 500;

/** What of the rain water has no hold without the roof. */
export interface Hanging {
  /** Gutters, what sits on them, and pipes and bends on the way to the wall. */
  whole: Set<string>;
  /** Points of a rain pipe from where it runs down the wall, by its id. */
  rest: Map<string, [from: number, to: number]>;
}

export function hangsOnRoof(model: Model): Hanging {
  const segments = model.geo.systems.flatMap((s) => s.segments);
  const whole = new Set(model.geo.systems.flatMap((s) => s.nodes).filter((n) => n.type === BRACKET).map((n) => n.id));
  const rest: Hanging['rest'] = new Map();
  const queue: string[] = [];
  for (const g of segments) {
    if (g.type !== GUTTER) continue;
    whole.add(g.id);
    queue.push(nodeOf(g.from), nodeOf(g.to));
  }
  const pipes = segments.filter((g) => g.type === RAIN_PIPE);
  for (let n = queue.pop(); n !== undefined; n = queue.pop()) {
    if (whole.has(n)) continue;
    whole.add(n);
    for (const g of pipes) {
      const ends = [nodeOf(g.from), nodeOf(g.to)];
      if (!ends.includes(n) || whole.has(g.id) || rest.has(g.id)) continue;
      const last = g.polyline.length - 1;
      const back = ends[0] !== n;
      const at = (i: number) => (back ? last - i : i);
      const line = g.polyline.map((_, i) => g.polyline[at(i)]);
      const down = line.findIndex((p, i) => i < last && p[2] - line[i + 1][2] >= DROP && Math.hypot(line[i + 1][0] - p[0], line[i + 1][1] - p[1]) < 0.1 * (p[2] - line[i + 1][2]));
      if (down === 0) continue; // straight down from the gutter
      if (down > 0) {
        rest.set(g.id, back ? [0, at(down)] : [down, last]);
        continue;
      }
      whole.add(g.id);
      queue.push(back ? ends[0] : ends[1]);
    }
  }
  return { whole, rest };
}

export interface Roof {
  /** m², seen from above. */
  area: number;
  /** Something on the way up is not recorded or has no direction: more may flow in. */
  partial: boolean;
  /** A corner of the roof is assumed, or its place is not certain. */
  assumed: boolean;
}

/** Where the water at a place comes from and goes to: devices, the nearest first. */
export interface WaterWay {
  from: string[];
  to: string[];
  /** Rain from the roof planes straight above the gutters on the way; null when no gutter lies upstream. */
  roof: Roof | null;
  /** The lines of both directions. */
  lines: string[];
}

/** Pipes in which the ports say which way the water flows, as [from, to]. */
function flows(model: Model): { segment: Segment; from: string; to: string }[] {
  const role = new Map<string, string>();
  for (const s of model.geo.systems) for (const n of s.nodes) for (const p of n.ports) role.set(`${n.id}/${p.id}`, p.role);
  return model.geo.systems
    .filter((s) => s.type.startsWith('plumb:'))
    .flatMap((s) => s.segments)
    .filter((g) => role.get(g.from) === 'out' && role.get(g.to) === 'in' && g.state !== 'planned' && g.state !== 'removed')
    .map((segment) => ({ segment, from: nodeOf(segment.from), to: nodeOf(segment.to) }));
}

/** Follows the water both ways, also from one system into the next. Null for what carries none in a known direction. */
export function waterWay(model: Model, e: Entity): WaterWay | null {
  if ((e.kind !== 'node' && e.kind !== 'segment') || !e.system) return null;
  const all = flows(model);
  const here = e.kind === 'segment' ? all.find((x) => x.segment.id === e.id) : undefined;
  if (e.kind === 'segment' ? !here : !all.some((x) => x.from === e.id || x.to === e.id)) return null;
  const passed = new Set<string>(here ? [here.segment.id] : []);
  const beyond = new Set<string>();
  const follow = (start: string[], up: boolean): string[] => {
    const seen = new Set<string>(e.kind === 'node' ? [e.id] : []);
    const out: string[] = [];
    const queue = [...start];
    for (let n = queue.shift(); n !== undefined; n = queue.shift()) {
      if (n !== e.id && seen.has(n)) continue;
      seen.add(n);
      if (n !== e.id) out.push(n);
      for (const x of all) {
        if ((up ? x.to : x.from) !== n) continue;
        (up ? passed : beyond).add(x.segment.id);
        const next = up ? x.from : x.to;
        if (!seen.has(next)) queue.push(next);
      }
    }
    return out;
  };
  const from = follow([here ? here.from : e.id], true);
  const to = follow([here ? here.to : e.id], false);
  const gutters = all.filter((x) => passed.has(x.segment.id) && x.segment.type === GUTTER).map((x) => x.segment.catchment);
  const known = gutters.filter((c) => c !== undefined);
  const roof = gutters.length ? {
    area: known.reduce((a, c) => a + c.area, 0),
    partial: known.length < gutters.length || openUpstream(model, [...from, here ? here.from : e.id], all),
    assumed: known.some((c) => !c.determined || c.provenance === 'assumed'),
  } : null;
  return { from, to, roof, lines: [...new Set([...passed, ...beyond])] };
}

/** Whether water may arrive at one of these devices that nobody recorded: an inlet without a line, or a line whose direction is unknown. */
function openUpstream(model: Model, nodes: string[], all: { segment: Segment }[]): boolean {
  const directed = new Set(all.map((x) => x.segment.id));
  const wanted = new Set(nodes);
  const joined = new Set<string>();
  for (const s of model.geo.systems) {
    for (const g of s.segments) {
      joined.add(g.from).add(g.to);
      if (s.type.startsWith('plumb:') && !directed.has(g.id) && g.state !== 'planned' && g.state !== 'removed' && (wanted.has(nodeOf(g.from)) || wanted.has(nodeOf(g.to)))) return true;
    }
  }
  return model.geo.systems.some((s) => s.nodes.some((n) => wanted.has(n.id) && n.ports.some((p) => p.role !== 'out' && !joined.has(`${n.id}/${p.id}`))));
}

export interface GutterFall {
  /** mm per m along the gutter, positive towards the outlet; without an outlet at one end, its size only. */
  perMetre: number;
  /** Whether one end is an outlet, so that the direction means something. */
  outlet: boolean;
  /** Less than what the measured heights leave open, 95 %. */
  uncertain: boolean;
  /** Lower somewhere in the middle than at both ends, or higher: water does not run through. */
  uneven: boolean;
}

/** Fall of a gutter; null where its heights do not tell one. */
export function gutterFall(model: Model, g: Segment): GutterFall | null {
  if (!g.fall) return null;
  let run = 0;
  for (let i = 1; i < g.polyline.length; i++) run += Math.hypot(g.polyline[i][0] - g.polyline[i - 1][0], g.polyline[i][1] - g.polyline[i - 1][1]);
  if (run < 1) return null;
  const isOutlet = (port: string) => {
    const e = model.entities.get(nodeOf(port));
    return e?.kind === 'node' && e.data.type === 'plumb:gutter_outlet';
  };
  const [start, end] = [isOutlet(g.from), isOutlet(g.to)];
  const outlet = start !== end;
  const steps = g.polyline.slice(1).map((p, i) => g.polyline[i][2] - p[2]);
  const value = (g.fall.value / run) * 1000;
  return {
    perMetre: outlet ? (start ? -value : value) : Math.abs(value),
    outlet,
    uncertain: Math.abs(g.fall.value) < 1.96 * g.fall.sigma,
    uneven: steps.some((d) => d > 0.5) && steps.some((d) => d < -0.5),
  };
}
