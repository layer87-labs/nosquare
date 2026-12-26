import type { BuildState } from './contract.ts';
import { disciplineGroups } from './disciplines.ts';
import type { Model } from './model.ts';
import { PropertyColors, propertyKeys } from './properties.ts';

export type Mode = 'solid' | 'xray' | 'wire';
export type View = 'orbit' | 'top' | 'walk';
/** Also the key of a property, e.g. core.glazing. */
export type ColorBy = 'natural' | 'provenance' | 'uncertainty' | (string & {});
export const PARTS = ['walls', 'openings', 'slabs', 'roofs', 'stairs', 'elements', 'voids', 'fixtures'] as const;
export type PartLayer = (typeof PARTS)[number];

/** What of a building with a plot is shown. */
export type Scope = 'house' | 'all' | 'plot';
/** The ceiling of a storey or a room that is looked at from above: not there, its beams alone, or all of it with the slab on it. */
export type Ceiling = 'off' | 'beams' | 'whole';
/** What stands next door. */
export type Around = 'off' | 'faint' | 'solid';
export type PlanShown = 'existing' | 'both' | 'planned';
export type Structure = 'all' | 'none' | 'only';

/** Counter battens and battens of a roof. */
export const LATHS = ['counter', 'battens'] as const;
export type Lath = (typeof LATHS)[number];

export interface ViewState {
  storey: string | null;
  explode: boolean;
  room: string | null;
  sel: string | null;
  /** Ids of objects that stand out together, e.g. those a line of a list counts. */
  mark: string[];
  mode: Mode;
  scope: Scope;
  /** The storey at ground level is shown together with what lies around it. */
  garden: boolean;
  /** null: faint together with solar panels, which it shades, else not there. */
  around: Around | null;
  /** The ground is see-through, so that lines below it show. */
  earth: boolean;
  view: View;
  /** The walls between the camera and the focused room stay solid. */
  front: boolean;
  /** The roof, and the ceilings below it. */
  cover: boolean;
  ceiling: Ceiling;
  hide: PartLayer[];
  /** Groups of elements that are switched off, by the names of the type registry. */
  off: string[];
  /** Everything, everything but the load-bearing members, or only what carries the building. */
  structure: Structure;
  /** Ids of the systems whose runs are shown. */
  systems: string[];
  color: ColorBy;
  /** With the colours of a property: only objects with this value stand out. */
  value: string | null;
  /** Horizontal cut in mm above the floor of the visible storey (or the datum), null = off. */
  cutZ: number | null;
  /** Vertical cut: axis and position in mm; `flip` keeps the other side. */
  cutV: { axis: 'x' | 'y'; at: number; flip: boolean } | null;
  dims: boolean;
  labels: boolean;
  /** Room sizes of the shell, without plaster and floor build-up. */
  raw: boolean;
  controls: boolean;
  /** The rafters below selected solar panels are shown. */
  rafters: boolean;
  /** Which of them are shown below selected solar panels. */
  battens: Lath[];
  states: BuildState[];
  /** Camera position and target in mm, only when it differs from the automatic view. */
  cam: number[] | null;
}

export const initialState = (): ViewState => ({
  storey: null,
  explode: false,
  room: null,
  sel: null,
  mark: [],
  mode: 'solid',
  scope: 'all',
  garden: false,
  around: null,
  earth: false,
  view: 'orbit',
  front: false,
  cover: true,
  ceiling: 'off',
  hide: [],
  off: [],
  structure: 'all',
  systems: [],
  color: 'natural',
  value: null,
  cutZ: null,
  cutV: null,
  dims: false,
  labels: true,
  raw: false,
  controls: false,
  rafters: true,
  battens: [],
  states: ['existing', 'under_construction'],
  cam: null,
});

const pick = <T extends string>(value: string | null, allowed: readonly T[], fallback: T): T =>
  allowed.includes(value as T) ? (value as T) : fallback;

/** What of house and plot is seen: a storey at ground level has its own answer. */
export const scopeShown = (s: ViewState, model: Model): Scope =>
  s.storey !== null && !s.room && model.order.get(s.storey) === model.groundLevel ? (s.garden ? 'all' : 'house') : s.scope;

export const planShown = (s: ViewState): PlanShown => (!s.states.includes('planned') ? 'existing' : s.states.includes('existing') ? 'both' : 'planned');

/** A building opens without what stands next door, also when it has solar panels that are there. */
const startsWithout = (model: Model) => !!model.geo.around?.length && (model.geo.solar ?? []).some((f) => initialState().states.includes(f.state));

/** View as URL parameters; only what differs from the default is written. Readable on purpose. */
export function encodeState(s: ViewState, model: Model): string {
  const q: string[] = [];
  const put = (key: string, value: string) => q.push(`${key}=${encodeURIComponent(value).replace(/%3A/g, ':').replace(/%2C/g, ',')}`);
  if (s.storey) put('storey', s.storey);
  if (s.explode) put('explode', '1');
  if (s.room) put('room', s.room);
  if (s.sel) put('sel', s.sel);
  if (s.mark.length) put('mark', s.mark.join(','));
  // Whole disciplines are named as such: group=water opens the see-through view of all water lines.
  const chosen = new Set(s.systems);
  const groups = [...disciplineGroups(model)].filter(([, ids]) => ids.every((id) => chosen.has(id)));
  if (groups.length) put('group', groups.map(([d]) => d).join(','));
  if (s.mode !== (groups.length ? 'xray' : 'solid')) put('mode', s.mode);
  if (s.scope !== 'all') put('scope', s.scope);
  if (s.garden && s.storey) put('garden', '1');
  if (s.around) put('around', s.around);
  if (s.earth) put('ground', 'clear');
  if (s.view !== 'orbit') put('view', s.view);
  if (s.front) put('front', 'solid');
  if (!s.cover) put('cover', '0');
  if (s.ceiling !== 'off') put('ceiling', s.ceiling);
  if (s.hide.length) put('hide', s.hide.join(','));
  if (s.off.length) put('off', s.off.join(','));
  if (s.structure !== 'all') put('structure', s.structure);
  for (const [, ids] of groups) for (const id of ids) chosen.delete(id);
  if (chosen.size) {
    const on = chosen;
    const names: string[] = [];
    for (const type of new Set(model.geo.systems.map((x) => x.type))) {
      const ids = model.geo.systems.filter((x) => x.type === type).map((x) => x.id);
      if (ids.every((id) => on.has(id))) names.push(type);
      else names.push(...ids.filter((id) => on.has(id)));
    }
    put('layers', names.join(','));
  }
  if (s.color !== 'natural') put('color', s.color);
  if (s.value !== null) put('value', s.value);
  if (s.cutZ !== null) put('cutz', String(Math.round(s.cutZ)));
  if (s.cutV) put('cutv', `${s.cutV.axis},${Math.round(s.cutV.at)}${s.cutV.flip ? ',flip' : ''}`);
  if (s.dims) put('dims', '1');
  if (!s.labels) put('labels', '0');
  if (s.raw) put('sizes', 'raw');
  if (s.controls) put('controls', '1');
  if (s.states.join() !== initialState().states.join()) put('states', s.states.join(','));
  if (!s.rafters) put('rafters', '0');
  if (s.battens.length) put('battens', s.battens.join(','));
  if (s.cam) put('cam', s.cam.map((v) => Math.round(v)).join(','));
  const only = model.onlyRoom;
  if (!only) return s.around === 'off' && q.length === 1 && startsWithout(model) ? '' : q.join('&');
  // Without a view the only room opens; who has left it says so.
  if (!q.length) put('room', 'none');
  return s.room === only.id && q.length === (s.storey ? 2 : 1) ? '' : q.join('&');
}

/**
 * Reads a view from URL parameters. Ids that do not exist in the building are dropped, not reported. Without any, a
 * building with a single room opens with a look into it.
 */
export function decodeState(text: string, model: Model): ViewState {
  const q = new URLSearchParams(text.replace(/^[#?]/, ''));
  const s = initialState();
  if (![...q].length && model.onlyRoom) return { ...s, room: model.onlyRoom.id, storey: model.onlyRoom.storey };
  if (![...q].length && startsWithout(model)) return { ...s, around: 'off' };
  const list = (key: string) => (q.get(key) ?? '').split(',').filter(Boolean);
  const storey = q.get('storey');
  if (storey && model.order.has(storey)) s.storey = storey;
  s.explode = q.get('explode') === '1';
  const room = q.get('room');
  if (room && model.entities.get(room)?.kind === 'room') s.room = room;
  const sel = q.get('sel');
  if (sel && model.entities.has(sel)) s.sel = sel;
  s.mark = list('mark').filter((id) => model.entities.has(id));
  if (model.geo.site) {
    s.scope = pick(q.get('scope'), ['house', 'all', 'plot'], 'all');
    s.earth = q.get('ground') === 'clear';
    s.garden = q.get('garden') === '1' && s.storey !== null && model.order.get(s.storey) === model.groundLevel;
  }
  s.around = pick<Around | ''>(q.get('around'), model.geo.around?.length ? ['off', 'faint', 'solid'] : [], '') || null;
  s.view = pick(q.get('view'), ['orbit', 'top', 'walk'], 'orbit');
  s.front = q.get('front') === 'solid';
  s.cover = q.get('cover') !== '0';
  s.ceiling = pick(q.get('ceiling'), ['beams', 'whole'], 'off');
  s.hide = list('hide').filter((x): x is PartLayer => (PARTS as readonly string[]).includes(x));
  s.off = list('off').filter((g) => model.groups.includes(g));
  s.structure = pick(q.get('structure'), ['all', 'none', 'only'], 'all');
  const layers = new Set(list('layers'));
  s.systems = model.geo.systems.filter((x) => layers.has(x.id) || layers.has(x.type) || layers.has(x.type.split(':')[0])).map((x) => x.id);
  const wanted = new Set(list('group'));
  const groups = [...disciplineGroups(model)].filter(([d]) => wanted.has(d));
  const all = new Set([...s.systems, ...groups.flatMap(([, ids]) => ids)]);
  s.systems = model.geo.systems.filter((x) => all.has(x.id)).map((x) => x.id);
  s.mode = pick(q.get('mode'), ['solid', 'xray', 'wire'], groups.length ? 'xray' : 'solid');
  const properties = propertyKeys(model);
  s.color = pick<string>(q.get('color'), ['natural', 'provenance', 'uncertainty', ...properties], 'natural');
  const value = q.get('value');
  if (value !== null && properties.includes(s.color) && new PropertyColors(model, s.color).buckets.some((b) => b.id === value)) s.value = value;
  const z = Number(q.get('cutz'));
  if (q.get('cutz') && Number.isFinite(z)) s.cutZ = z;
  const [axis, at, flip] = list('cutv');
  if ((axis === 'x' || axis === 'y') && Number.isFinite(Number(at))) s.cutV = { axis, at: Number(at), flip: flip === 'flip' };
  s.dims = q.get('dims') === '1';
  s.labels = q.get('labels') !== '0';
  s.raw = q.get('sizes') === 'raw';
  s.controls = q.get('controls') === '1';
  s.rafters = q.get('rafters') !== '0';
  s.battens = LATHS.filter((x) => list('battens').includes(x));
  const states = list('states').filter((x): x is BuildState => ['existing', 'planned', 'under_construction', 'removed'].includes(x));
  if (states.length) s.states = states;
  const cam = list('cam').map(Number);
  if (cam.length === 6 && cam.every(Number.isFinite)) s.cam = cam;
  return s;
}
