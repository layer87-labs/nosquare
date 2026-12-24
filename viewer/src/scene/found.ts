// Cables and pipes that somebody came across. Only a part of each is known, and the drawing says so: broken lines
// where the height or the rest of the way is a matter of guessing, grey for what is said to be dead.
import type { Found, P3 } from '../contract.ts';

export interface Stroke {
  line: P3[];
  /** Drawn in pieces: a dead line, a height nobody measured, or the way on that nobody knows. */
  broken: boolean;
}

export interface Shape {
  strokes: Stroke[];
  /** Ends where the line goes on and nobody knows where. */
  open: P3[];
}

/** How far an open end is drawn on, mm. */
export const STUB = 350;

export function foundShape(f: Found): Shape {
  const dead = f.live === 'dead';
  // a height nobody measured is taken from a neighbour, else the middle of the wall, and only ever drawn broken
  const at = f.points.map((p, i): P3 => {
    if (p.height_known) return p.p;
    const near = f.points[i - 1]?.height_known ? f.points[i - 1] : f.points[i + 1]?.height_known ? f.points[i + 1] : null;
    return [p.p[0], p.p[1], near ? near.p[2] : (p.floor + p.top) / 2];
  });
  const strokes: Stroke[] = [];
  f.points.forEach((p, i) => {
    if (!p.height_known && p.top > p.floor) strokes.push({ line: [[p.p[0], p.p[1], p.floor], [p.p[0], p.p[1], p.top]], broken: true });
    const next = f.points[i + 1];
    const length = next ? Math.hypot(at[i + 1][0] - at[i][0], at[i + 1][1] - at[i][1], at[i + 1][2] - at[i][2]) : 0;
    if (next && length > 1) strokes.push({ line: [at[i], at[i + 1]], broken: dead || !p.joined || !p.height_known || !next.height_known });
  });
  const open: P3[] = [];
  const stub = (end: number, from: number, sign: number) => {
    const a = at[end];
    const b = at[from];
    let d: P3 = b && b !== a ? [a[0] - b[0], a[1] - b[1], a[2] - b[2]] : [0, 0, 0];
    const length = Math.hypot(...d);
    // a single place: on up or down, nothing else is known
    d = length > 1 ? [d[0] / length, d[1] / length, d[2] / length] : [0, 0, sign];
    const tip: P3 = [a[0] + d[0] * STUB, a[1] + d[1] * STUB, a[2] + d[2] * STUB];
    strokes.push({ line: [a, tip], broken: true });
    open.push(tip);
  };
  if (at.length && f.open_start) stub(0, Math.min(1, at.length - 1), -1);
  if (at.length && f.open_end) stub(at.length - 1, Math.max(at.length - 2, 0), 1);
  return { strokes, open };
}

/** Cuts a broken line into its pieces. */
export function pieces(line: P3[], on = 120, off = 90): P3[][] {
  const out: P3[][] = [];
  for (let i = 0; i + 1 < line.length; i++) {
    const [a, b] = [line[i], line[i + 1]];
    const length = Math.hypot(b[0] - a[0], b[1] - a[1], b[2] - a[2]);
    for (let s = 0; s < length; s += on + off) {
      const t = Math.min(s + on, length);
      const along = (v: number): P3 => [a[0] + ((b[0] - a[0]) * v) / length, a[1] + ((b[1] - a[1]) * v) / length, a[2] + ((b[2] - a[2]) * v) / length];
      out.push([along(s), along(t)]);
    }
  }
  return out;
}

export interface Looking {
  mode: 'solid' | 'xray' | 'wire';
  /** One storey is shown alone. */
  alone: boolean;
  cut: boolean;
  /** The room in focus, and the selected object. */
  room: string | null;
  sel: string | null;
}

/** A label floats above everything, so it is only shown where the line itself can be seen, or was asked for. */
export function labelled(f: Found, v: Looking): boolean {
  if (v.sel === f.id) return true;
  if (v.room) return f.points.some((p) => p.room === v.room);
  return v.mode !== 'solid' || v.alone || v.cut;
}
