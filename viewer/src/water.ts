import type { Segment } from './contract.ts';
import { type Entity, type Model, nodeOf } from './model.ts';

export const GUTTER = 'plumb:gutter';
export const RAIN_PIPE = 'plumb:rain_pipe';

/** Where the water at a place comes from and goes to: devices, the nearest first. */
export interface WaterWay {
  from: string[];
  to: string[];
  /** m² of roof, seen from above, whose rain passes here; null when no gutter lies upstream. */
  roof: number | null;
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
  const roofs = all.filter((x) => passed.has(x.segment.id) && x.segment.catchment).map((x) => x.segment.catchment!.area);
  return { from, to, roof: roofs.length ? roofs.reduce((a, b) => a + b, 0) : null, lines: [...new Set([...passed, ...beyond])] };
}

/** Fall of a gutter towards its outlet, mm per m; null when it is recorded as level or nobody measured the heights. */
export function gutterFall(g: Segment): number | null {
  const [a, b] = [g.polyline[0], g.polyline[g.polyline.length - 1]];
  const run = Math.hypot(b[0] - a[0], b[1] - a[1]);
  const fall = a[2] - b[2];
  return run > 1 && Math.abs(fall) >= 0.5 ? (fall / run) * 1000 : null;
}
