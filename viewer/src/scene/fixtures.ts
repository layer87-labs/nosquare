import type { P3, Solid } from '../contract.ts';
import { boxSolid } from '../geometry/mesh.ts';

/** One colour of a fixture. `outside` marks what may leave the proxy box, such as a tap or a shower column. */
export interface FixturePart {
  color: string;
  solids: Solid[];
  outside?: boolean;
}

type P2 = [number, number];

/** Rounded rectangle in the coordinates of a fixture: along its back, away from the wall. Counter-clockwise. */
function rounded(w: number, d0: number, d1: number, back: number, front: number, steps = 6): P2[] {
  const corner = (cx: number, cy: number, r: number, from: number): P2[] =>
    r < 1 ? [[cx, cy]] : Array.from({ length: steps + 1 }, (_, i): P2 => { const a = from + (i / steps) * (Math.PI / 2); return [cx + r * Math.cos(a), cy + r * Math.sin(a)]; });
  const half = w / 2;
  return [
    ...corner(half - front, d1 - front, front, 0), ...corner(-half + front, d1 - front, front, Math.PI / 2),
    ...corner(-half + back, d0 + back, back, Math.PI), ...corner(half - back, d0 + back, back, (3 * Math.PI) / 2),
  ];
}
const disc = (x: number, y: number, r: number, sides = 20): P2[] => Array.from({ length: sides }, (_, i): P2 => { const a = (i / sides) * 2 * Math.PI; return [x + r * Math.cos(a), y + r * Math.sin(a)]; });

/**
 * Simple but recognisable shapes for what stands or hangs in a room, inside the box given by `size`.
 * `low` is the middle of the back at the bottom. Null: nothing better than the box is known.
 */
export function fixtureParts(type: string, low: P3, direction: [number, number], size: number[], props: Record<string, unknown> = {}): FixturePart[] | null {
  const kind = type.split(':')[1] ?? type;
  const [w, d, h] = size;
  const at = ([x, y]: P2, z: number): P3 => [low[0] + direction[0] * x - direction[1] * y, low[1] + direction[1] * x + direction[0] * y, low[2] + z];
  const prism = (bottom: P2[], z0: number, z1: number, top = bottom): Solid => ({ role: 'body', bottom: bottom.map((p) => at(p, z0)), top: top.map((p) => at(p, z1)) });
  const box = (x: number, y: number, bw: number, bd: number, z0: number, z1: number) => boxSolid(at([x, y], z0), direction, bw, bd, z1 - z0);
  /** Wall between two rings with the same number of corners. */
  const shell = (outer: P2[], inner: P2[], z0: number, z1: number): Solid[] =>
    outer.map((p, i) => { const j = (i + 1) % outer.length; return prism([p, outer[j], inner[j], inner[i]], z0, z1); });
  /** Disc in front of an upright face, its axis points away from the wall. */
  const upright = (x: number, z: number, r: number, y0: number, y1: number): Solid => {
    const ring = (y: number) => disc(0, 0, r, 24).map(([a, b]) => at([x - a, y], z + b));
    return { role: 'body', bottom: ring(y0), top: ring(y1) };
  };
  const tap = (z: number, y = 35, reach = 130, x = 0): FixturePart => ({ color: 'metal', outside: true, solids: [box(x, y, 26, 26, z, z + 150), box(x, y + 26, 22, reach, z + 128, z + 150)] });
  /** How many somebody counted; one when nobody did. */
  const count = (key: string) => (typeof props[key] === 'number' ? Math.min(Math.max(Math.round(props[key]), 1), 4) : 1);
  /** Middles of things side by side within the width. */
  const middles = (n: number) => Array.from({ length: n }, (_, i) => ((i + 0.5) / n - 0.5) * w);
  if (kind === 'detector') return [
    { color: 'ceramic', solids: [prism(disc(0, d / 2, w * 0.44, 24), 0, h * 0.4, disc(0, d / 2, w / 2, 24)), prism(disc(0, d / 2, w / 2, 24), h * 0.6, h)] },
    { color: 'dark', solids: [prism(disc(0, d / 2, w * 0.46, 24), h * 0.4, h * 0.6)] },
  ];

  if (kind === 'wc' && Math.min(w, d) >= 250) {
    const tank = h > 500;
    const back = tank ? d * 0.26 : 0;
    const seat = tank ? h * 0.52 : h;
    const ring = (inset: number, from = back) => rounded(w - 2 * inset, from, d - inset, 20, Math.min(w - 2 * inset, d - back) * 0.48);
    return [
      { color: 'ceramic', solids: [prism(ring(w * 0.2), tank ? 0 : seat * 0.12, seat - 40, ring(8))] },
      ...(tank ? [{ color: 'ceramic', solids: [box(0, 0, w, back, seat - 40, h)] }] : []),
      { color: 'device', solids: shell(ring(0), ring(w * 0.19, back + 90), seat - 40, seat - 12) },
      { color: 'dark', solids: [prism(ring(w * 0.19, back + 90), seat - 42, seat - 38)] },
    ];
  }
  if (/^(basin|kitchen_sink|sink)$/.test(kind) && Math.min(w, d) >= 250) {
    const sink = kind !== 'basin';
    const rim = Math.min(w, d) * (sink ? 0.07 : 0.09);
    const outer = rounded(w, 0, d, 5, sink ? 20 : Math.min(w, d) * 0.3);
    const inner = rounded(w - 2 * rim, rim * (sink ? 1.6 : 2), d - rim, 30, Math.min(w, d) * (sink ? 0.12 : 0.25));
    const small = rounded(w * 0.6, 0, d * 0.7, 5, Math.min(w, d) * 0.2);
    const color = sink ? 'metal' : 'ceramic';
    const taps = middles(count('plumb.taps')).map((x) => tap(h, rim * 0.6, d * 0.35, x));
    const bowls = count('plumb.bowls');
    if (bowls > 1) {
      const cell = w / bowls;
      const round = Math.min(cell, d) * (sink ? 0.1 : 0.22);
      const moved = (ring: P2[], x: number) => ring.map((p): P2 => [p[0] + x, p[1]]);
      const whole = rounded(w, 0, d, 1, 1);
      const bowl = rounded(cell - 2 * rim, rim * (sink ? 1.6 : 2), d - rim, round, round);
      return [
        { color, solids: [prism(sink ? whole : rounded(w * 0.8, 0, d * 0.7, 1, 1), 0, h * 0.45, whole)] },
        { color, solids: middles(bowls).flatMap((x) => shell(moved(rounded(cell, 0, d, 1, 1), x), moved(bowl, x), h * 0.45, h)) },
        ...taps,
      ];
    }
    return [
      { color, solids: [prism(sink ? outer : small, 0, h * 0.45, outer)] },
      { color, solids: shell(outer, inner, h * 0.45, h) },
      ...taps,
    ];
  }
  if (kind === 'bathtub') {
    const outer = rounded(w, 0, d, 15, 15);
    const inner = rounded(w - 140, 70, d - 70, Math.min(w, d) * 0.28, Math.min(w, d) * 0.28);
    return [{ color: 'ceramic', solids: [prism(outer, 0, h * 0.3)] }, { color: 'ceramic', solids: shell(outer, inner, h * 0.3, h) }, tap(h, 20, 110)];
  }
  if (kind === 'shower' && h < 400) {
    const outer = rounded(w, 0, d, 5, 5);
    const inner = rounded(w - 80, 40, d - 40, 30, 30);
    return [
      { color: 'ceramic', solids: [prism(outer, 0, h * 0.5)] },
      { color: 'ceramic', solids: shell(outer, inner, h * 0.5, h) },
      { color: 'metal', outside: true, solids: [box(0, 20, 28, 28, 900, 2080), box(0, 48, 24, 300, 2056, 2080), prism(disc(0, 320, 110), 2036, 2056), box(0, 20, 220, 50, 1050, 1095)] },
    ];
  }
  if (kind === 'washing_machine' || kind === 'dryer') {
    const count = h > 1400 ? 2 : 1; // a tower: dryer on washing machine
    const one = h / count;
    return Array.from({ length: count }, (_, i) => i * one).flatMap((z): FixturePart[] => [
      { color: 'ceramic', solids: [box(0, 0, w, d - 30, z + 4, z + one - 4)] },
      { color: 'metal', solids: [upright(0, z + one * 0.46, Math.min(w, one) * 0.3, d - 30, d - 12)] },
      { color: 'dark', solids: [upright(0, z + one * 0.46, Math.min(w, one) * 0.23, d - 12, d)] },
      { color: 'device', solids: [box(0, d - 30, w * 0.92, 12, z + one * 0.84, z + one * 0.95)] },
    ]);
  }
  if (kind === 'boiler' && h < 1300) {
    return [
      { color: 'ceramic', solids: [prism(rounded(w, 0, d - 6, 2, 25), 0, h)] },
      { color: 'dark', solids: [box(0, d - 7, w * 0.45, 7, h * 0.1, h * 0.2)] },
      { color: 'metal', outside: true, solids: [-0.32, -0.16, 0, 0.16, 0.32].map((x) => prism(disc(x * w, d * 0.35, 11, 10), -90, 0)) },
    ];
  }
  if (kind === 'radiator' && w >= 300 && h >= 200) {
    const count = Math.max(4, Math.round(w / 70));
    const pitch = w / count;
    return [
      { color: 'ceramic', solids: Array.from({ length: count }, (_, i) => box(-w / 2 + (i + 0.5) * pitch, d * 0.25, pitch * 0.72, d * 0.75, 0, h)) },
      { color: 'ceramic', solids: [box(0, d * 0.4, w, d * 0.35, h * 0.05, h * 0.12), box(0, d * 0.4, w, d * 0.35, h * 0.88, h * 0.95)] },
    ];
  }
  if (kind === 'path_luminaire') {
    return [
      { color: 'dark', solids: [prism(disc(0, d / 2, w * 0.28, 10), 0, h * 0.72), prism(disc(0, d / 2, w / 2, 12), h * 0.94, h)] },
      { color: 'lamp', solids: [prism(disc(0, d / 2, w * 0.4, 12), h * 0.72, h * 0.94)] },
    ];
  }
  if (kind === 'charging_post') {
    const middle = d / 2;
    return [
      { color: 'dark', solids: [box(0, 0, w, d, 0, 60)] },
      { color: 'ceramic', solids: [prism(rounded(w * 0.8, d * 0.1, d * 0.9, 30, 40), 60, h)] },
      { color: 'dark', solids: [box(0, d * 0.88, w * 0.56, d * 0.06, h * 0.74, h * 0.93), upright(-w * 0.2, h * 0.55, w * 0.12, d * 0.85, d), upright(w * 0.2, h * 0.55, w * 0.12, d * 0.85, d)] },
      { color: 'lamp', solids: [prism(rounded(w * 0.82, middle - d * 0.41, middle + d * 0.41, 30, 40), h * 0.965, h * 0.985)] },
    ];
  }
  if (kind === 'wallbox') {
    return [
      { color: 'ceramic', solids: [box(0, 0, w, d * 0.7, 0, h)] },
      { color: 'dark', solids: [box(0, d * 0.7, w * 0.7, d * 0.1, h * 0.55, h * 0.9), upright(0, h * 0.28, w * 0.22, d * 0.7, d)] },
    ];
  }
  if (kind === 'mower_dock') {
    const mower = rounded(w * 0.8, d * 0.22, d, 60, w * 0.3);
    return [
      { color: 'dark', solids: [box(0, 0, w, d, 0, 25), box(0, 0, w * 0.35, d * 0.15, 25, h)] },
      { color: 'device', solids: [prism(mower, 60, h * 0.72, rounded(w * 0.66, d * 0.28, d * 0.94, 50, w * 0.25))] },
    ];
  }
  if (kind === 'cooktop') {
    const r = Math.min(w, d);
    const spots: [number, number, number][] = [[-0.25, 0.28, 0.13], [0.25, 0.28, 0.17], [-0.25, 0.72, 0.17], [0.25, 0.72, 0.13]];
    return [
      { color: 'dark', solids: [box(0, 0, w, d, 0, h)] },
      { color: 'metal', outside: true, solids: spots.map(([x, y, k]) => prism(disc(x * w, y * d, k * r), h, h + 2)) },
    ];
  }
  return null;
}
