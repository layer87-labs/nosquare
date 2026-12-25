import { disciplineGroups, isShutOff, type RoomShare, sharesOf } from '../disciplines.ts';
import { dict, type Lang } from '../i18n.ts';
import { type Model, nodeOf } from '../model.ts';
import type { ViewState } from '../state.ts';
import type { Format } from '../units.ts';
import { swatch } from './detail.ts';
import { h, icon } from './dom.ts';

type Share = { id: string } & Pick<RoomShare, 'length' | 'open'>;

export const DISCIPLINE_COLORS: Record<string, string> = { water: '#2f7fd1', irrigation: '#2aa6a0', power: '#8e4fc4', control: '#2e8b3d', gas: '#d9b21f', ventilation: '#1f9e9e', exhaust: '#6b6b6b' };

export function disciplineName(d: string, lang: Lang): string {
  return dict[lang].disciplines[d]?.long ?? d.charAt(0).toUpperCase() + d.slice(1).replaceAll('_', ' ');
}
export const disciplineShort = (d: string, lang: Lang) => dict[lang].disciplines[d]?.short ?? disciplineName(d, lang);

export interface LineActions {
  select(id: string): void;
  systems(ids: string[]): void;
}

/** The chosen disciplines, their systems, shut-off valves and all lines by storey and room. */
export function linesPanel(model: Model, lang: Lang, format: Format, actions: LineActions) {
  const t = dict[lang];
  const groups = disciplineGroups(model);
  const el = h('div', { class: 'layers' });
  let shown = '';

  const update = (state: ViewState) => {
    const key = state.systems.join();
    if (key === shown && el.childElementCount) return;
    shown = key;
    const on = new Set(state.systems);
    const flip = (ids: string[], value: boolean) => actions.systems(value ? [...new Set([...state.systems, ...ids])] : state.systems.filter((x) => !ids.includes(x)));
    const check = (label: string, ids: string[], color: string, strong: boolean) => {
      const n = ids.filter((id) => on.has(id)).length;
      const input = h('input', { type: 'checkbox', onchange: () => flip(ids, input.checked) });
      input.checked = n === ids.length;
      input.indeterminate = n > 0 && n < ids.length;
      const total = model.geo.systems.filter((s) => ids.includes(s.id)).reduce((sum, s) => sum + s.length, 0);
      return h('label', { class: `check${strong ? ' strong' : ''}` }, input, h('span', { class: 'swatch', style: `background:${color}` }), h('span', { class: 'grow' }, label), h('small', {}, `${format.number(total / 1000, 0)} m`));
    };
    const chooser = [...groups].map(([d, ids]) => {
      const types = [...new Set(model.geo.systems.filter((s) => ids.includes(s.id)).map((s) => s.type))];
      return h('div', {}, check(disciplineName(d, lang), ids, DISCIPLINE_COLORS[d] ?? '#71717a', true),
        types.length > 1 && ids.some((id) => on.has(id)) ? h('div', { class: 'sub' }, ...types.map((type) => check(model.typeName(type, lang), ids.filter((id) => model.geo.systems.find((s) => s.id === id)!.type === type), model.geo.types[type]?.color ?? '#71717a', false))) : null);
    });
    el.replaceChildren(h('section', {}, h('h3', {}, t.disciplinesTitle), ...chooser));
    const systems = model.geo.systems.filter((s) => on.has(s.id));
    if (!systems.length) return el.append(h('p', { class: 'muted' }, t.linesHint));

    const wet = [...(groups.get('water') ?? []), ...(groups.get('irrigation') ?? []), ...(groups.get('gas') ?? [])];
    if (systems.some((s) => wet.includes(s.id))) {
      const valves = systems.filter((s) => wet.includes(s.id)).flatMap((s) => s.nodes).filter((n) => isShutOff(model, n.type));
      el.append(h('section', {}, h('h3', {}, t.valves), valves.length
        ? h('ul', { class: 'items' }, ...valves.map((n) => h('li', {}, h('button', { class: 'item', onclick: () => actions.select(n.id) }, h('span', { class: 'swatch valve' }), h('span', { class: 'grow' }, model.label(n.id, lang)), h('small', {}, model.roomName(n.room, lang))))))
        : h('p', { class: 'muted' }, t.noValves)));
    }

    // storey → room → lines
    const tree = new Map<string, Map<string | null, Share[]>>();
    for (const s of systems) {
      for (const g of s.segments) {
        for (const share of sharesOf(model, g)) {
          const rooms = tree.get(share.storey) ?? new Map<string | null, Share[]>();
          tree.set(share.storey, rooms);
          rooms.set(share.room, [...(rooms.get(share.room) ?? []), { id: g.id, length: share.length, open: share.open }]);
        }
      }
    }
    const meters = (x: Pick<Share, 'length' | 'open'>) => `${x.open ? `${t.atLeast} ` : ''}${format.meters(x.length)}`;
    const sum = (list: Share[]) => meters({ length: list.reduce((n, x) => n + x.length, 0), open: list.some((x) => x.open) || undefined });
    for (const storey of [...[...model.storeyIds].reverse(), '']) {
      const rooms = tree.get(storey);
      if (!rooms) continue;
      el.append(h('section', {}, h('div', { class: 'section-head' }, h('h3', {}, storey ? model.storeyName(storey, lang) : t.outdoors), h('small', {}, sum([...rooms.values()].flat()))),
        ...[...rooms].sort((a, b) => Number(a[0] === null) - Number(b[0] === null)).map(([room, lines]) => {
          const list = h('ul', { class: 'items' });
          const box = h('details', { class: 'room-lines' }, h('summary', {}, icon('chevron', 12), h('span', { class: 'grow' }, !storey ? t.lines : room === null ? t.outsideRooms : model.roomName(room, lang)), h('small', {}, `${lines.length} · ${sum(lines)}`)), list);
          box.addEventListener('toggle', () => {
            if (!box.open || list.childElementCount) return;
            list.append(...lines.sort((a, b) => b.length - a.length).map((x) => h('li', {}, h('button', { class: 'item', onclick: () => actions.select(x.id) },
              h('span', { class: 'swatch', style: `background:${swatch(model, x.id)}` }), h('span', { class: 'grow' }, lineName(model, x.id, lang)), h('small', {}, meters(x))))));
          });
          return box;
        })));
    }
  };
  return { el, update };
}

/** "Cold water → Washbasin Bathroom": what a line is for says more than its id. */
export function lineName(model: Model, id: string, lang: Lang): string {
  const e = model.entities.get(id);
  if (e?.kind !== 'segment') return model.label(id, lang);
  return `${model.name(e.system!, lang)} → ${model.label(nodeOf(e.data.to), lang)}`;
}
