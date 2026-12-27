import type { IUniform } from 'three';
import { LOOK_UNIT } from './batch.ts';

/** Tiles, slates, seams and boards on the faces that name one: lighter and darker, never another shape. Numbers as in roofs.ts. */
export function drawPatterns(shader: { uniforms: Record<string, IUniform>; vertexShader: string; fragmentShader: string }, on: IUniform<number>) {
  shader.uniforms.uPatterned = on;
  shader.vertexShader = shader.vertexShader
    .replace('#include <common>', '#include <common>\nattribute vec4 look;\nvarying vec2 vLook;\nflat varying float vPattern;')
    .replace('#include <begin_vertex>', `#include <begin_vertex>\nvLook = look.xy * ${LOOK_UNIT}.0;\nvPattern = look.z;`);
  shader.fragmentShader = shader.fragmentShader
    .replace('#include <common>', `#include <common>
uniform float uPatterned;
varying vec2 vLook;
flat varying float vPattern;
float grain(vec2 p) { return fract(sin(dot(mod(p, 97.0), vec2(127.1, 311.7))) * 43758.5); }
// a line of a width at whole numbers of x, as wide as a pixel at least
float lines(float x, float wide, float pixel) { float d = abs(fract(x + 0.5) - 0.5); return 1.0 - smoothstep(wide, wide + pixel, d); }
float pattern(float kind, vec2 at, vec2 pixel) {
  // size of what repeats, in mm
  vec2 size = kind < 1.5 ? vec2(300.0, 340.0) : kind < 2.5 ? vec2(300.0, 200.0) : kind < 3.5 ? vec2(500.0, 1e6) : kind < 4.5 ? vec2(1e6, 1000.0) : kind < 6.5 ? vec2(60.0) : vec2(1e6, 120.0);
  vec2 q = at / size;
  vec2 w = pixel / size;
  float fade = 1.0 - smoothstep(0.18, 0.6, max(w.x, w.y));
  if (fade <= 0.0) return 0.94;
  float k = 1.0;
  if (kind < 1.5) {
    vec2 f = fract(q);
    k = (0.82 + 0.13 * (1.0 + sin(q.x * 6.2832))) * (1.0 - 0.42 * (1.0 - smoothstep(0.0, 0.14 + w.y, f.y))) * (0.95 + 0.1 * grain(floor(q)));
  } else if (kind < 2.5) {
    q.x += 0.5 * mod(floor(q.y), 2.0);
    k = (1.0 - 0.3 * (1.0 - smoothstep(0.0, 0.1 + w.y, fract(q.y)))) * (1.0 - 0.22 * lines(q.x, 0.012, w.x)) * (0.9 + 0.16 * grain(floor(q)));
  } else if (kind < 3.5) k = 1.0 - 0.3 * lines(q.x, 0.012, w.x);
  else if (kind < 4.5) k = 1.0 - 0.16 * lines(q.y, 0.008, w.y);
  else if (kind < 6.5) k = 0.88 + 0.2 * grain(floor(q));
  else k = (1.0 - 0.34 * lines(q.y, 0.03, w.y)) * (0.97 + 0.05 * grain(vec2(floor(q.y), 3.0)));
  return mix(0.94, k, fade);
}`)
    .replace('#include <color_fragment>', `#include <color_fragment>
{ vec2 pixel = fwidth(vLook); if (vPattern > 0.5 && uPatterned > 0.5) diffuseColor.rgb *= pattern(floor(vPattern + 0.5), vLook, pixel); }`);
}
