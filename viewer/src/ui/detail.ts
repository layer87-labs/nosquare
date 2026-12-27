import type { BuildingElement, Ground, Layer, Opening, P3, Provenance, Quantity, Roof, Segment, Shutter, SolarField, Steps, Sunshine } from '../contract.ts';
import { contentsOfWall, disciplineOf, isShutOff, shutOffValves } from '../disciplines.ts';
import { AROUND, around, type Buried, bankHeights, closest, depthRange, enteredSizes, onSite, passing } from '../ground.ts';
import { cutEaves } from '../eaves.ts';
import { dict, type Lang } from '../i18n.ts';
import { type LiveState, liveRows } from '../live.ts';
import { type Entity, isOutside, type Model, nodeOf, type Trace } from '../model.ts';
import { overview, type PanelSide, sideTexts } from '../panels.ts';
import { isInternal, propertyName, propertyText, propsOf } from '../properties.ts';
import { type Batten, battensUnder } from '../battens.ts';
import { linesOf, raftersUnder, spacing, weakest } from '../rafters.ts';
import { flat, glazed, lookFacts, rafterDepth } from '../rooflook.ts';
import { panelGap, slabMaterial } from '../scene/parts.ts';
import { PROVENANCE_COLORS, TOKENS, UNDER } from '../scene/styles.ts';
import { shareOf, unsure } from '../shade.ts';
import type { Lath } from '../state.ts';
import type { Format } from '../units.ts';
import { gutterFall, RAIN_PIPE, GUTTER, waterWay } from '../water.ts';
import { h, icon } from './dom.ts';
import { lineName } from './lines.ts';

export interface DetailActions {
  select(id: string): void;
  focus(room: string | null): void;
  zoom(id: string): void;
  hide(id: string): void;
  close(): void;
  toggle(id: string): void;
  /** Opens or closes the shutter of a window. */
  shutter(id: string): void;
  /** Shows the whole building see-through, so that the run can be followed through all storeys. */
  showRun(): void;
  /** Highlights lines and boxes through everything in front of them. */
  show(ids: string[]): void;
  setTrace(scope: 'run' | 'path'): void;
  /** Shows counter battens or battens below solar panels, or hides them. */
  batten(kind: Lath): void;
  /** Shows the rafters below solar panels, or hides them. */
  rafters(): void;
  /** Shows the solar panels of one side of a roof alone, or all again. */
  side(ids: string[]): void;
  /** Colours the building by a property. */
  colorBy(key: string): void;
}
export interface DetailContext {
  model: Model;
  format: Format;
  lang: Lang;
  room: string | null;
  /** The storey shown alone, if any. */
  storey: string | null;
  trace: Trace | null;
  scope: 'run' | 'path';
  /** Where the object was clicked, mm. */
  spot: P3 | null;
  lit: Set<string>;
  shut: Set<string>;
  /** What Home Assistant says about the object; lamps are then only shown, not switched. */
  live: { now: LiveState | undefined } | null;
  /** Shade on planned solar panels: the answer, or why there is none. */
  sun: Sunshine | 'waiting' | 'failed' | null;
  /** Where the drawing of the walls of a room is; its id is added. */
  walls: string | null;
  /** Where the page with the layers of a roof is; the id of the roof is added. */
  roof: string | null;
  /** Where the drawing of a field of solar panels is; its id is added. */
  panels: string | null;
  /** Whether what is planned is shown. */
  planned: boolean;
  /** Whether the rafters below solar panels are shown. */
  rafters: boolean;
  /** Which battens are shown below solar panels. */
  battens: Lath[];
  mark: string[];
  actions: DetailActions;
}

/** Devices named on the way of the water, each direction. */
const WAY = 8;
const PROP_HIDDEN = new Set(['core.size', 'core.sashes', 'core.simple_roof']);
const SOURCE_COLORS: Record<string, string> = { survey: PROVENANCE_COLORS.survey, lidar: PROVENANCE_COLORS.survey, plan: PROVENANCE_COLORS.plan, photo: PROVENANCE_COLORS.plan, statement: PROVENANCE_COLORS.plan, assumption: PROVENANCE_COLORS.assumed };

/** Beams, joists and members: their size begins with the length, which comes from points and not from what was entered. */
const lengthwise = (d: BuildingElement) => !!(d.axis || d.section || d.spacing);

/** Whether the source of an object is only about its place, not about its size: about all of it, or about the floor plan. */
function aboutPlace(e: Entity): 'all' | 'plan' | null {
  if (e.kind === 'object') return 'all';
  if (e.kind === 'node') return e.data.surface ? null : 'all';
  if (e.kind !== 'element' || e.type === 'core:ceiling_void') return null; // there it covers the height too
  return lengthwise(e.data) && !e.data.section ? 'plan' : 'all'; // the file does not say who measured how high a beam lies
}

export function detailPanel(e: Entity, c: DetailContext): HTMLElement {
  const { model, format, lang, actions } = c;
  const t = dict[lang];
  const f = t.f;
  const rows: HTMLElement[] = [];
  const row = (name: string, value: string | Node | null, q?: Quantity | null) => {
    if (value === null || value === '') return;
    const dot = q ? h('span', { class: 'dot', style: `background:${PROVENANCE_COLORS[q.determined ? q.provenance : 'undetermined']}`, title: q.determined ? t.prov[q.provenance] : t.undetermined }) : null;
    rows.push(h('div', { class: 'row' }, h('dt', {}, name), h('dd', {}, value, dot)));
  };
  const len = (name: string, q: Quantity | null) => q && q.value !== null && row(name, format.quantity(q), q);
  const link = (id: string, text = model.label(id, lang)) => h('button', { class: 'link', onclick: () => actions.select(id) }, text);
  const sections: (HTMLElement | null)[] = [];
  const section = (title: string, ...body: (Node | string | null)[]) => sections.push(h('section', {}, h('h3', {}, title), ...body));
  const list = (ids: string[]) =>
    h('ul', { class: 'items' }, ...ids.map((id) => h('li', {}, h('button', { class: 'item', onclick: () => actions.select(id) }, h('span', { class: 'swatch', style: `background:${swatch(model, id)}` }), h('span', { class: 'grow' }, model.label(id, lang)), h('small', {}, extra(id))))));
  const lengthOf = (g: Segment) => (model.lengthKnown(g) ? format.length(g.length) : t.notKnown);
  const extra = (id: string) => {
    const x = model.entities.get(id);
    return x?.kind === 'segment' ? lengthOf(x.data) : '';
  };
  const layers = (items: Layer[]) =>
    h('ol', { class: 'strata' }, ...items.map((l) => h('li', { class: l.state === 'planned' ? 'planned' : '' },
      h('span', { class: 'grow' }, `${t.functions[l.function] ?? l.function}`, h('small', {}, model.materialName(l.material, lang) + (l.state && l.state !== 'existing' ? ` · ${t.states[l.state] ?? l.state}` : '') + (l.drop?.value ? ` · ${t.dropBy} ${format.length(l.drop.value)}` : ''))),
      h('span', { class: 'num' }, l.thickness.value === null ? '–' : format.length(l.thickness.value), l.remainder ? h('small', {}, t.remainder) : null))));

  /** What a roof is covered and clad with, or that nobody has said and it is drawn as is usual. */
  const roofLook = (r: Roof) => {
    if (glazed(r)) return;
    const { covering, color, trim, differ, instead } = lookFacts(r);
    const l = t.roofLook;
    const usual = (label: string) => row(label, h('span', { class: 'muted' }, flat(r) ? l.usualFlat : l.usual));
    if (covering) row(l.covering, covering.map((m) => model.materialName(m, lang)).join(', '));
    else usual(l.covering);
    const colorName = (c: string) => (c.startsWith('#') ? c : (l.colors[c] ?? c));
    if (color) row(l.color, colorName(color));
    const depth = () => {
      if (!flat(r) && r.planes.some((p) => p.thickness.value && rafterDepth(model, r, p, c.planned) === null)) rows.at(-1)!.append(h('dd', { class: 'below muted' }, l.depth));
    };
    if (!trim && !differ) {
      usual(l.trim);
      return depth();
    }
    const said = [trim?.front && l.front[trim.front], trim?.below && l.below[trim.below], trim?.material && trim.material !== trim.front && `${l.underside} ${l.front[trim.material]}`, trim?.color && colorName(trim.color)];
    row(l.trim, [...said, differ && (differ > 1 ? l.differ.replace('{n}', String(differ)) : l.differsOne)].filter(Boolean).join(', '));
    for (const why of instead) rows.at(-1)!.append(h('dd', { class: 'below muted' }, l.instead[why]));
    depth();
  };
  /** The layers of a roof from outside to inside, once for all of its sides that have the same. */
  const roofLayers = (planes: Roof['planes']) => {
    const alike = new Map<string, Roof['planes']>();
    if (planes.every((p) => !p.layers?.length)) return;
    for (const p of planes) {
      const key = JSON.stringify([p.layers, p.thickness]);
      alike.set(key, [...(alike.get(key) ?? []), p]);
    }
    for (const sides of alike.values()) {
      const { layers: found = [], thickness } = sides[0];
      const known = thickness.determined && thickness.value !== null;
      const mm = (value: number) => `${format.number(value, value % 1 ? 1 : 0)} mm`; // a sheet of 12.5 mm is not to become 0.013 m
      const ribs = (l: Layer) => l.function === 'rafters' || l.function === 'battens' || l.function === 'counter_battens';
      section(sides.length === planes.length ? t.layersOf : `${t.layersOf} · ${sides.map((p) => p.id).join(', ')}`,
        h('p', { class: 'muted' }, found.length ? t.fromOutside : t.noLayers),
        found.length ? h('ol', { class: 'strata' }, ...found.toReversed().map((l) => h('li', { class: l.state === 'planned' ? 'planned' : '' },
          h('span', { class: 'grow' }, t.functions[l.function] ?? l.function, h('small', {}, model.materialName(l.material, lang) + (ribs(l) ? `, ${t.between} ${l.between ? model.materialName(l.between, lang) : t.notKnown}` : ''))),
          h('span', { class: 'num' }, l.thickness.value === null ? t.notKnown : mm(l.thickness.value),
            l.remainder ? h('small', {}, t.remainder) : l.thickness.value !== null && l.source ? h('small', {}, t.sources[l.source] ?? l.source) : null)))) : null,
        h('dl', {}, h('div', { class: 'row' }, h('dt', {}, f.thickness), h('dd', {}, known ? mm(thickness.value!) + (thickness.sigma ? ` ± ${mm(thickness.sigma)}` : '') : t.notKnown,
          h('span', { class: 'dot', style: `background:${PROVENANCE_COLORS[known ? thickness.provenance : 'undetermined']}`, title: known ? t.prov[thickness.provenance] : t.undetermined })))));
    }
  };

  const shutter = (s: Shutter | undefined) => {
    if (!s) return;
    const known = Object.entries(s.measures).map(([key, q]) => h('div', { class: 'row' }, h('dt', {}, t.shutter.measures[key] ?? key),
      h('dd', {}, format.quantity(q), h('span', { class: 'dot', style: `background:${PROVENANCE_COLORS[q.provenance]}`, title: t.prov[q.provenance] })), q.provenance === 'assumed' ? h('dd', { class: 'below muted' }, t.oneAssumed) : null));
    const said = [s.state === 'planned' ? t.shutter.planned : '', s.assumed?.length ? `${t.shutter.assumed} ${s.assumed.map((x) => t.shutter.guess[x] ?? x).join(', ')}.` : '', s.curtain && s.kind !== 'hinged' && s.kind !== 'sliding' && !(s.measures.shutter_box_height && s.measures.shutter_box_depth) ? t.shutter.noBox : ''].filter(Boolean);
    section(t.shutter.title, h('dl', {}, ...known), h('p', { class: 'muted' }, said.join(' ')));
  };

  /** Sizes with the weakest source among them. Only for numbers that the source covers, all of them. */
  const size = (d: number[], labels: string[], source?: Provenance) => {
    row(labels.join(' × '), format.lengths(d), source ? { value: null, sigma: null, provenance: source, determined: true } : null);
    if (source === 'assumed') rows.at(-1)!.append(h('dd', { class: 'below muted' }, d.length > 1 ? t.sizeAssumed : t.oneAssumed));
  };

  /** The pane of a door. That there is glass does not say how much of it. */
  const doorGlass = (d: Opening) => {
    const w = t.doorGlass;
    const kind = d.props['core.glazing'];
    const some = d.type === 'core:door' && d.props['core.door_glass'] === undefined && typeof kind === 'string' && kind !== 'none';
    if (!d.glass && !some) return;
    len(w.width, d.glass?.width ?? null);
    len(w.height, d.glass?.height ?? null);
    len(w.sill, d.glass?.sill ?? null);
    if (d.glass?.panes) {
      if (d.glass.kind === 'part') section(w.title, h('p', { class: 'muted' }, w.middle));
    } else section(w.title, h('p', { class: 'warn' }, d.glass && (d.glass.kind === 'full' || (d.glass.width && d.glass.height && d.glass.sill)) ? w.misfit : w.unknown));
  };

  /** What was made from a template and is part of the house: its steps, and which measures of the drawing are only usual ones. */
  const isFixed = model.groupOf(e) === 'fixed';
  const isThin = isFixed && model.geo.types[e.type]?.group === 'fixed'; // a partition or a screen: its width is the thickness
  const builtIn = (d: { type: string; assumed?: string[]; steps?: Steps }, inside: boolean) => {
    const { steps, assumed } = d;
    if (steps) {
      const guess = (...names: string[]) => (names.some((n) => assumed?.includes(n)) ? '~ ' : '');
      row(f.risers, guess('risers') + String(steps.risers));
      row(f.rise, guess('risers', 'height') + format.length(steps.rise));
      if (steps.going !== undefined) row(f.going, guess('risers', 'depth', 'landing') + format.length(steps.going));
      row(t.landing, guess('landing') + format.length(steps.landing));
      if (steps.clear_height !== undefined) row(t.landingHeight, guess('height') + format.length(steps.clear_height));
    }
    const names: Record<string, string> = isThin ? { width: 'thickness', depth: 'length' } : {};
    if (assumed?.length) section(t.notEntered, h('p', { class: 'warn' }, `${[...new Set(assumed.map((name) => t.measures[names[name] ?? name] ?? t.otherMeasures))].join(', ')}. ${t.usualValue}`));
    if (isFixed) section(f.area, h('p', { class: 'muted' }, t.fixedNote));
    if (d.type === 'core:terrace_roof') section(t.solar.about, h('p', { class: 'muted' }, t.terraceRoofNote));
    if (steps && inside) section(f.area, h('p', { class: 'muted' }, t.stepsNote));
  };

  /** A depth that nobody saw on site has a ~. */
  const number = (depth: number, sigma: number | null | undefined, source: Provenance | null | undefined) => `${onSite(source) ? '' : '~ '}${format.number(depth / 1000, 2)} m${sigma ? ` ± ${format.number(sigma / 1000, 2)} m` : ''}`;
  const guessed = (source: Provenance | null | undefined) => (source && !onSite(source) ? h('p', { class: 'muted warn' }, source === 'plan' ? t.depthPlan : t.depthAssumed) : null);
  const deep = (x: Buried) => (x.depth === null ? t.deepUnknown : x.depth < 20 ? `${onSite(x.source) ? '' : '~ '}${t.atSurface}` : `${number(x.depth, x.depthSigma, x.source)} ${t.deep}`);
  const depths = (ground: (Ground | null)[]) => {
    const r = depthRange(ground);
    if (!r) return row(t.depth, t.depthUnknown);
    const known = r.max - r.min < 1 ? format.length(r.max) : `${format.length(r.min)} – ${format.length(r.max)}`;
    row(t.depth, (r.onSite ? '' : '~ ') + (r.gaps ? `${known}, ${t.depthGaps}` : known));
  };
  /** How deep something will lie below a surface that is planned; the depth above counts from the ground as it is. */
  const planned = (ground: (Ground | null)[]) => {
    const later = ground.flatMap((g) => (g?.planned ? [g.planned.depth] : []));
    if (!later.length) return;
    const known = later.filter((x) => x !== null);
    const text = known.length ? [...new Set([Math.min(...known), Math.max(...known)].map((x) => format.length(x)))].join(' – ') : t.depthUnknown;
    row(t.depthPlanned, known.length && known.length < later.length ? `${text}, ${t.depthGaps}` : text);
  };
  /** The surface was changed after the line was measured: its place is known, its depth is not. */
  const moved = (s: { polyline: P3[]; ground?: (Ground | null)[] }) => s.polyline.some((p, i) => s.ground?.[i]?.depth === null && Math.abs(p[2] - s.ground[i]!.terrain) > 1);
  const crossed = (id: string) => {
    const found = (model.geo.site?.crossings ?? []).filter((x) => x.segments.includes(id));
    if (found.length) section(t.crossings, h('ul', { class: 'items' }, ...found.map((x) => {
      const other = x.segments.find((s) => s !== id)!;
      return h('li', {}, h('button', { class: 'item', onclick: () => actions.select(other) }, h('span', { class: 'swatch', style: `background:${swatch(model, other)}` }), h('span', { class: 'grow' }, lineName(model, other, lang)),
        h('small', {}, x.clearance === null ? t.deepUnknown : `${format.length(x.clearance)} ${t.clearance}`)));
    })));
  };
  /** What lies in the ground where somebody clicked: the question before digging. */
  const below = () => {
    if (!c.spot) return;
    const found = around(model, c.spot);
    const near = passing(model, c.spot, found);
    const lost = model.geo.site?.unplaced ?? [];
    const called = (id: string) => {
      if (id.startsWith('found-')) return `${t.foundLine} ${id.slice(6)}`;
      const x = lost.find((x) => x.id === id);
      return x ? model.name(x, lang) || model.name(model.geo.systems.find((s) => s.id === x.system) ?? { name: null }, lang) || model.typeName(x.type, lang) : lineName(model, id, lang);
    };
    const missing = (x: (typeof lost)[number]) => x.missing?.map((m) => (model.name(m, lang) || m.id) + (m.room ? ` (${model.roomName(m.room, lang)})` : '')).join(', ');
    const within = format.meters(AROUND);
    section(`${t.buried}${found.length ? ` (${found.length})` : ''}`,
      found.length ? h('button', { class: 'btn', onclick: () => actions.show(found.filter((x) => !x.partly).map((x) => x.id)) }, icon('layers', 14), t.highlight) : null,
      found.length ? h('ul', { class: 'items buried' }, ...found.map((x) => h('li', {}, h(x.partly ? 'div' : 'button', { class: 'item', onclick: x.partly ? null : () => actions.select(x.id) },
        h('span', { class: 'swatch', style: `background:${swatch(model, x.id)}` }), h('span', { class: 'grow' }, called(x.id), h('small', { class: x.depth === null ? 'warn' : null }, deep(x)), h('small', {}, [`${format.number(x.distance / 1000, 2)} m ± ${format.number(x.sigma / 1000, 2)} m ${t.away}`, x.certain ? '' : t.placeUncertain, x.state === 'existing' ? '' : t.states[x.state], x.empty ? t.trenchEmpty : '', x.behindStep ? t.behindStep : '', x.found ? t.foundPartly : '', x.partly ? t.partly : ''].filter(Boolean).join(' · '))))))) : null,
      near.length ? h('p', { class: 'warn' }, t.passing) : null,
      near.length ? h('ul', { class: 'lost' }, ...near.map((x) => h('li', {}, link(x.id, called(x.id)), h('small', {}, ` ${format.number(x.distance / 1000, 1)} m ${t.away}`)))) : null,
      lost.length ? h('p', { class: 'warn' }, t.unplaced) : null,
      lost.length ? h('ul', { class: 'lost' }, ...lost.map((x) => h('li', {}, called(x.id), h('small', {}, ` ${x.id}${x.missing?.length ? ` · ${t.missing} ${missing(x)}` : ''}`)))) : null,
      h('p', { class: 'muted' }, (found.length || near.length || lost.length ? t.buriedNote : t.buriedNone).replace('{d}', within)));
  };

  // worked out once for the card
  const worked = new Map<string, unknown>();
  const once = <T>(key: string, work: () => T): T => {
    if (!worked.has(key)) worked.set(key, work());
    return worked.get(key) as T;
  };
  const rafterFacts = (d: SolarField) => once(`rafters ${d.id}`, () => raftersUnder(model, d));
  const battenFacts = (d: SolarField) => once(`battens ${d.id}`, () => battensUnder(model, d, rafterFacts(d)));
  /** The recorded rafters below a field of panels, or how to measure them. */
  const rafters = (d: SolarField): (HTMLElement | null)[] => {
    const w = t.solar;
    const quiet = (text: string) => h('p', { class: 'muted' }, text);
    const found = rafterFacts(d);
    if (!found?.recorded) return [quiet(w.raftersMissing)];
    const lines = linesOf(found.under);
    if (!lines.length) return [quiet(found.askew.length ? w.raftersAskew : w.raftersBeside)];
    const roof = model.geo.roofs.find((r) => r.id === d.roof)!;
    const from = (...all: Provenance[]) => t.prov[weakest(...all)];
    const line = (name: string, value: string, source = '') => h('div', { class: 'row' }, h('dt', {}, name), h('dd', {}, source ? `${value}, ${source[0].toLowerCase()}${source.slice(1)}` : value));
    const { usual: apart, wide } = spacing(found.rows);
    const lengths = apart.map((s) => s.length);
    const range = [...new Set([Math.min(...lengths), Math.max(...lengths)].map((x) => format.length(x)))].join(' – ');
    const planned = lines.filter((l) => l.planned).length;
    const crooked = Math.max(0, ...found.under.map((x) => (x.ends ? Math.abs(x.ends[1] - x.ends[0]) : 0)));
    return [
      h('dl', {},
        line(w.rafterCount, planned ? `${lines.length}, ${w.raftersPlanned.replace('{n}', String(planned))}` : String(lines.length)),
        apart.length ? line(w.rafterStep, range, from(...apart.map((s) => s.basis))) : null,
        ...wide.map((s) => line(w.rafterOnce, format.length(s.length), t.prov[s.basis])),
        line(found.upwards ? w.rafterFirstUp : w.rafterFirst, format.length(lines[0].at), from(lines[0].basis, roof.determined ? roof.provenance : 'assumed'))),
      wide.length ? quiet(w.rafterWide) : null,
      found.rows.length > 1 ? quiet(w.rafterRows.replace('{n}', String(found.rows.length))) : null,
      crooked ? quiet(w.raftersCrooked.replace('{n}', format.length(crooked))) : null,
      found.askew.length ? quiet(w.raftersMoreAskew) : null,
      quiet(w.raftersNote),
    ];
  };
  /** All solar panels by the sides of the roofs, when this is not the only field. */
  const allPanels = (d: SolarField): (HTMLElement | null)[] => {
    const w = t.solar;
    const all = overview(model, typeof c.sun === 'object' ? c.sun : null);
    if (!all || all.sides.reduce((n, s) => n + s.fields.length, 0) < 2) return [];
    const kwp = (v: number | null) => (v === null ? '' : `${format.number(v, 1)} kWp`);
    const count = (n: number) => (n === 1 ? w.onePanel : w.nPanels.replace('{n}', String(n)));
    const kwh = (v: number) => `${format.number(v, 0)} kWh`;
    const only = (without: number, of: number, text: string) => (without && without < of ? text.replace('{n}', String(of - without)).replace('{all}', String(of)) : '');
    const texts = sideTexts(model, all, lang);
    const side = (s: PanelSide, i: number) => {
      const text = texts[i];
      const pressed = c.mark.includes(d.id) && s.fields.every((id) => c.mark.includes(id)) && s.fields.includes(d.id);
      const facts = [count(s.panels), s.flat ? '' : s.pitch === null ? t.fallUnknown : `${format.number(s.pitch, 0)}°`, text.lost && w.sideLost.replace('{n}', text.lost)];
      const sum = [text.share, s.yearly === null ? '' : kwh(s.yearly) + (s.withoutYearly ? ` ${w.forSome.replace('{n}', String(s.panels - s.withoutYearly)).replace('{all}', String(s.panels))}` : '')];
      return h('li', {},
        h('button', { class: 'roof-side', 'data-hold': `side-${s.roof}-${s.plane}`, 'aria-pressed': String(pressed), title: w.sideHint, onclick: () => actions.side(pressed ? [] : s.fields) },
          h('span', {}, h('span', {}, text.name), h('span', { class: 'num' }, text.power)),
          h('small', {}, h('span', {}, facts.filter(Boolean).join(' · ')), h('span', { class: 'num' }, sum.filter(Boolean).join(' · ')))),
        pressed && s.fields.length > 1 ? h('ul', { class: 'items' }, ...s.fields.map((id) => h('li', {}, h('button', { class: 'item', onclick: () => actions.select(id) }, h('span', { class: 'grow' }, model.label(id, lang)), h('small', {}, count(model.geo.solar!.find((f) => f.id === id)!.panels.length)))))) : null);
    };
    return [
      h('p', { class: 'sum' }, h('strong', {}, [count(all.panels), kwp(all.kilowatts)].filter(Boolean).join(' · ')), all.yearly === null ? null : h('span', {}, w.yearly.replace('{n}', kwh(all.yearly)))),
      ...[only(all.withoutPower, all.panels, w.powerOnly), only(all.withoutYearly, all.panels, w.yearlyOnly), all.built && all.built < all.panels ? w.builtOf.replace('{n}', String(all.built)) : ''].filter(Boolean).map((x) => h('p', { class: 'muted' }, x)),
      switches(d),
      h('ul', { class: 'sides' }, ...all.sides.map(side)),
      h('details', { 'data-hold': 'panels-more' }, h('summary', {}, w.moreAbout), h('p', { class: 'muted' }, `${w.aboutSums} ${w.yieldWhere}`)),
    ];
  };
  /** What lies below a field of panels, each to be shown or not. What nobody has entered cannot be shown. */
  const switches = (d: SolarField): HTMLElement => {
    const w = t.solar;
    const [under, laths] = [rafterFacts(d), battenFacts(d)];
    const button = (kind: Lath | 'rafters', name: string, there: boolean, on: boolean, act: () => void) =>
      h('button', { class: 'chip', 'data-hold': `below-${kind}`, 'aria-pressed': String(there && on), disabled: !there, title: there ? null : w.notThere, onclick: act }, h('span', { class: 'swatch', style: `background:${TOKENS[UNDER[kind]][0]}` }), name);
    return h('div', { class: 'switches', role: 'group', 'aria-label': w.showBelow },
      button('rafters', w.rafterCount, !!under?.under.length, c.rafters, actions.rafters),
      button('counter', w.counter, !!laths?.counter?.solids.length, c.battens.includes('counter'), () => actions.batten('counter')),
      button('battens', w.battens, !!laths?.battens?.solids.length, c.battens.includes('battens'), () => actions.batten('battens')));
  };
  /** The recorded counter battens and battens below a field of panels, with what nobody has entered. */
  const battens = (d: SolarField): (HTMLElement | null)[] => {
    const w = t.solar;
    const quiet = (text: string) => h('p', { class: 'muted' }, text);
    const found = battenFacts(d);
    if (!found) return [quiet(w.raftersBeside)];
    let missing = !found.layers;
    const about = (kind: Lath, b: Batten | null) => {
      const name = w[kind];
      if (!b) return found.layers ? quiet(w.battensNone.replace('{name}', name)) : null;
      const say = (q: Quantity | null, text: string, unknown: string) => {
        missing ||= !q;
        const source = q && t.prov[q.determined ? q.provenance : 'assumed'];
        return source ? `${text.replace('{n}', format.number(q.value!, q.value! % 1 ? 1 : 0))} (${source[0].toLowerCase()}${source.slice(1)})` : unknown;
      };
      const words = [say(b.thickness, w.battenThick, w.noThickness), say(b.width, w.battenWide, w.noWidth)];
      if (kind === 'battens' || b.spacing) words.push(say(b.spacing, w.battenApart, w.noSpacing));
      const place = kind === 'counter' ? (b.placed ? w.onRafters : w.noRafters) : b.placed ? w.fromEaves : '';
      return h('div', { class: 'laths' }, h('strong', {}, name),
        h('p', { class: 'muted' }, `${words.join(', ')}. ${place}`));
    };
    const texts = [about('counter', found.counter), about('battens', found.battens)];
    return [
      ...(found.layers ? texts : [quiet(w.battensMissing)]),
      missing ? h('p', { class: 'muted' }, w.battensEnter, ' ', c.roof ? h('a', { class: 'link', href: c.roof + encodeURIComponent(d.roof) }, w.battensWhere) : null) : null,
    ];
  };
  /** What shade takes from a field of planned panels. */
  const shade = (id: string): (HTMLElement | null)[] => {
    const w = t.solar;
    const quiet = (text: string) => h('p', { class: 'muted' }, text);
    const { sun } = c;
    if (sun === null || sun === 'failed' || sun === 'waiting') return [quiet(sun === null ? w.shadeNotHere : sun === 'waiting' ? w.shadeWaiting : w.shadeFailed)];
    if (sun.missing?.length) return [quiet(sun.missing.length > 1 ? w.missingBoth : sun.missing[0] === 'north' ? w.missingNorth : w.missingLatitude)];
    const found = sun.fields?.find((x) => x.id === id);
    if (!found) return [];
    if (found.too_large) return [quiet(w.shadeTooLarge)];
    const { shaded } = found;
    const percent = (v: number) => shareOf(v, w, (x, digits) => format.number(x, digits));
    const lost = h('ul', { class: 'lost' }, ...shaded.map((p) => h('li', {}, `${w.panelAt.replace('{row}', String(p.row)).replace('{column}', String(p.column))}: −${percent(p.lost)}`)));
    return [
      h('p', {}, shaded.length ? w.shadeSome.replace('{n}', String(shaded.length)).replace('{all}', String(found.good + shaded.length)) : w.shadeNone),
      shaded.length > 8 ? h('details', {}, h('summary', {}, w.which), lost) : shaded.length ? lost : null,
      quiet(w.shadeAll.replace('{n}', percent(found.lost))),
      ...unsure(sun, w).map((text) => h('p', { class: 'warn' }, text)),
    ];
  };

  switch (e.kind) {
    case 'plot': {
      const { boundary } = e.data;
      if (boundary) {
        row(f.area, format.quantity(boundary.area, 'area'), boundary.area);
        row(f.perimeter, format.length(boundary.perimeter));
      }
      below();
      break;
    }
    case 'area':
      row(f.area, format.quantity(e.data.area, 'area'), e.data.area);
      if (e.data.rise !== undefined) row(f.rise, format.length(e.data.rise));
      if (e.data.fall) {
        const { percent, sigma, provenance, wanted } = e.data.fall;
        row(f.slope, `${format.number(percent, 1)} %${sigma ? ` ± ${format.number(sigma, 1)} %` : ''} (${wanted ? t.wantedFall : t.prov[provenance]})`);
      }
      below();
      if (e.data.fall || e.type === 'site:steps') section(f.slope, h('p', { class: 'muted' }, t.slopeNote));
      break;
    case 'barrier':
      row(f.length, format.length(e.data.length));
      len(f.height, e.data.height);
      len(f.thickness, e.data.width);
      break;
    case 'bank': {
      let uneven = false;
      row(f.length, format.length(e.data.length));
      if (e.data.height) {
        const [low, high] = bankHeights(e.data);
        uneven = high - low >= 10;
        if (!uneven) len(f.height, e.data.height);
        else row(f.height, `${format.length(low)} – ${format.length(high)}`, e.data.height);
      }
      if (e.data.pitch_deg !== undefined) row(f.slope, `${format.number(e.data.pitch_deg, 0)}° (${format.number(Math.tan((e.data.pitch_deg * Math.PI) / 180) * 100, 0)} %)${uneven ? `, ${t.halfway}` : ''}`);
      below();
      section(f.slope, h('p', { class: 'muted' }, t.slopeNote));
      break;
    }
    case 'around':
    case 'object': {
      const [w, d, height] = e.data.size;
      // width and depth of an outbuilding come from its corners
      const source = e.kind === 'object' && (e.status.determined || e.data.object || !e.data.ring) ? e.data.size_provenance : undefined;
      if (e.type === 'site:tree') {
        size([w, d, height], [t.tree.crown, t.tree.trunk, f.height], source); // one row, because they have one source together
      } else size([w, d, height], [f.width, f.depth, f.height], source);
      if (e.kind === 'object') builtIn(e.data, false);
      if (e.kind === 'around') section(t.nextDoor, h('p', { class: 'muted' }, t.nextDoorNote));
      break;
    }
    case 'trench':
      depths(e.data.ground);
      len(f.width, e.data.width);
      row(f.length, format.length(e.data.length));
      if (e.data.segments.length) section(t.lines, list(e.data.segments));
      break;
    case 'room': {
      const d = e.data;
      if (d.area.value !== null) row(f.area, format.quantity(d.area, 'area'), d.area);
      row(f.clearHeight, d.clear_height.min === d.clear_height.max ? format.length(d.clear_height.max) : `${format.length(d.clear_height.min)} – ${format.length(d.clear_height.max)}`, { ...d.clear_height, value: d.clear_height.max });
      if (d.raw) {
        row(f.rawArea, `${format.number(d.raw.area, 2)} m²`);
        if (d.raw.clear_height) row(f.rawHeight, format.length(d.raw.clear_height));
      }
      row(f.perimeter, format.length(d.perimeter));
      row(f.volume, `${format.number(d.volume, 1)} m³`);
      if (d.floor.slope && d.floor.slope.mm_per_m >= 1) row(f.slope, `${format.number(d.floor.slope.mm_per_m, 0)} mm/m`);
      len(f.floorBuildUp, d.floor.build_up ?? null);
      len(f.slabThickness, model.storey(d.storey)?.slab_thickness ?? null);
      if (d.floor.layers.length) section(t.floorLayers, layers(d.floor.layers));
      if (d.ceiling.layers.length) section(t.ceilingLayers, layers(d.ceiling.layers));
      const openings = model.geo.openings.filter((o) => o.rooms.includes(d.id)).map((o) => o.id);
      if (openings.length) section(t.openings, list(openings));
      const equipment = [...model.entities.values()].filter((x) => (x.kind === 'node' || x.kind === 'element') && x.rooms.includes(d.id)).map((x) => x.id);
      if (equipment.length) section(t.equipment, list(equipment));
      break;
    }
    case 'wall': {
      const d = e.data;
      const q = { ...d.thickness, value: d.thickness.mean };
      row(f.thickness, d.thickness.max - d.thickness.min > 1 ? `${format.length(d.thickness.min)} – ${format.length(d.thickness.max)}` : format.quantity(q), q);
      const line = d.faces[0]?.line ?? [];
      row(f.length, format.length(line.slice(1).reduce((s, p, i) => s + Math.hypot(p[0] - line[i][0], p[1] - line[i][1]), 0)));
      row(f.height, format.length(Math.max(...d.solids.flatMap((s) => s.top.map((p) => p[2]))) - Math.min(...d.solids.flatMap((s) => s.bottom.map((p) => p[2])))));
      row(f.external, d.external ? t.yes : t.no);
      if (d.load_bearing !== undefined) row(f.loadBearing, d.load_bearing ? t.yes : t.no);
      const lean = d.faces.find((x) => x.lean.value);
      if (lean) row(f.lean, `${format.number(lean.lean.value!, 1)} mm/m`, lean.lean);
      if (d.layers.length) section(t.layersOf, layers(d.layers));
      if (d.openings.length) section(t.openings, list(d.openings));
      break;
    }
    case 'opening': {
      const d = e.data;
      len(f.width, d.width);
      len(f.height, d.height);
      len(f.sill, d.sill_height);
      len(f.clearWidth, d.clear_width);
      len(f.clearPassage, d.clear_height);
      row(f.reference, d.reference === 'structural' ? t.structural : t.finished);
      if (d.storeys) row(f.storeys, d.storeys.map((s) => model.storeyName(s, lang)).join(', '));
      section(t.parts.walls, list(d.walls ?? [d.wall]));
      shutter(d.shutter);
      doorGlass(d);
      break;
    }
    case 'slab':
      row(f.thickness, format.length(Math.max(...e.data.solids.filter((s) => s.role === 'body').map((s) => s.top[0][2] - s.bottom[0][2]))));
      row(t.material, slabMaterial(model, e.data) ? model.materialName(slabMaterial(model, e.data)!, lang) : t.notRecorded);
      break;
    case 'roof':
      for (const p of e.data.planes) row(`${f.pitch} · ${p.id}`, `${e.data.fall_unknown ? t.fallUnknown : `${format.number(p.pitch_deg, 1)}°`} · ${format.number(p.area, 1)}\u00a0m²`);
      if (e.data.planes.every((p) => !p.layers?.length)) len(f.thickness, e.data.planes[0]?.thickness ?? null);
      cutEaves(e.data.planes).forEach((x, _, all) => {
        row(all.length > 1 ? `${t.eaves.title} · ${x.sides.join(', ')}` : t.eaves.title, t.eaves[x.cut] + (x.stops ? `, ${t.eaves.stops}` : ''), x.assumed ? { value: null, sigma: null, provenance: 'assumed', determined: true } : null);
        if (x.assumed) rows.at(-1)!.append(h('dd', { class: 'below muted' }, t.eaves.assumed));
      });
      roofLook(e.data);
      roofLayers(e.data.planes);
      break;
    case 'solar': {
      const d = e.data;
      row(t.solar.panels, String(d.panels.length));
      row(t.solar.size, `${d.size.map((v) => format.number(v, 0)).join(' × ')} mm`);
      if (d.power) {
        row(t.solar.power, `${format.number(d.power, 0)} W`);
        row(t.solar.total, `${format.number((d.power * d.panels.length) / 1000, 2)} kWp`);
      }
      row(f.pitch, model.geo.roofs.find((r) => r.id === d.roof)?.fall_unknown ? t.fallUnknown : `${format.number(d.pitch_deg, 1)}°`);
      const gap = panelGap(model, d);
      if (gap !== null) row(t.solar.gap, t.solar.gapDrawn.replace('{n}', format.length(gap)));
      row(t.parts.roofs, link(d.roof));
      const all = allPanels(d);
      if (all.length) section(t.solar.all, ...all);
      else section(t.solar.showBelow, switches(d));
      sections.push(h('details', { class: 'more-below', 'data-hold': 'panels-below' }, h('summary', {}, t.solar.moreBelow), h('h3', {}, t.solar.rafters), ...rafters(d), h('h3', {}, t.solar.battensBelow), ...battens(d)));
      if (d.state === 'planned') section(t.solar.shade, ...shade(d.id));
      section(t.solar.about, h('p', { class: 'muted' }, t.solar.note));
      break;
    }
    case 'stair':
      row(f.risers, String(e.data.risers));
      len(f.rise, e.data.rise);
      len(f.going, e.data.going);
      len(f.width, e.data.width);
      break;
    case 'element': {
      const d = e.data;
      if (d.size.length === 3) {
        const [a, b, height] = d.size;
        if (lengthwise(d)) {
          size([a], [f.length]);
          size([b, height], [f.width, f.height], d.size_provenance);
        } else if (d.on) size([a, b], [f.width, f.length], d.size_provenance); // how thick it is nobody entered
        else if (d.type === 'core:ceiling_void') {
          size([a, b], [f.width, f.depth]);
          size([height], [f.height], d.size_provenance);
        } else size(d.size, isThin ? [f.thickness, f.length, f.height] : [f.width, f.depth, f.height], d.size_provenance);
      }
      builtIn(d, true);
      if ((d.count ?? 1) > 1) row(f.count, String(d.count));
      if (d.spacing) row(f.spacing, format.length(d.spacing));
      if (d.section && d.section !== 'rectangle') row(f.section, t.sections[d.section] ?? d.section);
      shutter(d.shutter);
      if (d.pitch_deg) row(f.pitch, `${format.number(d.pitch_deg, 1)}°`);
      if (d.load_bearing !== undefined) row(f.loadBearing, d.load_bearing ? t.yes : t.no);
      if (d.opening) row(t.openings, link(d.opening));
      if (d.section !== undefined && d.props['core.material'] === undefined) row(t.material, t.notRecorded);
      break;
    }
    case 'node': {
      const d = e.data;
      if (d.surface) row(f.heatedArea, `${format.number(d.surface.area, 1)} m²`);
      else {
        if (d.room === '' && !d.ground) row(t.aboveGround, model.geo.building.ground?.value != null ? format.length(d.position[2] - model.geo.building.ground.value) : null);
        else if (!d.ground) row(f.mounting, format.length(d.mounting_height));
        else if (d.ground.depth === null && d.mounting_height > 0) row(t.aboveGround, format.length(d.mounting_height - (d.size[2] ?? 0) / 2));
        else row(t.depth, d.ground.depth === null ? t.depthUnknown : number(d.ground.depth, d.ground.depth_sigma, d.ground.depth_provenance));
        if (d.cover) row(t.shaftCover, d.cover.value === null ? t.depthUnknown : format.quantity(d.cover), d.cover);
        if (d.ground) planned([d.ground]);
        if (d.type === 'plumb:inspection_chamber') {
          // the file does not say whether a size was entered, so only one that differs is told as a size
          const labels = [f.width, f.depth, f.height];
          const entered = enteredSizes(d.size);
          labels.forEach((label, i) => { if (entered[i]) row(label, format.length(d.size[i])); });
          row(labels.filter((_, i) => !entered[i]).join(' × '), entered.every(Boolean) ? null : t.usualSize);
        } else size(d.size, [f.width, f.depth, f.height]);
      }
      if (d.gang) row(f.gang, `${d.gang.index + 1} / ${d.gang.count}`);
      if (d.hidden) row(f.concealed, t.yes);
      break;
    }
    case 'segment': {
      const d = e.data;
      if (d.ground) {
        const here = c.spot && closest(model, d, c.spot);
        if (here && here.distance < 500) {
          section(t.depthHere, h('p', { class: here.depth === null ? 'spot warn' : 'spot' }, here.depth === null ? t.deepUnknown : `${number(here.depth, here.depthSigma, here.source)} ${t.deep}`), guessed(here.source),
            here.depth === null ? h('p', { class: 'muted' }, here.step ? t.depthStep : moved(d) ? t.depthMoved : t.depthNote) : null, h('p', { class: 'muted' }, `${f.position} ${format.sigma(here.sigma)}${here.certain ? '' : `, ${t.placeUncertain}`}`));
        }
        depths(d.ground);
        planned(d.ground);
        const falls = d.ground.flatMap((g) => (g?.fall_after === undefined ? [] : [g.fall_after]));
        if (falls.length) row(f.slope, [...new Set(falls.map((x) => `${format.number(x, 1)} %`))].join(', '));
      }
      row(f.length, lengthOf(d));
      if (d.length_outside && d.length - d.length_outside > 1) row(t.outdoors, format.length(d.length_outside));
      if (d.size?.length === 1) row(f.diameter, `${format.number(d.size[0], 0)} mm`);
      else if (d.size) row(f.crossSection, `${d.size.map((v) => format.number(v, 0)).join(' × ')} mm`);
      if (d.type === GUTTER) {
        const fall = gutterFall(model, d);
        const way = fall === null || !fall.outlet || Math.abs(fall.perMetre) < 0.05 ? '' : fall.perMetre > 0 ? t.water.toOutlet : t.water.fromOutlet;
        row(f.slope, fall === null ? t.water.noFall : fall.uneven ? t.water.uneven : `${format.number(Math.abs(fall.perMetre), 1)} mm/m ${way}${fall.uncertain ? ` (${t.water.fallUncertain})` : ''}`);
      }
      row(f.from, link(nodeOf(d.from)));
      row(f.to, link(nodeOf(d.to)));
      crossed(d.id);
      break;
    }
    case 'found': {
      const d = e.data;
      const w = t.found;
      row(w.kind, [w.kinds[d.kind], d.look, d.color, d.size].filter(Boolean).join(' · '));
      // never without who says so, and never as a fact
      row(w.live, d.live === 'dead' ? w.saidDead : d.live === 'live' ? w.saidLive : w.unknownLive);
      row(w.by, [d.by || w.nobody, d.date].filter(Boolean).join(', '));
      row(w.guess, d.guess ?? null);
      row(w.circuit, d.circuit ?? null);
      row(w.note, d.note ?? null);
      const heights = d.points.filter((p) => p.height_known).map((p) => format.length(p.p[2] - p.floor));
      row(w.height, heights.length === d.points.length ? heights.join(', ') : w.heightUnknown);
      if (d.open_start || d.open_end) row(w.ends, w.goesOnText);
      row(w.proof, w.noProof);
      break;
    }
  }

  if (e.kind !== 'room' && e.rooms.length) {
    row(f.room, h('span', { class: 'links' }, ...e.rooms.slice(0, 6).map((r) => h('button', { class: 'link', onclick: () => actions.focus(r) }, model.roomName(r, lang)))));
  }
  const storey = model.storey(e.storey);
  if (storey) row(f.storey, model.name(storey, lang));
  if (e.system) row(f.system, model.name(e.system, lang) === model.typeName(e.system.type, lang) ? model.name(e.system, lang) : `${model.name(e.system, lang)} · ${model.typeName(e.system.type, lang)}`);

  const way = waterWay(model, e);
  if (way) {
    const shown = (ids: string[]) => [list(ids.slice(0, WAY)), ids.length > WAY ? h('p', { class: 'muted' }, t.water.more(ids.length - WAY)) : null];
    if (way.roof !== null && (e.system?.type === 'plumb:rain_water' || e.type === GUTTER || e.type === RAIN_PIPE)) {
      const { area, partial, assumed } = way.roof;
      const square = `${assumed ? '~ ' : ''}${format.number(area, 1)}`;
      section(t.water.rain, h('p', {}, area === 0 ? t.water.unknownRoof : (partial ? t.water.perMmPartly : t.water.perMm)(square)), assumed ? h('p', { class: 'warn' }, t.water.assumedRoof) : null, h('p', { class: 'muted' }, t.water.estimate));
    }
    if (way.from.length) section(t.water.from, ...shown(way.from));
    if (way.to.length) section(t.water.to, ...shown(way.to));
    if (way.lines.length > 1) section(t.water.way, h('button', { class: 'btn', onclick: () => actions.show([...way.from, ...way.to, ...way.lines]) }, icon('layers', 14), t.water.show));
  }
  if (c.trace) {
    const ids = c.scope === 'run' ? c.trace.run : c.trace.path;
    const along = ids.flatMap((id) => { const x = model.entities.get(id); return x?.kind === 'segment' ? [x.data] : []; });
    const total = `${along.every((g) => model.lengthKnown(g)) ? '' : `${t.atLeast} `}${format.length(along.reduce((s, g) => s + g.length, 0))}`;
    const tab = (scope: 'run' | 'path', text: string) => h('button', { role: 'radio', 'aria-checked': String(c.scope === scope), onclick: () => actions.setTrace(scope) }, text);
    const storeys = model.storeysOf(ids);
    const others = ids.filter((id) => id !== e.id);
    section(t.run,
      c.trace.path.length > 1 ? h('div', { class: 'segmented', role: 'radiogroup', 'aria-label': t.run }, tab('run', t.wholeRun), tab('path', t.pathToSource)) : null,
      h('p', { class: 'muted' }, `${model.name(c.trace.system, lang)} · ${ids.length} ${t.parts_n} · ${total} ${t.total}`),
      storeys.length > 1 ? h('p', { class: 'muted' }, storeys.map((s) => model.storeyName(s, lang)).join(' → ')) : null,
      storeys.length > 1 && c.storey ? h('button', { class: 'btn', onclick: () => actions.showRun() }, icon('layers', 14), t.showRun) : null,
      list(c.scope === 'path' ? others : others.sort((a, b) => Number(model.entities.get(a)?.kind === 'segment') - Number(model.entities.get(b)?.kind === 'segment'))));
  }
  if (e.system && (e.kind === 'segment' || e.kind === 'node') && ['water', 'irrigation', 'gas'].includes(disciplineOf(model, e.system) ?? '') && !isShutOff(model, e.type)) {
    for (const system of model.systemsOf(e.id).filter((s) => ['water', 'irrigation', 'gas'].includes(disciplineOf(model, s) ?? ''))) {
      const valves = shutOffValves(model, e.id, system);
      const name = model.systemsOf(e.id).length > 1 ? `${t.shutOff} · ${model.name(system, lang)}` : t.shutOff;
      section(name, valves ? list(valves) : h('p', { class: 'muted' }, t.shutOffUnknown));
    }
  }
  if (e.kind === 'wall') {
    const inside = contentsOfWall(model, e.data);
    section(`${t.inWall}${inside.length ? ` (${inside.length})` : ''}`,
      inside.length ? h('button', { class: 'btn', onclick: () => actions.show(inside.map((x) => x.id)) }, icon('layers', 14), t.inWallShow) : null,
      inside.length ? h('ul', { class: 'items' }, ...inside.map((x) => h('li', {}, h('button', { class: 'item', onclick: () => actions.select(x.id) },
        h('span', { class: 'swatch', style: `background:${swatch(model, x.id)}` }), h('span', { class: 'grow' }, lineName(model, x.id, lang)), h('small', {}, x.length === null ? '' : format.meters(x.length)))))) : null,
      h('p', { class: 'muted' }, inside.length ? t.inWallNote : t.inWallNone));
  }
  const { acts, actedBy } = model.controlsOf(e.id);
  const unique = (ids: string[]) => [...new Set(ids)];
  if (acts.length) section(t.actsOn, list(unique(acts.map((x) => x.to))));
  if (actedBy.length) section(t.actedBy, list(unique(actedBy.map((x) => x.from))));

  const props = Object.entries(propsOf(e)).filter(([k]) => !PROP_HIDDEN.has(k));
  if (props.length) {
    const sources = model.geo.property_sources[e.id] ?? {};
    section(t.properties, h('dl', { class: 'props' }, ...props.map(([k, v]) => {
      const info = model.geo.properties[k];
      const name = propertyName(model, k, lang);
      const plain = isInternal(model, k) || typeof v === 'object';
      return h('div', { class: 'row' },
        h('dt', { title: k }, plain ? name : h('button', { class: 'link', title: `${t.colorBy}: ${name}`, onclick: () => actions.colorBy(k) }, name), !info && !k.startsWith('core.') ? h('small', { title: t.ownPropertyHint }, ` ${t.ownProperty}`) : null),
        h('dd', { class: v === null ? 'muted' : null }, propertyText(info, v, lang, format),
          sources[k] ? h('span', { class: 'dot', style: `background:${SOURCE_COLORS[sources[k]]}`, title: t.sources[sources[k]] }) : null));
    })));
  }

  const s = e.status;
  const known = t.prov[s.provenance] ?? s.provenance;
  const place = aboutPlace(e);
  const source = place ? `${place === 'plan' ? t.placeInPlan : f.position}: ${known.charAt(0).toLowerCase()}${known.slice(1)}` : known;
  const open = !s.determined && !model.isFurniture(e);
  const sourced = s.determined || s.provenance !== 'survey'; // nobody measured where a piece is while its wall has no place
  const quality = h('div', { class: 'badges' },
    open && h('span', { class: 'badge warn', title: t.undeterminedHint }, h('span', { class: 'dot', style: `background:${PROVENANCE_COLORS.undetermined}` }), t.undetermined),
    !open && sourced && h('span', { class: 'badge' }, h('span', { class: 'dot', style: `background:${PROVENANCE_COLORS[s.provenance]}` }), source),
    e.sigma !== null && h('span', { class: 'badge', title: f.uncertainty }, format.sigma(e.sigma)),
    h('span', { class: 'badge' }, t.states[s.state] ?? s.state));

  const lamps = model.lampsOf(e.id);
  const on = lamps.some((id) => c.lit.has(id));
  return h('div', { class: 'detail-body' },
    h('header', {},
      h('div', { class: 'grow' }, h('p', { class: 'eyebrow' }, model.typeOf(e, lang)), h('h2', {}, model.label(e.id, lang))),
      h('button', { class: 'icon-btn', 'aria-label': t.close, title: t.close, onclick: actions.close }, icon('close'))),
    quality,
    open && h('p', { class: 'note' }, t.undeterminedHint),
    h('div', { class: 'actions' },
      e.kind === 'room' && h('button', { class: 'btn', onclick: () => actions.focus(c.room === e.id ? null : e.id) }, icon('target'), c.room === e.id ? t.unfocus : t.focus),
      e.kind === 'room' && c.walls && h('a', { class: 'btn', href: c.walls + encodeURIComponent(e.id), title: t.wallsHint }, icon('ruler'), t.walls),
      e.kind === 'solar' && c.panels && e.data.state !== 'removed' && rafterFacts(e.data) && h('a', { class: 'btn', href: c.panels + encodeURIComponent(e.id) + (c.battens.length ? '&battens=on' : ''), title: t.solar.planHint }, icon('ruler'), t.solar.plan),
      e.kind === 'roof' && c.roof && s.state !== 'removed' && h('a', { class: 'btn', href: c.roof + encodeURIComponent(e.id), title: t.roofLayersHint }, icon('layers'), t.roofLayers),
      e.kind !== 'room' && h('button', { class: 'btn', onclick: () => actions.zoom(e.id) }, icon('target'), t.zoomTo),
      e.kind !== 'room' && h('button', { class: 'btn', onclick: () => actions.hide(e.id) }, icon('hide'), t.hideThis),
      e.kind === 'opening' && e.data.shutter?.curtain && h('button', { class: 'btn', onclick: () => actions.shutter(e.id) }, icon('shutter'), c.shut.has(e.id) ? t.shutter.open : t.shutter.close),
      lamps.length > 0 && !c.live && h('button', { class: 'btn', 'aria-pressed': String(on), onclick: () => actions.toggle(e.id) }, icon('lamp'), on ? t.on : t.off)),
    h('dl', {}, ...rows),
    c.live?.now && h('section', { class: 'now' }, h('h3', {}, t.live.title), h('dl', {}, ...liveRows(c.live.now, lang).map(([name, value]) => h('div', { class: 'row' }, h('dt', {}, name), h('dd', {}, value)))), h('p', { class: 'muted' }, t.live.source)),
    ...sections,
    h('p', { class: 'id' }, e.id));
}

export function swatch(model: Model, id: string): string {
  const e = model.entities.get(id);
  if (e?.system) return model.geo.types[e.system.type]?.color ?? '#71717a';
  return (e && isOutside(e) && model.geo.types[e.type]?.color) || 'var(--border-strong)';
}
