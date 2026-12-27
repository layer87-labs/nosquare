import { Color } from 'three';
import type { Entity, Model } from '../model.ts';
import { covered } from '../ground.ts';
import { isShutOff } from '../disciplines.ts';
import { LIVE_FLOWS, LIVE_OPEN, type LiveState } from '../live.ts';
import { PropertyColors } from '../properties.ts';
import { type Around, initialState, type ViewState } from '../state.ts';
import { HIDDEN, type Part, type Style } from './batch.ts';

export type Theme = 'light' | 'dark';

/** Material colours per theme: light and dark. Muted on purpose, so that systems and the selection stand out. */
export const TOKENS: Record<string, [string, string]> = {
  facade: ['#efeeec', '#8f8f96'],
  wall: ['#f3f2f0', '#9a9aa2'],
  void: ['#e9d8a6', '#6b5b2e'],
  ceiling: ['#fafaf9', '#a1a1aa'],
  floor: ['#dcd8d0', '#6b6a6e'],
  wood: ['#dccbb2', '#8a7355'],
  tile: ['#cfd6d9', '#6d7980'],
  carpet: ['#c9c6cf', '#6a6873'],
  concrete: ['#c9c8c4', '#64646a'],
  brick: ['#c08d76', '#85604f'],
  roof: ['#b9806b', '#7a5043'],
  roof_red: ['#b0644c', '#7d4435'],
  roof_brown: ['#7d5a49', '#5a4034'],
  roof_anthracite: ['#5d6167', '#43464b'],
  roof_grey: ['#979ca1', '#6a6f75'],
  roof_green: ['#7a8f6c', '#53634a'],
  roof_white: ['#f1f1ee', '#a9a9ad'],
  slate: ['#666c76', '#4a4f57'],
  bitumen: ['#77797d', '#54565a'],
  trim_wood: ['#bd9568', '#80664a'],
  trim_metal: ['#a4abb2', '#6d747b'],
  trim_plaster: ['#f0eeea', '#97979d'],
  gravel: ['#c9c5bb', '#6f6c66'],
  terrain: ['#c3c8ab', '#66705a'],
  beyond: ['#e0e3d6', '#383c36'], // the ground, close to the background: it belongs to nothing
  sand: ['#e3d2a6', '#a8986f'],
  planting: ['#a9bd8f', '#5f7350'],
  solar: ['#33415a', '#2b3850'],
  under: ['#f0b429', '#f0b429'],
  counter_batten: ['#2dd4bf', '#2dd4bf'],
  batten: ['#fb7a3c', '#fb7a3c'],
  solar_frame: ['#a4abb4', '#7b838e'],
  shaded: ['#8a5a16', '#8a5a16'],
  shadeCross: ['#fff4dc', '#ffe3ae'],
  next_door: ['#c9c9cf', '#55555e'],
  metal: ['#aab0b7', '#767c85'],
  ceramic: ['#fbfbfa', '#d0d0d6'],
  dark: ['#3d4148', '#1d1f24'],
  device: ['#dfe1e4', '#8f939b'],
  stair: ['#dfcaa9', '#8d785b'],
  element: ['#d4d2cd', '#77777e'],
  frame: ['#ffffff', '#c4c4cc'],
  leaf: ['#e3d3bb', '#a08a6c'],
  shutter: ['#c3c6c9', '#8b8f96'],
  threshold: ['#d3cec4', '#625f60'],
  glass: ['#aecbd9', '#8fb9d6'],
  lamp: ['#fff3cf', '#d9cfae'],
  // of free objects, the same as in the pictures of the command line
  light_wood: ['#dec6a0', '#9c8359'],
  dark_wood: ['#6e4e36', '#4d3626'],
  white: ['#f4f4f2', '#c8c8ce'],
  light_grey: ['#d2d4d6', '#9a9ca2'],
  grey: ['#96999d', '#6c6f75'],
  dark_grey: ['#56595e', '#3a3c41'],
  black: ['#2a2b2e', '#161719'],
  fabric: ['#9e96a0', '#746d78'],
  dark_fabric: ['#525668', '#3b3e4c'],
  stone: ['#b2aca2', '#7b766e'],
  green: ['#6e9458', '#55733f'],
  // painted on the ground of a car park
  road_paint: ['#f1f1ee', '#c9c9c6'],
  road_green: ['#5c9a6d', '#3f7450'],
  road_blue: ['#4f7fb5', '#3a608c'],
  road_grey: ['#8f949a', '#4d5157'],
  lit: ['#ffc933', '#ffd257'],
  system: ['#71717a', '#a1a1aa'],
};
const ACCENT: [string, string] = ['#2563eb', '#60a5fa'];
const EDGE: [string, string] = ['#3f3f46', '#0b0b0d'];
const EDGE_CLEAR: [string, string] = ['#52525b', '#d4d4d8'];

export const PROVENANCE_COLORS: Record<string, string> = { survey: '#1f9e89', plan: '#e0a526', assumed: '#c2477f', undetermined: '#8b8b94' };
export const SIGMA_CLASSES: { max: number; color: string }[] = [
  { max: 5, color: '#1f9e89' },
  { max: 15, color: '#8cbf4d' },
  { max: 40, color: '#e9b32f' },
  { max: Infinity, color: '#d9603b' },
];
export const NO_SIGMA_COLOR = '#a1a1aa';

const cache = new Map<string, [number, number, number]>();
export function linear(hex: string): [number, number, number] {
  let c = cache.get(hex);
  if (!c) {
    const x = new Color(hex);
    cache.set(hex, (c = [x.r, x.g, x.b]));
  }
  return c;
}
/** Colour of a token. One of somebody's own, written "~#rrggbb", gets darker in the dark like the others. */
export function shown(token: string, theme: Theme): [number, number, number] {
  const known = TOKENS[token];
  if (known) return linear(known[theme === 'dark' ? 1 : 0]);
  if (!token.startsWith('~')) return linear(token);
  const own = linear(token.slice(1));
  return theme === 'dark' ? [own[0] * 0.45, own[1] * 0.45, own[2] * 0.45] : own;
}
export const accent = (theme: Theme) => ACCENT[theme === 'dark' ? 1 : 0];

const mix = (a: [number, number, number], b: [number, number, number], t: number): [number, number, number] => [
  a[0] + (b[0] - a[0]) * t, a[1] + (b[1] - a[1]) * t, a[2] + (b[2] - a[2]) * t,
];

export function qualityColor(e: Entity, by: 'provenance' | 'uncertainty'): string {
  if (!e.status.determined) return PROVENANCE_COLORS.undetermined;
  if (by === 'provenance') return PROVENANCE_COLORS[e.status.provenance] ?? NO_SIGMA_COLOR;
  if (e.sigma === null) return NO_SIGMA_COLOR;
  return SIGMA_CLASSES.find((c) => e.sigma! <= c.max)!.color;
}

/** A planned line or device that solid walls or the ground hide: all but what stands in the open. */
export const planHidden = (model: Model): boolean =>
  [...model.entities.values()].some((e) => e.status.state === 'planned' && (e.kind === 'segment' || (e.kind === 'node' && (!e.data.ground || covered(e.data)))));

/** Behind plaster, or below the lowest floor. */
function buried(e: Entity, lowest: number): boolean {
  if (e.kind !== 'node') return false;
  return e.data.ground ? covered(e.data) : e.data.hidden || e.data.position[2] < lowest;
}

export interface StyleInput {
  state: ViewState;
  model: Model;
  theme: Theme;
  /** Storey index to show alone, or null. */
  level: number | null;
  /** Objects of the traced run. */
  traced: Set<string>;
  hover: string | null;
  /** Walls between the camera and the focused room. */
  cutaway: Set<string>;
  /** What is in a wall or flat on it, by the wall. */
  fixed?: ReadonlyMap<string, string>;
  /** Objects hidden one by one. */
  hidden: Set<string>;
  lit: Set<string>;
  /** Windows whose shutter is shown closed. */
  shut?: ReadonlySet<string>;
  /** State set through the API: colour, open or closed. */
  overrides: Map<string, { color?: string; open?: boolean }>;
  /** What Home Assistant says, only in `nosquare view --live`. */
  live?: ReadonlyMap<string, LiveState>;
  /** Planned solar panels that lose much sun, as "field row,column". */
  shaded?: ReadonlySet<string>;
}

/** Shut-off valves stand out as soon as their system is shown. */
export const VALVE = '#e11d48';

const LAYER: Partial<Record<Part['role'], ViewState['hide'][number]>> = {
  wall: 'walls', slab: 'slabs', floor: 'slabs', roof: 'roofs', gutter: 'roofs', stair: 'stairs', element: 'elements', void: 'voids', frame: 'openings', 'leaf-open': 'openings', 'leaf-closed': 'openings', shutter: 'openings', curtain: 'openings',
};
const XRAY: Partial<Record<Part['role'], number>> = { wall: 0.1, slab: 0.05, floor: 0.16, ceiling: 0.03, roof: 0.07, gutter: 0.3, stair: 0.22, element: 0.4, void: 0.14, frame: 0.18, 'leaf-open': 0.16, 'leaf-closed': 0.16, shutter: 0.3, curtain: 0.2, glass: 0.08, ground: 0.16, beyond: 0.06, area: 0.18, barrier: 0.2, object: 0.12, trench: 0.3, footprint: 0.3 };
/** Edges of a wall in front of the focused room. */
const OUTLINE = 0.4;
/** With the ground see-through and the house solid. */
const CLEAR: Partial<Record<Part['role'], number>> = { ground: 0.22, beyond: 0.08, area: 0.26, barrier: 0.5, object: 0.4, trench: 0.3, footprint: 0.6 };

/** Colour of what lies below selected solar panels. */
export const UNDER = { rafters: 'under', counter: 'counter_batten', battens: 'batten' } as const;

/** Linear colour of a token or of a material (#rrggbb), null for anything else. */
export const tokenColor = (token: string, theme: Theme) => (TOKENS[token] ? linear(TOKENS[token][theme === 'dark' ? 1 : 0]) : token.startsWith('#') ? linear(token) : null);

/** Things have their patterns and trim: not where one looks through them, or where a colour says something else. */
export const looksNatural = (state: ViewState) => state.mode === 'solid' && state.color === 'natural' && state.structure !== 'only';
/** Everything that stands around the house is there: with the whole building as chosen, with the storey at ground level when somebody asks for it. */
export const gardenShown = (state: ViewState, model: Model, level: number | null): boolean =>
  !!model.geo.site && (level === null ? state.scope !== 'house' && !state.explode : state.garden && level === model.groundLevel && !state.room);
/** How what stands next door is drawn. Nobody asked: it is there for the panels it shades, and seen together with them. */
export function aroundShown(state: ViewState, model: Model, level: number | null): Around {
  if (state.explode || (level !== null && (level !== model.groundLevel || state.room !== null))) return 'off';
  if (state.around) return state.around;
  const panels = (model.geo.solar ?? []).some((f) => (state.states as string[]).includes(f.state));
  return panels && level === null && (state.scope !== 'house' || !model.geo.site) ? 'faint' : 'off';
}

/** The roof lies on everything: there is no ceiling to look at from above. */
export const underRoof = (state: ViewState, model: Model, level: number | null, hidden: ReadonlySet<string>): boolean =>
  state.cover && level === null && state.view !== 'top' && !state.hide.includes('roofs') && model.geo.roofs.some((r) => !hidden.has(r.id));

export function makeStyler(input: StyleInput): (part: Part) => Style {
  const { state, model, theme, level, traced, hover, cutaway, fixed, hidden, lit, shut, overrides, live, shaded } = input;
  const t = theme === 'dark' ? 1 : 0;
  const systems = new Set(state.systems);
  const states = new Set<string>(state.states);
  const usual = new Set<string>(initialState().states);
  const hide = new Set<string>(state.hide);
  const off = new Set(state.off);
  const bones = state.structure === 'only';
  const dressed = looksNatural(state);
  const walk = state.view === 'walk';
  const acc = linear(ACCENT[t]);
  const litRooms = new Set([...lit].flatMap((id) => model.entities.get(id)?.rooms ?? []));
  const showCover = state.cover && (walk || level === null) && state.view !== 'top';
  // Without the roof, whatever hides it, nothing hangs on it.
  const bare = hide.has('roofs') || (model.geo.roofs.length > 0 && model.geo.roofs.every((r) => hidden.has(r.id)));
  const selected = state.sel;
  const marked = new Set(state.mark);
  // The panels of one side of a roof: the others step back, the house stays as it is.
  const side = selected !== null && marked.has(selected) && state.mark.every((id) => model.entities.get(id)?.kind === 'solar');
  const apart = (state.room !== null && !walk) || hidden.size > 0 || bones;
  const cut = state.cutZ !== null || state.cutV !== null;
  const property = ['natural', 'provenance', 'uncertainty'].includes(state.color) ? null : new PropertyColors(model, state.color);
  const missing = level === null ? new Set(model.leftOut.map((id) => model.order.get(id)!)) : null;
  const lowest = Math.min(...model.geo.storeys.map((s) => s.elevation.value ?? 0));

  // Who looks into the ground without having chosen lines wants to see what is there.
  const dug = state.earth || state.mode !== 'solid';
  const everyLine = state.earth && !systems.size;

  const yard = gardenShown(state, model, level);
  const nextDoor = aroundShown(state, model, level);
  // From above, without the roof, the ceiling is only there for who asks for it.
  const lids = state.ceiling === 'whole' && !walk && !underRoof(state, model, level, hidden);

  const surfaces = new Map<string, boolean>();
  const isPaved = (by: NonNullable<Part['paved']>['by']) => {
    const known = surfaces.get(by.entity.id) ?? styleOf(by as Part).visible;
    surfaces.set(by.entity.id, known);
    return known;
  };

  const roofs = new Map<string, boolean>();
  const isSolid = (by: NonNullable<Part['flush']>['by'][number]) => {
    const key = `${by.entity.id} ${by.color}`;
    const known = roofs.get(key);
    if (known !== undefined) return known;
    const { visible, alpha, seeThrough } = styleOf(by as Part);
    roofs.set(key, visible && alpha === 1 && !seeThrough);
    return roofs.get(key)!;
  };

  return styleOf;
  function styleOf(part: Part): Style {
    const e = part.entity;
    const role = part.role;
    if (e.kind === 'around') {
      // Who picks it in a list sees it; it has no plot to be shown with where there is none.
      const asked = (selected === e.id || state.mark.includes(e.id)) && level === null && !state.explode && (yard || !model.geo.site);
      if (nextDoor === 'off' && !asked) return HIDDEN;
    } else if (part.outside ? (model.geo.site ? !yard : state.scope === 'house' || level !== null || state.explode) : state.scope === 'plot' && !walk) return HIDDEN;
    if (part.paved && (part.paved.ground === 'under') !== isPaved(part.paved.by)) return HIDDEN;
    if (part.flush && (part.flush.as === 'covered') !== part.flush.by.every(isSolid)) return HIDDEN;
    if (role === 'footprint' && (state.scope !== 'plot' || walk)) return HIDDEN;
    const member = traced.has(e.id);
    // The strip around a plot is no part of it: it takes no colour, and nobody chooses it.
    const isSelected = role !== 'footprint' && role !== 'beyond' && (selected === e.id || marked.has(e.id));
    if (hidden.has(e.id) && !isSelected) return HIDDEN;
    const inShade = part.panel !== undefined && !!shaded?.has(`${e.id} ${part.panel}`);
    if (part.cross && !inShade) return HIDDEN;
    if (part.below && (!isSelected || !(part.below === 'rafters' ? state.rafters : state.battens.includes(part.below)))) return HIDDEN;
    if (part.when === 'lid' && !(lids && (role === 'ceiling' || level !== null))) return HIDDEN;
    const beam = level !== null && state.ceiling !== 'off' && !!model.ceilingBeams.get(e.id)?.has(level);
    if (level !== null && !part.outside && !beam && !part.levels.includes(level)) return HIDDEN;
    // Walking on a storey that nobody knows the height of: a roof or a beam above has another zero.
    if (walk && level !== null && e.kind !== 'segment' && e.kind !== 'found' && !model.adrift(e)) return HIDDEN;
    if (missing?.size && ((part.lineLevels ?? (role === 'found' ? part.levels : [])).some((l) => missing.has(l)) || model.adrift(e))) return HIDDEN;
    if (e.kind === 'element' && !isSelected) {
      if (off.has(model.groupOf(e)) || (state.structure === 'none' && model.isStructure(e))) return HIDDEN;
    }
    if (level !== null && !walk && !bones && !isSelected && !beam && model.overhead.get(e.id)?.has(level)) return HIDDEN;
    // Slabs without their floor build-up have a body of their own.
    if (e.kind === 'slab' && part.when !== 'lid' && bones !== (part.when === 'bones')) return HIDDEN;
    if (part.look && (part.look === 'on') !== dressed) return HIDDEN;
    if (part.plan && (part.plan === 'with') !== states.has('planned')) return HIDDEN;
    if (part.when === 'apart' && !apart) return HIDDEN;
    const inFront = e.kind === 'wall' && state.room !== null && !walk && e.rooms.includes(state.room) && cutaway.has(e.id);
    if (part.when === 'front' && !(inFront && state.mode === 'solid')) return HIDDEN;
    if (part.when === 'cut' && !cut) return HIDDEN;
    if (part.when === 'whole' && cut) return HIDDEN;
    if (role === 'void' && !cut && state.mode === 'solid' && !isSelected) return HIDDEN;
    if (part.when === 'storey' && level === null && !state.explode) return HIDDEN;

    const drawn = role === 'gutter' && (member || isSelected || model.isPartOf(e, systems));
    const inSystem = drawn || role === 'node' || role === 'tube' || role === 'pattern' || role === 'heated' || role === 'coverage';
    const garden = part.outside && !inSystem && role !== 'found';
    // With the plan alone, the house stays as the place it is planned in; only its recorded lines and devices go.
    const context = states.has('planned') && !states.has('existing') && !inSystem && part.state !== 'removed';
    if (!states.has(part.state) && !context && !isSelected) return HIDDEN;
    if (role === 'trench' && !dug && selected !== e.id) return HIDDEN;
    if (bones && !inSystem && !isSelected && !model.isStructure(e)) return HIDDEN;
    if (inSystem) {
      // Who asks for the plan wants to see it, whether or not its system is switched on.
      const on = model.isPartOf(e, systems) || member || isSelected || (everyLine && part.outside) || part.state === 'planned';
      const visibleDevice = role === 'node' && !bones && !buried(e, lowest) && !hide.has('fixtures');
      if (!on && !visibleDevice) return HIDDEN;
    } else {
      const layer = role === 'glass' ? (e.kind === 'opening' ? 'openings' : e.kind === 'wall' ? 'walls' : e.kind === 'roof' ? 'roofs' : 'elements') : LAYER[role];
      if (layer && hide.has(layer)) return HIDDEN;
    }
    if (((role === 'ceiling' && !lids) || e.kind === 'roof' || e.kind === 'solar' || (e.kind === 'element' && e.data.on)) && !showCover) return HIDDEN;
    // A gutter goes with the roof it hangs on, and what sits on it too; who asks for the rain water sees all of it.
    if (part.roof && (part.roof === 'with') !== ((showCover && !bare) || member || isSelected || model.isPartOf(e, systems))) return HIDDEN;
    if (role === 'curtain' && !shut?.has(e.id)) return HIDDEN;
    if (role === 'leaf-open' || role === 'leaf-closed') {
      const open = overrides.get(e.id)?.open ?? !live?.size; // with live states only what is known to be open
      if (open !== (role === 'leaf-open')) return HIDDEN;
    }

    // Who looks at the beams of a ceiling learns what they are made of, or that nobody has said.
    const plain = state.ceiling !== 'off' && e.kind === 'element' && e.data.section !== undefined && typeof e.data.props['core.material'] !== 'string' ? 'element' : part.color;
    const own = part.layerColor && (member || isSelected || model.isPartOf(e, systems) || (everyLine && part.outside)) ? part.layerColor : plain;
    let color = shown(inShade ? (part.cross ? 'shadeCross' : 'shaded') : !dressed && part.bare ? part.bare : own, theme);
    let alpha = role === 'glass' || (own === 'glass' && (role === 'leaf-open' || role === 'leaf-closed')) ? 0.34 : role === 'void' ? 0.16 : role === 'heated' ? 0.14 : role === 'pattern' ? 0.6 : 1;
    let edge = linear(EDGE[t]);
    let edgeAlpha = role === 'floor' || role === 'ceiling' ? (part.eCount ? 0.6 : 0) : theme === 'dark' ? 0.75 : 0.5;
    let seeThrough = false;
    if (role === 'ground' || role === 'area') edgeAlpha *= 0.7;
    if (role === 'trench') alpha = 0.3;
    if (e.kind === 'around' && nextDoor !== 'solid') alpha = 0.35; // the house behind it stays to be seen
    if (role === 'coverage') {
      edge = color;
      edgeAlpha = 0.9;
    }

    const bucket = property?.of(e);
    if (property && role !== 'beyond') {
      color = linear(bucket?.color ?? (theme === 'dark' ? '#6b6b73' : '#ececea'));
      if (role === 'glass' && bucket) alpha = 0.6;
    } else if (state.color !== 'natural' && role !== 'glass' && role !== 'beyond') {
      const q = linear(qualityColor(e, state.color as 'provenance' | 'uncertainty'));
      color = mix(q, [1, 1, 1], theme === 'dark' ? 0 : 0.12);
    }
    if (part.cross) color = linear(TOKENS.shadeCross[t]); // it has to be seen on every colour
    const override = overrides.get(e.id);
    if (override?.color && role !== 'beyond') color = linear(override.color);
    const open = live?.get(e.id)?.open;
    if (open && (role === 'leaf-open' || (role === 'frame' && e.kind === 'opening'))) color = linear(LIVE_OPEN);
    else if (open !== undefined && role === 'node') color = linear(open ? LIVE_FLOWS : VALVE);
    if (lit.has(e.id)) color = linear(TOKENS.lit[t]);
    else if (e.kind === 'room' && litRooms.has(e.id) && state.color === 'natural') color = mix(color, linear('#ffd98a'), 0.55);

    // A planned line is told by its dashes; faint as well it would be lost. Of furniture, roofs and solar panels only the card says it.
    if (part.state === 'planned' && !model.isFurniture(e) && e.kind !== 'solar' && e.kind !== 'roof') alpha = Math.min(alpha, role === 'tube' ? 0.95 : 0.45);
    if (part.state === 'removed') {
      alpha = Math.min(alpha, 0.2);
      edge = linear('#dc2626');
    }
    if (part.state === 'under_construction' && state.color === 'natural') edge = linear('#b45309');

    if (state.mode === 'wire') {
      alpha = inSystem && (model.isPartOf(e, systems) || member) ? alpha : 0;
      edge = linear(EDGE_CLEAR[t]);
      edgeAlpha = inSystem ? 0.6 : 0.75;
      seeThrough = !inSystem;
    } else if (state.earth && state.mode === 'solid' && garden) {
      alpha = Math.min(alpha, CLEAR[role] ?? 0.3);
      edgeAlpha = Math.min(edgeAlpha, 0.35);
      seeThrough = role !== 'trench' || !!systems.size;
    } else if (state.mode === 'xray' && !inSystem) {
      alpha = Math.min(alpha, XRAY[role] ?? 0.12);
      edge = linear(EDGE_CLEAR[t]);
      edgeAlpha = e.kind === 'opening' ? 0.16 : 0.3;
      if (systems.size) {
        alpha *= 0.5;
        edgeAlpha *= e.kind === 'opening' ? 0.4 : 0.6;
      }
      seeThrough = true;
    }
    // With walls transparent only the chosen systems are of interest.
    if (role === 'node' && state.mode !== 'solid' && systems.size && !model.isPartOf(e, systems) && !member) {
      alpha = 0.12;
      edgeAlpha = 0.12;
      seeThrough = true;
    }

    // Everything outside the focused room steps back.
    if (state.room && !walk) {
      const related = e.rooms.includes(state.room);
      if (!related && !member && !isSelected) {
        alpha = Math.min(alpha, inSystem ? 0.12 : 0.05);
        edge = linear(EDGE_CLEAR[t]);
        edgeAlpha = Math.min(edgeAlpha, 0.07);
        seeThrough = true;
      } else if (e.kind === 'opening' && cutaway.has(e.data.wall) && !isSelected) {
        return HIDDEN; // frames in front of the room would read as furniture
      } else if (state.mode === 'solid' && cutaway.has(fixed?.get(e.id) ?? '') && !isSelected && !member && (!marked.size || side) && usual.has(part.state) && !lit.has(e.id) && !state.controls && !model.isPartOf(e, systems)) {
        return HIDDEN; // it would float; who asks for it gets it
      } else if (inFront && !isSelected) {
        alpha = Math.min(alpha, 0.04);
        edgeAlpha = part.when === 'front' ? OUTLINE : 0; // of the wall alone: the outline of a window around the sink looks like a cupboard
        edge = linear(EDGE_CLEAR[t]);
        seeThrough = true;
      }
    }
    // With one value chosen, only objects with it stay solid.
    if (property && state.value !== null && bucket?.id !== state.value && !isSelected) {
      alpha = Math.min(alpha, 0.08);
      edge = linear(EDGE_CLEAR[t]);
      edgeAlpha = Math.min(edgeAlpha, 0.12);
      seeThrough = true;
    }
    // The same when a list marks its objects.
    if (marked.size && !side && !isSelected && !member) {
      alpha = Math.min(alpha, 0.08);
      edge = linear(EDGE_CLEAR[t]);
      edgeAlpha = Math.min(edgeAlpha, 0.18);
      seeThrough = true;
    }
    if (side && e.kind === 'solar' && !isSelected) {
      alpha = Math.min(alpha, 0.22);
      edgeAlpha = Math.min(edgeAlpha, 0.3);
      seeThrough = true;
    }
    // While a run is traced, other systems step back.
    if (traced.size && inSystem && !member && !isSelected) {
      alpha = Math.min(alpha, 0.14);
      edgeAlpha = Math.min(edgeAlpha, 0.15);
    }

    const valve = role === 'node' && model.isPartOf(e, systems) && isShutOff(model, e.type);
    if (valve) {
      color = linear(open ? LIVE_FLOWS : VALVE);
      alpha = 1;
    }

    if (part.below) return { visible: true, color: linear(TOKENS[UNDER[part.below]][t]), alpha: 1, edge: linear(TOKENS[UNDER[part.below]][t]), edgeAlpha: 0, highlight: false, seeThrough: true };
    const highlight = (isSelected && !(inFront && state.mode === 'solid')) || member || valve;
    if (isSelected && inFront && state.mode === 'solid') { // a wall in front stays one that can be looked through
      color = acc;
      alpha = 0.14;
      edge = acc;
      edgeAlpha = part.when === 'front' ? 0.95 : 0;
      seeThrough = true;
    } else if (isSelected) {
      const strong = role === 'ground' ? 0.12 : role === 'floor' || role === 'area' || role === 'ceiling' ? 0.35 : role === 'glass' ? 0.5 : 0.62;
      if (state.room !== e.id) color = mix(color, acc, strong);
      edge = acc;
      edgeAlpha = Math.max(edgeAlpha, 0.95);
      if (state.mode !== 'wire' || inSystem) alpha = Math.max(alpha, role === 'glass' ? 0.45 : role === 'heated' ? 0.3 : 0.55);
      seeThrough = false;
    } else if (role === 'beyond') {
      // stays as it is
    } else if (hover === e.id && role !== 'footprint' && !seeThrough) {
      color = mix(color, acc, 0.22);
    } else if (hover === e.id && role !== 'footprint') {
      color = mix(color, acc, 0.5);
      alpha = Math.max(alpha, 0.22);
    }
    return { visible: true, color, alpha, edge, edgeAlpha, highlight: highlight && role !== 'ground' && role !== 'area' && role !== 'floor' && role !== 'ceiling' && role !== 'glass', seeThrough };
  };
}
