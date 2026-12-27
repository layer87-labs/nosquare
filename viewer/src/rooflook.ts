import type { BuildingElement, P3, Roof, Trim } from './contract.ts';
import { inRing, type Model } from './model.ts';

/** What a roof looks like, for its card and for the 3D view. What nobody has entered is drawn as is usual, and said to be so. */

export type RoofPlane = Roof['planes'][number];
/** Drawn on the covering; the numbers of the shader are in scene/roofs.ts. */
export type Pattern = 'plain' | 'tiles' | 'slate' | 'seam' | 'sheet' | 'gravel' | 'green';

/** Below this pitch in degrees a roof is a plain surface with a metal edge until somebody has said more. */
export const FLAT = 8;

export const flat = (r: Roof) => r.planes.every((p) => p.pitch_deg < FLAT);
export const glazed = (r: Roof) => /skylight|glass|roof_window/.test(r.type);

/** What a side is covered with: its outermost covering layer, else the material of the side. */
export function coveringOf(p: RoofPlane): string | null {
  const layer = p.layers?.findLast((l) => l.function === 'covering')?.material;
  const known = layer ?? p.material;
  return known && known !== 'unknown' ? known : null;
}

export function patternOf(model: Model, material: string | null, pitch: number): Pattern {
  if (!material) return pitch < FLAT ? 'plain' : 'tiles';
  const known = model.geo.materials[material];
  const m = material.toLowerCase();
  if (/slate|schiefer|shingle|schindel/.test(m)) return 'slate';
  if (known?.category === 'roof_tile' || /tile|ziegel|dachstein/.test(m)) return 'tiles';
  if (known?.category === 'metal' || /seam|falz|zinc|zink|copper|kupfer|metal|steel|alumin|blech/.test(m)) return 'seam';
  if (known?.category === 'membrane' || /bitumen|membrane|felt|bahn|epdm/.test(m)) return 'sheet';
  if (known?.category === 'gravel' || /gravel|kies/.test(m)) return 'gravel';
  if (known?.category === 'planting' || /green|sedum|gründach/.test(m)) return 'green';
  return 'plain';
}

const OF_PATTERN: Record<Pattern, string> = { plain: 'metal', tiles: 'roof', slate: 'slate', seam: 'metal', sheet: 'bitumen', gravel: 'gravel', green: 'planting' };

/** Colour token of a covering. A "~" before a hex colour lets it get darker in dark mode. */
export function coveringColor(model: Model, r: Roof, p: RoofPlane): string {
  if (r.covering_color) return ownColor(r.covering_color, 'roof_');
  const material = coveringOf(p);
  const known = material ? model.geo.materials[material] : undefined;
  if (known?.registered && known.color && !['clay tiles', 'gravel', 'green roof'].includes(material!)) return `~${known.color}`;
  return OF_PATTERN[patternOf(model, material, p.pitch_deg)];
}

const ownColor = (color: string, of: string) => (color.startsWith('#') ? `~${color}` : of + color);

export interface EdgeLook {
  front: NonNullable<Trim['front']>;
  below: 'slope' | 'level' | 'open';
  frontColor: string;
  belowColor: string;
  material: NonNullable<Trim['material']>;
}

/** How an edge of a side is clad, with the gaps filled by what is usual. */
export function edgeLook(r: Roof, p: RoofPlane, side: number): EdgeLook {
  const own = p.trims?.find((t) => t.side === side);
  const said: Trim = own ?? r.trim ?? {};
  const front = said.front ?? (flat(r) ? 'metal' : 'wood');
  const material = said.material ?? (front === 'none' ? 'wood' : front);
  const painted = said.color && ownColor(said.color, 'roof_');
  return {
    front, material, below: own?.instead ? 'slope' : (said.below ?? 'slope'),
    frontColor: front === 'none' ? 'light_wood' : (painted ?? `trim_${front}`), belowColor: painted ?? `trim_${material}`,
  };
}

/** Whether this is a rafter that is there when the roof is. */
export const isRafter = (e: BuildingElement, r: Roof, plan: boolean) => /rafter/.test(e.type) && (e.state === r.state || (e.state !== 'removed' && (plan || e.state !== 'planned')));

const REACH = 300; // mm from the eaves, where a rafter still counts as one that carries it

/**
 * How far the lower side of the rafters is from the covering, at right angles to it: by the layers, else by the deepest of the
 * rafters that reach the eaves. Null when nobody knows. `plan`: whether planned rafters are there.
 */
export function rafterDepth(model: Model, r: Roof, p: RoofPlane, plan: boolean): number | null {
  const at = p.layers?.findIndex((l) => l.function === 'rafters') ?? -1;
  if (at >= 0) { // from inside to outside; a membrane without a thickness is too thin to matter
    const sum = p.layers!.slice(at).reduce((n, l) => n + (l.thickness.value ?? (l.function === 'membrane' ? 0 : NaN)), 0);
    if (sum > 0) return sum;
  }
  const n = normalOf(p.ring);
  if (!n) return null;
  const [a] = p.ring;
  const lowest = Math.min(...p.ring.map((q) => q[2]));
  const most = (p.thickness.value ?? 0) + 60;
  let deep = 0;
  for (const e of model.geo.elements) {
    if (!isRafter(e, r, plan) || !e.determined) continue;
    for (const s of e.solids) {
      const under = s.bottom.filter((q) => inRing(p.ring, q[0], q[1])).map((q) => {
        const depth = (a[0] - q[0]) * n[0] + (a[1] - q[1]) * n[1] + (a[2] - q[2]) * n[2];
        return { depth, up: (q[2] + depth * n[2] - lowest) / Math.hypot(n[0], n[1]) };
      });
      if (under.length > 1 && under.every((x) => x.depth > 40 && x.depth < most) && under.some((x) => x.up < REACH)) deep = Math.max(deep, ...under.map((x) => x.depth));
    }
  }
  return deep || null;
}

function normalOf(ring: P3[]): P3 | null {
  const n: P3 = [0, 0, 0];
  ring.forEach((p, i) => {
    const q = ring[(i + 1) % ring.length];
    n[0] += (p[1] - q[1]) * (p[2] + q[2]);
    n[1] += (p[2] - q[2]) * (p[0] + q[0]);
    n[2] += (p[0] - q[0]) * (p[1] + q[1]);
  });
  const long = Math.hypot(...n) * Math.sign(n[2]);
  return long ? [n[0] / long, n[1] / long, n[2] / long] : null;
}

/** What its card says of a roof. */
export interface LookFacts {
  /** Materials of its sides, null when nobody knows. */
  covering: string[] | null;
  color: string | null;
  trim: Trim | null;
  /** Edges that are clad in another way. */
  differ: number;
  /** Why a level box is missing somewhere. */
  instead: ('room' | 'opening')[];
}

export function lookFacts(r: Roof): LookFacts {
  const materials = [...new Set(r.planes.map(coveringOf).filter((m) => m !== null))];
  const trims = r.planes.flatMap((p) => p.trims ?? []);
  return {
    covering: materials.length ? materials : null, color: r.covering_color ?? null, trim: r.trim ?? null,
    differ: trims.filter((t) => (['front', 'below', 'material', 'color'] as const).some((k) => t[k] !== r.trim?.[k])).length,
    instead: [...new Set(trims.flatMap((t) => (t.instead ? [t.instead] : [])))],
  };
}
