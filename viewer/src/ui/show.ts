import { dict, type Lang } from '../i18n.ts';
import type { Model } from '../model.ts';
import type { Around, Ceiling, PlanShown } from '../state.ts';
import { h, icon, type IconName } from './dom.ts';

/** What is seen now, which is not always what was chosen last. */
export interface Shown {
  roof: boolean;
  furniture: boolean;
  /** Why there is no roof, or no furniture, to switch on now; empty when there is. */
  noRoof: string;
  noFurniture: string;
  names: boolean;
  ceiling: Ceiling;
  /** Storeys without recorded beams have none to show. Empty where a ceiling cannot be looked at from above. */
  ceilings: Ceiling[];
  /** Why there is no choice of a ceiling now. */
  note: string;
  around: Around;
  plan: PlanShown;
  /** Something is switched off that is normally there. */
  less: boolean;
}

export interface ShowActions {
  roof(): void;
  furniture(): void;
  names(): void;
  ceiling(value: Ceiling): void;
  around(value: Around): void;
  plan(value: PlanShown): void;
  layers(): void;
  everything(): void;
}

export interface ShowCard {
  el: HTMLElement;
  update(shown: Shown): void;
}

export const hasPlan = (model: Model): boolean =>
  [...model.entities.values()].some((e) => e.status.state === 'planned' || (e.kind === 'room' && [...e.data.floor.layers, ...e.data.ceiling.layers].some((l) => l.state === 'planned')));
export const hasFurniture = (model: Model): boolean => model.groups.includes('furniture');

/** The card of the button "Show": what is there and what is not, one line each. Everything acts at once. */
export function showCard(model: Model, lang: Lang, actions: ShowActions): ShowCard {
  const t = dict[lang];
  const updates: ((s: Shown) => void)[] = [];
  const toggle = (label: string, keys: string, on: (s: Shown) => boolean, run: () => void, why?: (s: Shown) => string) => {
    const b = h('button', { class: 'show-row', role: 'switch', 'aria-label': label, 'aria-keyshortcuts': keys, onclick: run }, h('span', {}, label), h('kbd', {}, keys), h('span', { class: 'switch' }));
    const note = h('small', { class: 'show-note', hidden: true });
    updates.push((s) => {
      b.setAttribute('aria-checked', String(on(s)));
      note.textContent = why?.(s) ?? '';
      note.hidden = !note.textContent;
      b.disabled = !note.hidden;
    });
    return [b, note];
  };
  const choice = <T extends string>(label: string, keys: string, options: [T, string][], value: (s: Shown) => T, set: (v: T) => void, allowed?: (s: Shown) => T[]) => {
    const buttons = options.map(([v, text]) => h('button', { role: 'radio', onclick: () => set(v) }, text));
    // One stop for Tab, the arrow keys choose, as in every group of this kind.
    const onkeydown = (e: KeyboardEvent) => {
      const step = { ArrowRight: 1, ArrowDown: 1, ArrowLeft: -1, ArrowUp: -1 }[e.key];
      const open = buttons.filter((b) => !b.hidden && !b.disabled);
      const at = open.indexOf(e.target as HTMLButtonElement);
      if (!step || at < 0) return;
      e.preventDefault();
      const next = open[(at + step + open.length) % open.length];
      next.click();
      next.focus();
    };
    const note = h('small', { class: 'show-note', hidden: true });
    const el = h('div', { class: 'show-row' }, h('span', {}, label), keys ? h('kbd', {}, keys) : null,
      h('div', { class: 'segmented', role: 'radiogroup', 'aria-label': label, onkeydown }, ...buttons));
    updates.push((s) => {
      const now = value(s);
      const some = allowed?.(s);
      buttons.forEach((b, i) => {
        const v = options[i][0];
        b.hidden = !!some?.length && !some.includes(v);
        b.disabled = some?.length === 0;
        b.setAttribute('aria-checked', String(v === now));
        b.tabIndex = v === now ? 0 : -1;
      });
      note.hidden = some?.length !== 0;
      note.textContent = s.note;
    });
    return [el, note];
  };
  const again = h('button', { class: 'text-btn', onclick: actions.everything }, t.show.again);
  updates.push((s) => (again.hidden = !s.less));
  const el = h('div', { class: 'pop card', role: 'group', 'aria-label': t.show.title, hidden: true },
    ...(model.geo.roofs.length ? toggle(t.show.roof, 'C', (s) => s.roof, actions.roof, (s) => s.noRoof) : []),
    ...(hasFurniture(model) ? toggle(t.groups.furniture, 'T', (s) => s.furniture, actions.furniture, (s) => s.noFurniture) : []),
    ...toggle(t.show.names, 'N', (s) => s.names, actions.names),
    ...choice<Ceiling>(t.show.ceiling, 'K', [['off', t.show.off], ['beams', t.show.beams], ['whole', t.show.whole]], (s) => s.ceiling, actions.ceiling, (s) => s.ceilings),
    ...(model.geo.around?.length ? choice<Around>(t.show.around, 'U', [['off', t.show.off], ['faint', t.show.faint], ['solid', t.show.solid]], (s) => s.around, actions.around) : []),
    ...(hasPlan(model) ? choice<PlanShown>(t.plan, '', [['existing', t.planModes.existing], ['both', t.planModes.both], ['planned', t.planModes.planned]], (s) => s.plan, actions.plan) : []),
    h('div', { class: 'show-foot' }, h('button', { class: 'text-btn', onclick: actions.layers }, t.show.layers), again));
  return { el, update: (s) => updates.forEach((u) => u(s)) };
}

export interface MoreItem {
  icon: IconName;
  /** The word that stands below the icon in the bar, and what it does. */
  word: string;
  text: string;
  keys: string;
  run: () => void;
  /** Stands in the bar where there is room, and here on a phone. */
  slim?: boolean;
}

/** The card of the button "More". */
export function moreCard<K extends string>(lang: Lang, items: [K, MoreItem][]): { el: HTMLElement; buttons: Map<K, HTMLButtonElement> } {
  const buttons = new Map(items.map(([key, x]) => [key, h('button', { class: `more-item${x.slim ? ' slim' : ''}`, 'aria-label': x.word === x.text ? x.word : `${x.word}: ${x.text}`, 'aria-keyshortcuts': x.keys, onclick: x.run },
    icon(x.icon, 18), h('span', { class: 'grow' }, x.word, x.word === x.text ? null : h('small', {}, x.text)), h('kbd', {}, x.keys))]));
  return { el: h('div', { class: 'pop card more', role: 'group', 'aria-label': dict[lang].more, hidden: true }, ...buttons.values()), buttons };
}
