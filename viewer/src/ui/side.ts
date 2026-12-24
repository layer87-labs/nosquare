import { dict, type Lang } from '../i18n.ts';
import { type Entity, isOutside, type Model } from '../model.ts';
import { PropertyColors, propertyKeys, propertyName, propertyText, REST } from '../properties.ts';
import { NO_SIGMA_COLOR, PROVENANCE_COLORS, SIGMA_CLASSES } from '../scene/styles.ts';
import type { ColorBy, PartLayer, Scope, Structure, ViewState } from '../state.ts';
import { PARTS } from '../state.ts';
import type { Format } from '../units.ts';
import { swatch } from './detail.ts';
import { h, icon } from './dom.ts';

export interface SideActions {
  select(id: string): void;
  focus(room: string): void;
  storey(id: string | null): void;
  patch(p: Partial<ViewState>): void;
  /** House, plot or both. */
  scope(scope: Scope): void;
  /** Shows only these systems, with see-through walls. */
  only(systems: string[]): void;
}

/** What the colours of the active mode mean; empty for the normal colours. Values of a property can be picked. */
export function colorKey(model: Model, state: ViewState, format: Format, pick: (value: string | null) => void): HTMLElement[] {
  const { color } = state;
  const { lang } = format;
  const t = dict[lang];
  const key = (value: string, text: string) => h('span', {}, h('span', { class: 'swatch', style: `background:${value}` }), text);
  const open = key(PROVENANCE_COLORS.undetermined, t.undetermined);
  if (color === 'provenance') return [...(['survey', 'plan', 'assumed'] as const).map((p) => key(PROVENANCE_COLORS[p], t.prov[p])), open];
  if (color === 'uncertainty') return [...SIGMA_CLASSES.map((c, i) => key(c.color, c.max === Infinity ? `> ${SIGMA_CLASSES[i - 1].max} mm` : `≤ ${c.max} mm`)), key(NO_SIGMA_COLOR, t.unknownSigma), open];
  if (color === 'natural') return [];
  return new PropertyColors(model, color).buckets.map((b) => {
    const on = state.value === b.id;
    const text = b.id === REST ? t.otherValues : propertyText(model.geo.properties[color], b.value, lang, format);
    return h('button', { 'aria-pressed': String(on), title: t.onlyValue, onclick: () => pick(on ? null : b.id) }, h('span', { class: 'swatch', style: `background:${b.color}` }), text, h('small', {}, String(b.count)));
  });
}

/** Storeys, rooms and what is in them. Follows the ARIA tree pattern; children are built when first opened. */
export function treePanel(model: Model, lang: Lang, actions: SideActions): HTMLElement {
  const item = (label: string, sub: string, level: number, opts: { id: string; mark?: Node; children?: () => HTMLElement[]; open?: boolean; run: () => void }) => {
    const group = opts.children ? h('div', { role: 'group', hidden: !opts.open }) : null;
    let filled = false;
    const fill = () => {
      if (!filled && group) group.append(...opts.children!());
      filled = true;
    };
    if (opts.open) fill();
    const row = h('div', { class: 'tree-row', style: `--level:${level}` },
      group ? h('span', { class: 'twist' }, icon('chevron', 14)) : h('span', { class: 'twist' }),
      opts.mark ?? null, h('span', { class: 'grow' }, label), h('small', {}, sub));
    const el = h('div', { role: 'treeitem', tabindex: '-1', 'aria-level': String(level), 'data-id': opts.id, 'aria-expanded': group ? String(!!opts.open) : null }, row, group);
    const toggle = (open: boolean) => {
      if (!group) return;
      fill();
      group.hidden = !open;
      el.setAttribute('aria-expanded', String(open));
    };
    row.addEventListener('click', (e) => {
      if ((e.target as Element).closest('.twist') && group) toggle(!!group.hidden);
      else opts.run();
    });
    el.addEventListener('keydown', (e) => {
      if (e.target !== el) return;
      const open = el.getAttribute('aria-expanded') === 'true';
      if (e.key === 'Enter' || e.key === ' ') opts.run();
      else if (e.key === 'ArrowRight' && group && !open) toggle(true);
      else if (e.key === 'ArrowLeft' && group && open) toggle(false);
      else if (e.key === 'ArrowLeft') (el.parentElement?.closest('[role=treeitem]') as HTMLElement | null)?.focus();
      else return;
      e.preventDefault();
      e.stopPropagation();
    });
    return el;
  };
  const leaf = (e: Entity, level: number) => item(model.label(e.id, lang), '', level, { id: e.id, mark: h('span', { class: 'swatch', style: `background:${swatch(model, e.id)}` }), run: () => actions.select(e.id) });
  const contents = (room: string) => [...model.entities.values()].filter((e) => ['opening', 'node', 'element'].includes(e.kind) && e.rooms.includes(room));

  const tree = h('div', { role: 'tree', 'aria-label': dict[lang].structure, class: 'tree' });
  for (const id of [...model.storeyIds].reverse()) {
    const s = model.storey(id)!;
    tree.append(item(model.name(s, lang), `${Math.round(s.net_area)} m²`, 1, {
      id, open: true, run: () => actions.storey(id),
      children: () => [
        ...s.rooms.map((rid) => {
          const r = model.entities.get(rid);
          if (r?.kind !== 'room') return h('span');
          const inside = contents(rid);
          return item(model.name(r.data, lang), r.data.area.value === null ? '' : `${new Intl.NumberFormat(lang, { maximumFractionDigits: 1, minimumFractionDigits: 1 }).format(r.data.area.value)} m²`, 2, {
            id: rid, run: () => actions.focus(rid), children: inside.length ? () => inside.map((e) => leaf(e, 3)) : undefined,
          });
        }),
        ...[...model.entities.values()].filter((e) => e.storey === id && (['stair', 'roof', 'solar'].includes(e.kind) || (e.kind === 'element' && !e.rooms.length))).map((e) => leaf(e, 2)),
      ],
    }));
  }
  const { site } = model.geo;
  if (site) {
    const outside = [...model.entities.values()].filter((e) => isOutside(e) && e.kind !== 'plot' && e.kind !== 'segment');
    tree.append(item(model.name(site, lang) || model.typeName('core:plot', lang), site.boundary?.area.value ? `${Math.round(site.boundary.area.value)} m²` : '', 1, {
      id: site.id, open: false, run: () => actions.select(site.id), children: () => outside.map((e) => leaf(e, 2)),
    }));
  }
  const visible = () => [...tree.querySelectorAll<HTMLElement>('[role=treeitem]')].filter((x) => !x.parentElement!.closest('[hidden]'));
  (tree.firstElementChild as HTMLElement | null)?.setAttribute('tabindex', '0');
  tree.addEventListener('focusin', (e) => {
    tree.querySelector('[role=treeitem][tabindex="0"]')?.setAttribute('tabindex', '-1');
    (e.target as HTMLElement).closest('[role=treeitem]')?.setAttribute('tabindex', '0');
  });
  tree.addEventListener('keydown', (e) => {
    const items = visible();
    const at = items.indexOf(e.target as HTMLElement);
    const to = { ArrowDown: at + 1, ArrowUp: at - 1, Home: 0, End: items.length - 1 }[e.key];
    if (to === undefined) return;
    items[Math.min(items.length - 1, Math.max(0, to))]?.focus();
    e.preventDefault();
    e.stopPropagation();
  });
  return tree;
}

export interface LayersPanel {
  el: HTMLElement;
  update(state: ViewState): void;
}

export function layersPanel(model: Model, lang: Lang, format: Format, actions: SideActions): LayersPanel {
  const t = dict[lang];
  const updates: ((s: ViewState) => void)[] = [];
  let current: ViewState;
  const check = (label: string, on: (s: ViewState) => boolean | 'mixed', set: (value: boolean) => void, mark?: Node, sub?: string) => {
    const input = h('input', { type: 'checkbox', onchange: () => set(input.checked) });
    updates.push((s) => {
      const v = on(s);
      input.checked = v === true;
      input.indeterminate = v === 'mixed';
    });
    return h('label', { class: 'check' }, input, mark ?? null, h('span', { class: 'grow' }, label), sub ? h('small', {}, sub) : null);
  };
  const setSystems = (ids: string[], on: boolean) => {
    const next = new Set(current.systems);
    for (const id of ids) on ? next.add(id) : next.delete(id);
    const first = current.systems.length === 0 && on && current.mode === 'solid';
    actions.patch({ systems: [...next], ...(first ? { mode: 'xray' as const } : {}) });
  };

  const types = [...new Set(model.geo.systems.map((s) => s.type))];
  const systems = types.map((type) => {
    const list = model.geo.systems.filter((s) => s.type === type);
    const ids = list.map((s) => s.id);
    const color = model.geo.types[type]?.color ?? '#71717a';
    const total = list.reduce((n, s) => n + s.length, 0);
    const head = h('div', { class: 'layer-head' },
      check(model.typeName(type, lang), (s) => { const n = ids.filter((id) => s.systems.includes(id)).length; return n === ids.length ? true : n ? 'mixed' : false; }, (v) => setSystems(ids, v), h('span', { class: 'swatch', style: `background:${color}` }), total ? `${format.number(total / 1000, 0)} m` : ''),
      h('button', { class: 'text-btn', onclick: () => actions.only(ids), title: t.only, 'aria-label': `${t.only}: ${model.typeName(type, lang)}` }, t.only));
    if (list.length < 2) return head;
    return h('div', {}, head, h('details', { class: 'sub' }, h('summary', {}, icon('chevron', 12), `${list.length}`), ...list.map((s) => check(model.name(s, lang), (x) => x.systems.includes(s.id), (v) => setSystems([s.id], v), undefined, s.length ? `${format.number(s.length / 1000, 0)} m` : ''))));
  });

  const used = new Set<PartLayer>(PARTS.filter((p) => p !== 'roofs' && p !== 'elements' && p !== 'stairs' && p !== 'fixtures' && p !== 'voids'));
  if (model.geo.roofs.length) used.add('roofs');
  if (model.geo.elements.length) used.add('elements');
  if (model.geo.elements.some((x) => /void/.test(x.type))) used.add('voids');
  if (model.geo.stairs.length) used.add('stairs');
  if (model.geo.systems.some((s) => s.nodes.length)) used.add('fixtures');
  const parts: HTMLElement[] = PARTS.filter((p) => used.has(p)).map((p) => check(t.parts[p], (s) => !s.hide.includes(p), (v) => actions.patch({ hide: v ? current.hide.filter((x) => x !== p) : [...current.hide, p] })));

  // Elements by group: one line each below the common switch.
  const groups = model.groups;
  const at = PARTS.filter((p) => used.has(p)).indexOf('elements');
  if (at >= 0 && (groups.length > 1 || groups[0] === 'furniture')) {
    parts[at] = h('div', {}, parts[at], h('details', { class: 'sub', open: true }, h('summary', {}, icon('chevron', 12), `${groups.length}`), ...groups.map((g) =>
      check(t.groups[g] ?? g, (s) => !s.off.includes(g), (v) => actions.patch({ off: v ? current.off.filter((x) => x !== g) : [...current.off, g] })))));
  }

  const choice = <T extends string>(label: string, options: [T, string][], value: (s: ViewState) => T, set: (v: T) => void) =>
    h('section', {}, h('h3', {}, label), h('div', { class: 'segmented', role: 'radiogroup', 'aria-label': label }, ...options.map(([v, text]) => {
      const b = h('button', { role: 'radio', onclick: () => set(v) }, text);
      updates.push((s) => b.setAttribute('aria-checked', String(value(s) === v)));
      return b;
    })));

  type PlanShown = 'existing' | 'both' | 'planned';
  const present = new Set<string>();
  for (const e of model.entities.values()) {
    present.add(e.status.state);
    if (e.kind === 'room') for (const l of [...e.data.floor.layers, ...e.data.ceiling.layers]) if (l.state) present.add(l.state);
  }
  const states = (['existing', 'under_construction', 'planned', 'removed'] as const).filter((x) => present.has(x));

  const radio = (value: ColorBy, label: string) => {
    const b = h('button', { role: 'radio', onclick: () => actions.patch({ color: value }) }, label);
    updates.push((s) => b.setAttribute('aria-checked', String(s.color === value)));
    return b;
  };
  const properties = propertyKeys(model);
  const select = h('select', { 'aria-label': `${t.colorBy}: ${t.properties}`, onchange: () => actions.patch({ color: select.value || 'natural' }) },
    h('option', { value: '' }, t.propertyChoice), ...properties.map((k) => h('option', { value: k }, propertyName(model, k, lang))));
  updates.push((s) => {
    select.value = properties.includes(s.color) ? s.color : '';
  });
  const el = h('div', { class: 'layers' },
    model.geo.site && h('div', {}, choice<Scope>(t.scope, [['house', t.scopes.house], ['all', t.scopes.all], ['plot', t.scopes.plot]], (s) => s.scope, (v) => actions.scope(v)),
      check(t.earth, (s) => s.earth, (v) => actions.patch({ earth: v }), undefined)),
    systems.length > 0 && h('section', {}, h('div', { class: 'section-head' }, h('h3', {}, t.systems), h('button', { class: 'text-btn', onclick: () => actions.patch({ systems: [] }) }, t.allOff)), ...systems),
    h('section', {}, h('h3', {}, t.building), ...parts),
    model.hasStructure && choice<Structure>(t.loadBearing, [['all', t.structureModes.all], ['none', t.structureModes.none], ['only', t.structureModes.only]], (s) => s.structure, (v) => actions.patch({ structure: v })),
    model.geo.rooms.some((r) => r.raw && Math.abs(r.raw.area - (r.area.value ?? 0)) > 0.005) && choice<'finished' | 'raw'>(t.roomSizes, [['finished', t.sizesFinished], ['raw', t.sizesRaw]], (s) => (s.raw ? 'raw' : 'finished'), (v) => actions.patch({ raw: v === 'raw' })),
    present.has('planned') && choice<PlanShown>(t.plan, [['existing', t.planModes.existing], ['both', t.planModes.both], ['planned', t.planModes.planned]],
      (s) => (!s.states.includes('planned') ? 'existing' : s.states.includes('existing') ? 'both' : 'planned'),
      (v) => actions.patch({ states: v === 'planned' ? ['planned'] : v === 'both' ? ['existing', 'under_construction', 'planned'] : ['existing', 'under_construction'],
        // a planned line lies in walls and in the ground: look through them
        ...(v !== 'existing' && current.mode === 'solid' ? { mode: 'xray' as const } : {}) })),
    present.has('planned') && h('p', { class: 'hint' }, t.planHint),
    states.length > 1 && h('section', {}, h('h3', {}, t.construction), ...states.map((x) => check(t.states[x], (s) => s.states.includes(x), (v) => actions.patch({ states: v ? [...current.states, x] : current.states.filter((y) => y !== x) })))),
    h('section', {}, h('h3', {}, t.colorBy), h('div', { class: 'segmented', role: 'radiogroup', 'aria-label': t.colorBy }, radio('natural', t.natural), radio('provenance', t.provenance), radio('uncertainty', t.uncertainty)), properties.length > 0 && select));
  return {
    el,
    update(s) {
      current = s;
      for (const u of updates) u(s);
    },
  };
}
