import type { Geometry, P2, P3, Sunshine } from './contract.ts';
import { parseGeometry } from './contract.ts';
import { dict, type Lang } from './i18n.ts';
import { Refusal, type Refused } from './refusal.ts';
import { busy, type Live } from './live.ts';
import { crossedHint } from './shade.ts';
import { inGarden, isOutside, Model, type Trace } from './model.ts';
import { PropertyColors, propertyKeys, propertyName, propertyText, REST } from './properties.ts';
import { Engine, type Hit } from './scene/engine.ts';
import { heightOver } from './scene/parts.ts';
import { aroundShown, gardenShown, planHidden, type Theme, underRoof } from './scene/styles.ts';
import { type Around, type Ceiling, type ColorBy, decodeState, encodeState, initialState, LATHS, type Mode, type PlanShown, planShown, type Scope, scopeShown, type View, type ViewState } from './state.ts';
import css from './styles.css?inline';
import { disciplineGroups } from './disciplines.ts';
import { DISCIPLINE_COLORS, disciplineName, disciplineShort, linesPanel } from './ui/lines.ts';
import { detailPanel } from './ui/detail.ts';
import { h, icon, type IconName } from './ui/dom.ts';
import { type Command, Palette } from './ui/palette.ts';
import { hasFurniture, hasPlan, moreCard, type MoreItem, showCard, type ShowCard } from './ui/show.ts';
import { colorKey, type LayersPanel, layersPanel, treePanel } from './ui/side.ts';
import { Format, type Unit } from './units.ts';

/** Runtime state of one element, set from outside, e.g. by a Home Assistant card. */
export interface ElementState {
  /** Luminaire lit or not. */
  on?: boolean;
  /** Door or window open or closed. */
  open?: boolean;
  /** Any CSS hex colour, e.g. a temperature; null returns to the material. */
  color?: string | null;
}

/** Small memory of this browser; storage can be blocked in an iframe. */
const remembered = (key: string): string | null => {
  try {
    return localStorage.getItem(`nosquare.${key}`);
  } catch {
    return null;
  }
};
const remember = (key: string, value: string) => {
  try {
    localStorage.setItem(`nosquare.${key}`, value);
  } catch {
    // then the words simply stay
  }
};
type Tool = 'measure' | 'demo' | null;
/** What stands above the toolbar when one of its two buttons is pressed. */
type Card = 'show' | 'more';
type More = 'xray' | 'dims' | 'measure' | 'wire' | 'controls' | 'demo' | 'shutters' | 'home';
/** Tells a hand on the keyboard from one on the screen; after Tab into an iframe only the release arrives. */
const INPUT = ['keydown', 'keyup', 'pointerdown'] as const;
const RELEASE = ['click', 'pointerup', 'pointercancel'] as const;

/** A constructed style sheet works under a content policy without 'unsafe-inline'; a <style> element does not. */
let sheet: CSSStyleSheet | null = null;
const styled = (root: ShadowRoot): ShadowRoot => {
  if (!sheet) {
    sheet = new CSSStyleSheet();
    sheet.replaceSync(css);
  }
  root.adoptedStyleSheets = [sheet];
  return root;
};

/**
 * <nosquare-viewer src="geometry.json">: read-only 3D view of a building.
 *
 * Attributes: src, lang (en|de), theme (light|dark|auto), units (m|cm), embed, view (URL parameters of a view), full-href,
 * sun (address of the shade on planned solar panels; asked for when there are any),
 * walls-href (address of a drawing of the walls of a room; the id of the room is added),
 * panels-href (address of the drawing of a field of solar panels; its id is added),
 * roof-href (address of the page with the layers of a roof; the id of the roof is added),
 * place (x,y,radius in mm, or empty: somebody chooses a place on the plot), still (a picture; what is inside the element
 * shows until it is there, and stays when there is none).
 * Slot `building`: an own control for choosing the building.
 * Events (bubbling, composed): nosquare-ready, nosquare-select {id, kind}, nosquare-view {view}, nosquare-toggle {id, on},
 * nosquare-place {x, y, sigma}, nosquare-settings {lang, theme, units}, nosquare-error {message, problems, trace}.
 */
export class NosquareViewer extends HTMLElement {
  static observedAttributes = ['src', 'lang', 'theme', 'units', 'embed', 'view', 'full-href', 'place', 'still', 'sun'];

  private readonly root = styled(this.attachShadow({ mode: 'open' }));
  private engine: Engine | null = null;
  private model: Model | null = null;
  private state: ViewState = initialState();
  private tool: Tool = null;
  private scope: 'run' | 'path' = 'run';
  /** Where in the garden somebody clicked, mm. */
  private spot: P3 | null = null;
  private trace: Trace | null = null;
  private side: 'tree' | 'lines' | 'layers' = 'tree';
  private sideOpen = false;
  private sectionOpen = false;
  /** The card that is open above the toolbar. */
  private card: Card | null = null;
  /** What had the focus before, for the way back. */
  private opener: HTMLElement | null = null;
  /** The plan made the walls see-through, and nobody has chosen a display since. */
  private planXray = false;
  private language: Lang = 'en';
  private unit: Unit = 'm';
  private load = 0;
  private ui: Ui | null = null;
  private toastTimer = 0;
  private now: Live | null = null;
  /** Shade on the planned panels of the building that is shown; null when nobody can say it here. */
  private sunshine: Sunshine | 'waiting' | 'failed' | null = null;
  private readonly dark = matchMedia('(prefers-color-scheme: dark)');
  private readonly calm = matchMedia('(prefers-reduced-motion: reduce)');
  private readonly onScheme = () => this.applyTheme();
  /** The ring around the 3D view is for the keyboard. A browser also draws it when a script moves the focus after a tap. */
  private keys = false;
  private readonly onInput = (e: Event) => {
    this.keys = e.type !== 'pointerdown';
    this.root.querySelector('.root')?.classList.toggle('keys', this.keys);
  };
  /** A button of the card is held down. A new card in its place would swallow the click, so it waits until the click is through. */
  private held = false;
  private waiting = false;
  private releasing = 0;
  private readonly onRelease = (e: Event) => {
    if (!this.held) return;
    clearTimeout(this.releasing);
    const release = () => {
      this.held = false;
      if (this.waiting) this.renderDetail();
    };
    this.releasing = window.setTimeout(release, 300); // after a tap the click comes a little later
    if (e.type === 'click') this.held = false; // what it does is shown at once
  };
  private readonly onCalm = () => this.engine && (this.engine.reducedMotion = this.calm.matches);

  connectedCallback() {
    this.dark.addEventListener('change', this.onScheme);
    this.calm.addEventListener('change', this.onCalm);
    for (const type of INPUT) addEventListener(type, this.onInput, true);
    for (const type of RELEASE) addEventListener(type, this.onRelease, true);
    if (this.model && !this.engine) this.build();
    else if (!this.model) this.fetchSource();
  }
  disconnectedCallback() {
    this.dark.removeEventListener('change', this.onScheme);
    this.calm.removeEventListener('change', this.onCalm);
    for (const type of INPUT) removeEventListener(type, this.onInput, true);
    for (const type of RELEASE) removeEventListener(type, this.onRelease, true);
    this.held = this.waiting = false;
    this.teardown();
  }
  attributeChangedCallback(name: string, before: string | null, now: string | null) {
    if (before === now) return;
    if (name === 'lang') this.language = now?.startsWith('de') ? 'de' : 'en';
    if (name === 'units') this.unit = now === 'cm' ? 'cm' : 'm';
    if (!this.isConnected) return;
    if (name === 'src') this.fetchSource();
    else if (name === 'theme') this.applyTheme();
    else if (name === 'sun') this.model && this.fetchSun();
    else if (name === 'view') this.view = now ?? '';
    else if (name === 'place' && before !== null && now !== null) this.showPlace();
    else if (this.model) this.build();
  }

  // Public API -------------------------------------------------------------------------------------------------------

  /** Shows a building that is already in memory. */
  set data(data: unknown) {
    this.load++;
    this.show(parseGeometry(data));
  }
  /** Current view as URL parameters, the same text a deep link carries. */
  get view(): string {
    // What is on or open now is for this screen only, not for a link or the history of the browser.
    return this.model ? encodeState(this.now ? { ...this.state, mark: [] } : this.state, this.model) : (this.getAttribute('view') ?? '');
  }
  set view(text: string) {
    if (!this.model) return;
    if (/(^|[#&])group=/.test(text)) this.openLines();
    this.setState(decodeState(text, this.model), { camera: true });
  }
  select(id: string | null) {
    this.patch({ sel: id });
  }
  /** Lets these objects stand out and everything else step back; an empty list ends it. Returns how many there are. */
  mark(ids: string[]): number {
    const { model } = this;
    if (!model) return 0;
    const mark = [...new Set(ids)].filter((id) => model.entities.has(id));
    const storey = this.outer;
    const stays = mark.every((id) => (model.entities.get(id)!.storey ?? storey) === storey);
    const view = this.state.view === 'walk' ? 'orbit' : this.state.view;
    this.patch({ mark, sel: null, room: null, view, storey: stays ? storey : null });
    return mark.length;
  }
  focusRoom(id: string | null) {
    this.patch({ room: id, storey: id ? (this.model?.entities.get(id)?.storey ?? null) : this.state.storey, sel: id, cam: null }, true);
  }
  setElementState(id: string, s: ElementState) {
    const e = this.engine;
    if (!e || !this.model?.entities.has(id)) return false;
    if (s.on !== undefined) s.on ? e.lit.add(id) : e.lit.delete(id);
    const { color, open } = { ...e.overrides.get(id), ...s };
    if (color || open !== undefined) e.overrides.set(id, { color: color ?? undefined, open });
    else e.overrides.delete(id);
    e.restyle();
    if (this.state.sel) this.renderDetail();
    return true;
  }
  /**
   * Shows present states of a home, or none with null. While they are shown, nothing can be switched in the view: it
   * would look as if the lamp in the room had been switched too.
   */
  set live(live: Live | null) {
    const before = this.now;
    if (before && JSON.stringify(before) === JSON.stringify(live)) return;
    this.now = live;
    this.applyLive(before);
  }
  get live(): Live | null {
    return this.now;
  }
  private applyLive(before: Live | null = null) {
    const { engine, now } = this;
    if (!engine) return;
    for (const { id } of before?.states ?? []) {
      engine.lit.delete(id);
      engine.overrides.delete(id);
    }
    engine.live = new Map((now?.states ?? []).map((s) => [s.id, s]));
    for (const s of engine.live.values()) {
      if (s.on) engine.lit.add(s.id);
      if (s.open !== undefined) engine.overrides.set(s.id, { open: s.open });
    }
    if (now && this.tool === 'demo') this.tool = null;
    engine.restyle();
    this.renderDetail();
    this.render(false);
  }
  /** Ids and names, for wiring up states. */
  listElements(kind?: string): { id: string; kind: string; type: string; name: string }[] {
    const { model } = this;
    return model ? [...model.entities.values()].filter((e) => !kind || e.kind === kind).map((e) => ({ id: e.id, kind: e.kind, type: e.type, name: model.label(e.id, this.language) })) : [];
  }
  snapshot(): string | null {
    return this.engine?.snapshot() ?? null;
  }
  get stats() {
    return this.engine?.info ?? null;
  }

  // Loading ----------------------------------------------------------------------------------------------------------

  private async fetchSource() {
    const src = this.getAttribute('src');
    if (!src) return;
    const run = ++this.load;
    this.message(dict[this.language].loading);
    try {
      const response = await fetch(src);
      if (!response.ok) throw await Refusal.of(response);
      const data = parseGeometry(await response.json());
      if (run === this.load) this.show(data);
    } catch (error) {
      if (run !== this.load) return;
      const detail = error instanceof Error ? error.message : String(error);
      const { problems = [], trace, broken } = error instanceof Refusal ? error : {};
      this.message(dict[this.language].loadError, detail, broken ? this.wayOut(problems, trace) : []);
      this.emit('nosquare-error', { message: detail, problems, trace: trace ?? null });
    }
  }
  private show(geo: Geometry) {
    this.model = new Model(geo);
    const view = this.getAttribute('view') ?? '';
    // A picture without a view shows the building, and a place is chosen on the plot.
    this.state = view || !(this.hasAttribute('still') || this.hasAttribute('place')) ? decodeState(view, this.model) : initialState();
    this.tool = null;
    this.trace = null;
    this.sunshine = null;
    if (this.isConnected) this.build();
    this.fetchSun();
  }
  /** Asks how much sun the planned panels lose. The building is there meanwhile. */
  private async fetchSun() {
    const [address, run] = [this.getAttribute('sun'), this.load];
    if (!address || this.hasAttribute('still') || !this.model?.geo.solar?.some((f) => f.state === 'planned')) return;
    const take = (sun: Sunshine | 'waiting' | 'failed') => {
      if (run !== this.load || address !== this.getAttribute('sun')) return;
      this.sunshine = sun;
      this.showSun();
      this.render(true);
    };
    take('waiting');
    take(await fetch(address).then(async (answer) => (answer.ok ? ((await answer.json()) as Sunshine) : 'failed')).catch(() => 'failed' as const));
  }
  private showSun() {
    const { engine, sunshine } = this;
    if (!engine) return;
    const fields = sunshine && typeof sunshine === 'object' ? (sunshine.fields ?? []) : [];
    engine.shaded = new Set(fields.flatMap((f) => f.shaded.map((p) => `${f.id} ${p.row},${p.column}`)));
    engine.restyle();
  }
  /** What stopped the computing and what somebody can do about it. */
  private wayOut(problems: Refused[], trace?: string): Node[] {
    const t = dict[this.language].unreadable;
    const places = [...new Set(problems.map((p) => p.place).filter(Boolean))].slice(0, 3);
    return [
      ...problems.slice(0, 3).map((p) => h('p', {}, h('code', {}, p.place ? `${p.place}: ${p.message}` : p.message))),
      h('p', {}, t.safe),
      h('ul', {}, places.length ? h('li', {}, t.look(places.join(', '))) : null, h('li', {}, t.back), h('li', {}, t.files), trace ? h('li', {}, `${t.report} `, h('code', {}, trace)) : null),
    ];
  }
  private message(text: string, detail = '', more: Node[] = []) {
    this.teardown();
    if (this.hasAttribute('still')) return this.root.replaceChildren(h('slot'));
    this.root.replaceChildren(h('div', { class: `root ${this.themeName}`, role: 'status' }, h('div', { class: 'message' }, h('p', {}, text), detail ? h('p', { class: 'muted' }, detail) : null, more.length ? h('div', { class: 'way' }, ...more) : null, more.length ? h('slot', { name: 'building' }) : null)));
  }
  private teardown() {
    this.engine?.dispose();
    this.engine = null;
    this.ui = null;
    this.card = null;
  }
  private emit(name: string, detail: unknown) {
    this.dispatchEvent(new CustomEvent(name, { detail, bubbles: true, composed: true }));
  }

  private get themeName(): Theme {
    const t = this.getAttribute('theme');
    return t === 'dark' || t === 'light' ? t : this.dark.matches ? 'dark' : 'light';
  }
  private applyTheme() {
    const root = this.root.querySelector('.root');
    root?.classList.toggle('dark', this.themeName === 'dark');
    root?.classList.toggle('light', this.themeName === 'light');
    if (this.model && this.hasAttribute('still')) return this.build();
    if (!this.engine) return;
    this.engine.theme = this.themeName;
    this.engine.restyle();
    this.refreshOverlay();
  }

  // Building the interface -------------------------------------------------------------------------------------------

  /** Draws the building once and gives the graphics memory back: what stays is an image. */
  private picture(model: Model) {
    this.teardown();
    const stage = h('div', { class: 'stage' }, h('canvas'));
    const root = h('div', { class: `root still ${this.themeName}` }, stage, h('slot'));
    this.root.replaceChildren(root);
    let engine: Engine | null = null;
    try {
      engine = new Engine(stage, stage.querySelector('canvas')!, model);
      engine.theme = this.themeName;
      engine.reducedMotion = true;
      engine.applyState(this.state);
      const edge = Math.min(24, root.clientHeight / 16);
      engine.setInsets({ left: edge, right: edge, top: edge, bottom: edge });
      if (this.state.cam) engine.setCameraMm(this.state.cam);
      else engine.home(false);
      const img = h('img', { src: engine.snapshot(), alt: '', draggable: 'false' });
      root.replaceChildren(img);
      this.emit('nosquare-ready', { building: model.geo.building.id, name: model.geo.building.name });
    } catch {
      this.root.replaceChildren(h('slot'));
      this.emit('nosquare-error', { message: 'webgl' });
    } finally {
      engine?.release();
    }
  }

  private build() {
    const model = this.model!;
    if (this.hasAttribute('still')) return this.picture(model);
    const keep = this.engine ? { lit: this.engine.lit, shut: this.engine.shut, overrides: this.engine.overrides, hidden: this.engine.hidden } : null;
    this.teardown();
    const ui = (this.ui = this.createUi(model));
    this.root.replaceChildren(ui.root);
    try {
      this.engine = new Engine(ui.stage, ui.canvas, model);
    } catch (error) {
      this.message(dict[this.language].noWebgl, error instanceof Error ? error.message : '');
      this.emit('nosquare-error', { message: 'webgl' });
      return;
    }
    const e = this.engine;
    if (keep) Object.assign(e, keep);
    e.theme = this.themeName;
    e.reducedMotion = this.calm.matches;
    this.showSun();
    ui.stage.append(e.overlay.root);
    const { north } = ui;
    const degrees = model.geo.building.north_deg;
    if (north && degrees !== null) e.onFrame = () => (north.style.rotate = `${e.bearing(degrees).toFixed(3)}rad`);
    e.onCamera = () => {
      if (this.state.view === 'walk') return;
      this.state = { ...this.state, cam: e.cameraMm };
      this.announceView();
    };
    this.bindCanvas(ui.canvas);
    if (/(^|[#&])group=/.test(this.getAttribute('view') ?? '') && !this.hasAttribute('embed')) this.openLines();
    this.setState(this.state, { camera: true, animate: false });
    if (this.now) this.applyLive(this.now);
    if (this.hasAttribute('place')) this.showPlace(true);
    this.emit('nosquare-ready', { building: model.geo.building.id, name: model.geo.building.name });
  }

  /** Marks the place of the attribute; `near` also moves there. */
  private showPlace(near = false) {
    const { engine } = this;
    if (!engine) return;
    const [x, y, radius] = (this.getAttribute('place') ?? '').split(',').map(Number);
    const at: P2 | null = this.getAttribute('place') && Number.isFinite(x) && Number.isFinite(y) ? [x, y] : null;
    engine.overlay.asking = at && { at, radius: radius || 0 };
    if (at && near) engine.showPlace(at, (radius || 0) + 2500, false);
    this.refreshOverlay();
  }
  private choosePlace(x: number, y: number, pixels: number) {
    const engine = this.engine!;
    const hit = engine.pick(x, y, 0);
    const seen = hit && !isOutside(hit.entity) ? null : engine.groundAt(x, y);
    if (!this.model?.geo.site?.terrain.facets.length) return; // there is no ground to tap, here or anywhere
    if (!seen) return this.toast(dict[this.language].choosePlace);
    this.ui!.toast.hidden = true;
    const [px, py] = seen.at.map(Math.round);
    this.setAttribute('place', `${px},${py}`);
    this.emit('nosquare-place', { x: px, y: py, sigma: Math.ceil((pixels * seen.pixel) / 10) * 10 });
  }

  private createUi(model: Model): Ui {
    const t = dict[this.language];
    const embed = this.hasAttribute('embed');
    const format = new Format(this.unit, this.language);
    const button = (name: IconName, label: string, run: () => void, keys = '') => h('button', { class: 'icon-btn', 'aria-label': label, 'aria-keyshortcuts': keys || null, 'data-tip': label, 'data-keys': keys || null, onclick: run }, icon(name, 18));
    /** Button of the toolbar: with a word below the icon where there is room or while the toolbar is new. */
    const tool = (name: IconName, short: keyof typeof t.short, label: string, run: () => void, keys: string) => {
      const b = button(name, label, () => { this.learned(); run(); }, keys);
      b.append(h('span', { class: 'word' }, t.short[short]));
      return b;
    };
    const canvas = h('canvas', { tabindex: '0', role: 'application', 'aria-label': t.canvas });
    const stage = h('div', { class: 'stage' }, canvas);

    const storeys = h('div', { class: 'segmented storeys', role: 'radiogroup', 'aria-label': t.storeys });
    const storeyButtons = new Map<string | null, HTMLButtonElement>();
    for (const id of [null, ...model.storeyIds]) {
      const b = h('button', { role: 'radio', 'data-tip': id === null ? t.whole : null, title: id === null ? null : model.storeyName(id, this.language), onclick: () => this.showStorey(id) }, id === null ? t.all : model.storeyName(id, this.language));
      storeyButtons.set(id, b);
      storeys.append(b);
    }
    const explode = button('explode', t.explodeHint, () => this.patch({ explode: !this.state.explode, storey: null, room: null, cam: null, view: 'orbit' }, true), 'X');
    const scopes = new Map((['house', 'all', 'plot'] as const).map((x) => [x, h('button', { role: 'radio', onclick: () => this.setScope(x) }, t.scopes[x])]));
    const earth = button('earth', t.earthHint, () => this.toggleEarth(), 'G');
    const plot = model.geo.site ? h('div', { class: 'group card plot' }, h('div', { class: 'segmented storeys', role: 'radiogroup', 'aria-label': t.scope }, ...scopes.values()), earth) : null;
    const crumb = h('button', { class: 'crumb', onclick: () => this.leaveRoom() });
    const front = h('button', { class: 'chip', 'data-tip': t.frontHint, 'data-keys': 'F', 'aria-keyshortcuts': 'F', onclick: () => this.toggleFront() }, icon('front', 14), t.front);
    const focus = h('div', { class: 'focus', hidden: true }, crumb, front);

    const menu = button('menu', t.menu, () => this.toggleSide(), 'B');
    const search = h('button', { class: 'search-btn', onclick: () => this.openPalette(), 'aria-label': t.search, 'data-tip': t.search, 'data-keys': 'Ctrl K' }, icon('search'), h('span', {}, t.search), h('kbd', {}, 'Ctrl K'));
    const settings = h('div', { class: 'group card' },
      h('button', { class: 'icon-btn text', 'data-tip': t.units, 'aria-label': `${t.units}: ${this.unit}`, onclick: () => this.setting('units', this.unit === 'm' ? 'cm' : 'm') }, this.unit),
      h('button', { class: 'icon-btn text', 'data-tip': t.language, 'aria-label': t.language, lang: this.language === 'de' ? 'en' : 'de', onclick: () => this.setting('lang', this.language === 'de' ? 'en' : 'de') }, this.language === 'de' ? 'EN' : 'DE'),
      button('sun', t.theme, () => this.setting('theme', this.themeName === 'dark' ? 'light' : 'dark')),
      button('link', t.copyLink, () => this.copyLink()));

    const views: Record<View, HTMLButtonElement> = {
      orbit: tool('orbit', 'orbit', t.orbit, () => this.setView('orbit'), '1'),
      top: tool('top', 'top', t.top, () => this.setView('top'), '2'),
      walk: tool('walk', 'walk', t.walk, () => this.setView('walk'), '3'),
    };
    const modes: Ui['modes'] = {
      solid: tool('solid', 'solid', t.solid, () => this.patch({ mode: 'solid' }), '4'),
      xray: tool('xray', 'xray', t.xray, () => this.patch({ mode: 'xray' }), '5'),
    };
    for (const b of [...Object.values(views), ...Object.values(modes)]) b.setAttribute('role', 'radio');
    const toggles = {
      cover: tool('cover', 'cover', t.cover, () => this.toggleRoof(), 'C'),
      furniture: tool('sofa', 'furniture', t.groups.furniture, () => this.toggleFurniture(), 'T'),
      section: tool('section', 'section', t.section, () => this.toggleSection(), 'V'),
      dims: tool('dims', 'dims', t.dimsHint, () => this.toggleDims(), 'M'),
      measure: tool('ruler', 'measure', t.measure, () => this.setTool('measure'), 'L'),
    };
    const reset = tool('home', 'home', t.home, () => this.goHome(), 'H');
    const cards: Record<Card, HTMLButtonElement> = { show: tool('eye', 'show', t.show.title, () => this.openCard('show'), 'S'), more: tool('more', 'more', t.more, () => this.openCard('more'), '') };
    for (const b of Object.values(cards)) b.setAttribute('aria-expanded', 'false');
    // On a phone the bar holds six buttons; those of the class have their place in one of the two cards there.
    for (const b of [toggles.cover, toggles.furniture]) b.classList.add('extra', 'wide');
    for (const b of [toggles.dims, toggles.measure, reset]) b.classList.add('wide');
    const show = showCard(model, this.language, {
      roof: () => this.toggleRoof(), furniture: () => this.toggleFurniture(), names: () => this.toggleNames(), ceiling: (v) => this.setCeiling(v), around: (v) => this.setAround(v), plan: (v) => this.setPlan(v),
      layers: () => this.openLayers(), everything: () => this.showEverything(),
    });
    /** The result of what stands under "More" is in the picture: the card makes room for it. */
    const item = (name: IconName, word: keyof typeof t.short, text: string, keys: string, run: () => void, slim = false): MoreItem => ({ icon: name, word: t.short[word], text, keys, slim, run: () => { this.closeCard(); run(); } });
    const hasLamps = [...model.entities.keys()].some((id) => model.isLamp(id));
    const more = moreCard<More>(this.language, [
      ['xray', item('xray', 'xray', t.xray, '5', () => this.patch({ mode: this.state.mode === 'xray' ? 'solid' : 'xray' }), true)],
      ['dims', item('dims', 'dims', t.dimsHint, 'M', () => this.toggleDims(), true)],
      ['measure', item('ruler', 'measure', t.measure, 'L', () => this.setTool('measure'), true)],
      ['wire', item('wire', 'wire', t.wire, '6', () => this.patch({ mode: this.state.mode === 'wire' ? 'solid' : 'wire' }))],
      ...(model.controls.length ? [['controls', item('relation', 'controls', t.controlsHint, 'R', () => this.patch({ controls: !this.state.controls }))] as [More, MoreItem]] : []),
      ...(hasLamps ? [['demo', item('lamp', 'demo', t.demo, 'O', () => this.setTool('demo'))] as [More, MoreItem]] : []),
      ...(model.shutters.length ? [['shutters', item('shutter', 'shutters', t.shutter.all, 'J', () => this.toggleAllShutters())] as [More, MoreItem]] : []),
      ['home', item('home', 'home', t.home, 'H', () => this.goHome(), true)],
    ]);
    const sep = (of = '') => h('span', { class: `sep ${of}` });
    const dock = h('div', { class: 'dock card', role: 'toolbar', 'aria-label': t.view },
      h('div', { class: 'group', role: 'radiogroup', 'aria-label': t.view }, views.orbit, views.top, embed ? null : views.walk), sep(),
      h('div', { class: 'group extra wide', role: 'radiogroup', 'aria-label': t.display }, modes.solid, modes.xray), sep('extra wide'),
      ...(embed ? [h('div', { class: 'group' }, model.geo.roofs.length ? toggles.cover : null, reset)] : [
        h('div', { class: 'group' }, model.geo.roofs.length ? toggles.cover : null, hasFurniture(model) ? toggles.furniture : null, cards.show), sep('wide'),
        h('div', { class: 'group' }, toggles.section, toggles.dims, toggles.measure), sep('wide'),
        h('div', { class: 'group' }, cards.more, reset),
      ]));

    const tree = treePanel(model, this.language, {
      select: (id) => this.reveal(id), focus: (id) => this.focusRoom(id), storey: (id) => this.showStorey(id), patch: (p) => this.patch(p), only: (ids) => this.onlySystems(ids), scope: (scope) => this.setScope(scope), plan: (v) => this.setPlan(v),
    });
    const layers = layersPanel(model, this.language, format, {
      select: (id) => this.reveal(id), focus: (id) => this.focusRoom(id), storey: (id) => this.showStorey(id), patch: (p) => this.patch(p), only: (ids) => this.onlySystems(ids), scope: (scope) => this.setScope(scope), plan: (v) => this.setPlan(v),
    });
    const lines = linesPanel(model, this.language, format, { select: (id) => this.reveal(id), systems: (ids) => this.chooseSystems(ids) });
    const groups = disciplineGroups(model);
    const chips = new Map([...groups].map(([d, ids]) => [d, h('button', {
      class: 'chip', 'aria-pressed': 'false', 'data-tip': disciplineName(d, this.language), onclick: () => this.toggleDiscipline(ids),
    }, h('span', { class: 'swatch', style: `background:${DISCIPLINE_COLORS[d] ?? '#71717a'}` }), disciplineShort(d, this.language))]));
    const tab = (key: 'tree' | 'lines' | 'layers', label: string) => h('button', { role: 'tab', 'aria-selected': String(this.side === key), onclick: () => { this.side = key; this.renderSide(); } }, label);
    const tabs = { tree: tab('tree', t.structure), lines: tab('lines', t.lines), layers: tab('layers', t.layers) };
    const side = h('aside', { class: 'side card', 'aria-label': t.menu, hidden: true },
      h('header', {}, h('div', { class: 'grow' }, h('p', { class: 'eyebrow' }, t.structure), h('h2', {}, model.name(model.geo.building, this.language))), button('close', t.close, () => this.toggleSide())),
      h('div', { class: 'segmented tabs', role: 'tablist' }, tabs.tree, groups.size ? tabs.lines : null, tabs.layers), h('div', { class: 'scroll' }, tree, lines.el, layers.el));
    const detail = h('aside', { class: 'detail card', 'aria-label': t.details, hidden: true });
    detail.addEventListener('pointerdown', () => { clearTimeout(this.releasing); this.held = true; });
    const section = this.createSection(model, format);
    const hint = h('div', { class: 'hint card', hidden: true, role: 'status' });
    const toast = h('div', { class: 'toast card', hidden: true, role: 'status' });
    const palette = new Palette(this.language);
    // For the page around it, e.g. a list of buildings; moves into the panel when there is no room at the top.
    const slot = h('slot', { name: 'building' });
    const north = model.geo.building.north_deg === null ? null : h('div', { class: 'north', title: t.north, 'aria-label': t.north }, 'N');
    const full = this.getAttribute('full-href');
    const colors = h('div', { class: 'colors card', role: 'status', hidden: true }, h('b'), h('div', { class: 'legend' }),
      h('button', { class: 'reset', onclick: () => this.patch({ color: 'natural' }) }, t.naturalAgain, h('kbd', {}, 'Esc')));
    const live = h('button', { class: 'chip live', hidden: true, 'data-tip': t.live.show, onclick: () => this.showBusy() });
    const centre = h('div', { class: 'centre' }, h('div', { class: 'shown' }, model.storeyIds.length > 1 ? h('div', { class: 'group card' }, storeys, explode) : null, plot),
      chips.size && !embed ? h('div', { class: 'chips', role: 'group', 'aria-label': t.disciplinesTitle }, ...chips.values()) : null, live, focus, colors);
    const tip = h('div', { class: 'tip', hidden: true, 'aria-hidden': 'true' });
    const root = h('div', { class: `root ${this.themeName}${embed ? ' embed' : ''}${this.keys ? ' keys' : ''}${this.hasAttribute('place') ? ' choosing' : ''}${Number(remembered('tools')) < 3 ? ' new' : ''}`, onkeydown: (e: KeyboardEvent) => this.shortcut(e) },
      stage,
      h('div', { class: 'top' },
        embed ? h('span') : h('div', { class: 'group start' }, h('div', { class: 'group card' }, menu), search, slot),
        centre,
        embed ? (full ? h('a', { class: 'card open-full', href: full, target: window === window.top && matchMedia('(max-width: 760px)').matches ? null : '_blank', rel: 'noopener', 'data-tip': t.openFull, 'aria-label': t.openFull }, icon('full', 18)) : h('span')) : settings),
      side, detail, h('div', { class: 'bottom' }, hint, section.el, show.el, more.el, dock), toast, north, palette.dialog, tip);
    this.bindTips(root, tip);
    return { root, stage, canvas, storeyButtons, explode, scopes, earth, focus, crumb, front, menu, views, modes, toggles, cards, show, more, tree, layers, lines, chips, groups, tabs, side, detail, section, hint, toast, palette, slot, dock, centre, colors, live, north, format };
  }

  /** After three uses the words below the icons go where space is short. */
  private learned() {
    const n = Number(remembered('tools')) + 1;
    if (n > 3) return;
    remember('tools', String(n));
    if (n === 3) this.ui?.root.classList.remove('new');
    this.updateInsets();
  }
  /** Tooltips with the shortcut, for the mouse and for keyboard focus. Touch screens have the words instead. */
  private bindTips(root: HTMLElement, tip: HTMLElement) {
    let timer = 0;
    const hide = () => {
      clearTimeout(timer);
      tip.hidden = true;
    };
    const show = (el: HTMLElement) => {
      tip.replaceChildren(el.dataset.tip!, ...(el.dataset.keys ? [h('kbd', {}, el.dataset.keys)] : []));
      tip.hidden = false;
      const [r, a] = [root.getBoundingClientRect(), el.getBoundingClientRect()];
      const above = a.top - r.top > r.height / 2;
      const x = a.left - r.left + a.width / 2 - tip.offsetWidth / 2;
      tip.style.left = `${Math.max(6, Math.min(r.width - tip.offsetWidth - 6, x))}px`;
      tip.style.top = `${above ? a.top - r.top - tip.offsetHeight - 8 : a.bottom - r.top + 8}px`;
    };
    const target = (e: Event) => (e.target as Element).closest<HTMLElement>('[data-tip]');
    root.addEventListener('pointerover', (e) => {
      if (e.pointerType === 'touch') return;
      const el = target(e);
      const open = !tip.hidden;
      hide();
      if (el) timer = window.setTimeout(() => show(el), open ? 0 : 350);
    });
    root.addEventListener('pointerleave', hide);
    root.addEventListener('pointerdown', hide);
    root.addEventListener('focusin', (e) => {
      const el = target(e);
      hide();
      if (el?.matches(':focus-visible')) show(el);
    });
    root.addEventListener('focusout', hide);
    root.addEventListener('keydown', hide);
  }

  private createSection(model: Model, format: Format) {
    const t = dict[this.language];
    const [lo, hi] = model.geo.building.bbox;
    const slider = (label: string, oninput: (v: number) => void) => h('input', { type: 'range', step: '10', 'aria-label': label, oninput: (e: Event) => oninput(Number((e.target as HTMLInputElement).value)) });
    const z = slider(t.sectionZ, (v) => this.patch({ cutZ: v }));
    const v = slider(t.sectionV, (at) => this.patch({ cutV: { ...(this.state.cutV ?? { axis: 'y', flip: false }), at } }));
    const zOn = h('input', { type: 'checkbox', onchange: () => this.patch({ cutZ: zOn.checked ? this.defaultCut() : null }, this.state.cam === null) });
    const vOn = h('input', { type: 'checkbox', onchange: () => this.patch({ cutV: vOn.checked ? { axis: 'y', at: (lo[1] + hi[1]) / 2 - 150, flip: false } : null }, this.state.cam === null) });
    const zOut = h('output', {});
    const vOut = h('output', {});
    const axis = h('button', { class: 'text-btn', onclick: () => {
      const next = this.state.cutV?.axis === 'x' ? 'y' : 'x';
      const k = next === 'x' ? 0 : 1;
      this.patch({ cutV: { axis: next, at: (lo[k] + hi[k]) / 2 - 150, flip: this.state.cutV?.flip ?? false } }, this.state.cam === null);
    } });
    const flip = h('button', { class: 'icon-btn small', 'data-tip': t.flip, 'aria-label': t.flip, onclick: () => this.state.cutV && this.patch({ cutV: { ...this.state.cutV, flip: !this.state.cutV.flip } }, this.state.cam === null) }, icon('flip'));
    const el = h('div', { class: 'section-bar card', hidden: true },
      h('div', { class: 'section-row' }, h('label', { class: 'check' }, zOn, h('span', {}, t.sectionZ)), z, zOut),
      h('div', { class: 'section-row' }, h('label', { class: 'check' }, vOn, h('span', {}, t.sectionV)), v, vOut, axis, flip));
    const update = (s: ViewState) => {
      el.hidden = !this.sectionOpen;
      zOn.checked = s.cutZ !== null;
      vOn.checked = s.cutV !== null;
      z.disabled = s.cutZ === null;
      v.disabled = axis.disabled = flip.disabled = s.cutV === null;
      const storey = this.shownStorey();
      z.min = String(storey ? 50 : lo[2]);
      z.max = String(storey ? (storey.height?.value ?? hi[2] - (storey.elevation.value ?? 0)) : hi[2]);
      z.value = String(s.cutZ ?? this.defaultCut());
      const k = s.cutV?.axis === 'x' ? 0 : 1;
      v.min = String(lo[k]);
      v.max = String(hi[k]);
      v.value = String(s.cutV?.at ?? (lo[k] + hi[k]) / 2);
      zOut.textContent = s.cutZ === null ? '' : format.length(s.cutZ);
      vOut.textContent = s.cutV === null ? '' : format.length(s.cutV.at - lo[k]);
      axis.textContent = s.cutV?.axis === 'x' ? t.axisX : t.axisY;
    };
    return { el, update };
  }
  private shownStorey() {
    const level = this.engine?.level ?? null;
    return level === null ? undefined : this.model!.storey(this.model!.storeyIds[level]);
  }
  /** One metre above the floor, the usual height of a plan cut; the whole building is cut in its lowest full storey. */
  private defaultCut() {
    return 1100;
  }

  // State ------------------------------------------------------------------------------------------------------------

  /** Changes part of the view. `home` also moves the camera to the automatic view of the new state. */
  private patch(p: Partial<ViewState>, home = false) {
    // A value belongs to one property.
    if (p.mode) this.planXray = false;
    this.setState({ ...this.state, ...(p.color ? { value: null } : {}), ...p }, { home });
  }
  private setState(next: ViewState, opts: { camera?: boolean; animate?: boolean; home?: boolean } = {}) {
    const { engine, model, ui } = this;
    this.state = next;
    if (!engine || !model || !ui) return;
    const before = engine.state;
    if (next.room) next.storey = model.entities.get(next.room)?.storey ?? next.storey;
    if (next.garden && model.order.get(next.storey ?? '') !== model.groundLevel) next.garden = false;
    if (opts.camera) this.planXray = false;
    if (before.sel !== next.sel) {
      if (before.sel && before.mark.includes(before.sel) && !next.mark.includes(next.sel ?? '')) next.mark = []; // the side of a roof that was shown alone
      this.scope = 'run';
      if (next.sel && this.oneSheet) this.closeCard(); // the sheet of the object takes its place
      if (next.sel) engine.hidden.delete(next.sel);
      if (!next.sel) this.spot = null;
      this.emit('nosquare-select', { id: next.sel, kind: next.sel ? model.entities.get(next.sel)?.kind : null });
    }
    this.trace = next.sel ? model.trace(next.sel) : null;
    engine.traced = new Set(this.trace ? (this.scope === 'run' ? this.trace.run : this.trace.path) : []);
    engine.applyState(next);
    const cut = next.cutZ !== null || !!next.cutV;
    if (cut) this.sectionOpen = true;
    else if (opts.camera) this.sectionOpen = false; // a view from outside without a cut
    this.render(before.sel !== next.sel || before.room !== next.room || before.battens !== next.battens || before.rafters !== next.rafters || before.mark !== next.mark || !!opts.camera);
    if (next.view !== 'walk') {
      if (opts.camera && next.cam) engine.setCameraMm(next.cam);
      else if (opts.home || opts.camera || before.view !== next.view) engine.home(opts.animate !== false);
    }
    this.announceView();
  }
  private announceView() {
    if (!this.model) return;
    const full = this.getAttribute('full-href')?.split('#')[0];
    const { view } = this;
    if (full) this.root.querySelector('.open-full')?.setAttribute('href', view ? `${full}#${view}` : full);
    this.emit('nosquare-view', { view });
  }

  /** How to walk, and which storeys are not there because nobody knows how high they lie. */
  private walkHint(): string {
    const { model, language } = this;
    const t = dict[language];
    const [alone, left] = [this.engine?.level ?? null, model!.leftOut];
    const said = alone !== null ? t.walkAlone(model!.storeyName(model!.storeyIds[alone], language)) : left.length ? t.leftOut(left.map((id) => model!.storeyName(id, language)).join(', ')) : '';
    return said ? `${said} ${t.walkHint}` : t.walkHint;
  }

  private showStorey(id: string | null) {
    this.patch({ storey: id, garden: false, room: null, explode: false, cam: null, ...(id && this.state.scope === 'plot' ? { scope: 'all' as const } : {}), view: this.state.view === 'walk' ? 'orbit' : this.state.view }, true);
  }
  /** House, plot or both. The storey at ground level can have its garden, any other is left for it. */
  private setScope(scope: Scope) {
    const { storey, room, explode } = this.state;
    if (storey && !room && !explode && scope !== 'plot' && this.model!.order.get(storey) === this.model!.groundLevel) return this.patch({ garden: scope === 'all', cam: null, view: this.state.view === 'walk' ? 'orbit' : this.state.view }, true);
    this.patch({ scope, storey: null, room: null, explode: false, cam: null, view: this.state.view === 'walk' ? 'orbit' : this.state.view }, true);
  }
  private toggleEarth() {
    const earth = !this.state.earth;
    const hidden = !gardenShown(this.state, this.model!, this.engine?.level ?? null);
    if (earth && hidden) this.patch({ earth, scope: 'all', storey: null, room: null, explode: false, cam: null }, true);
    else this.patch({ earth });
  }
  // What is shown ----------------------------------------------------------------------------------------------------

  /** Takes the roof off, or brings it back whatever hid it: also out of a storey, a room or the view from the top, where there is none. */
  private toggleRoof() {
    const { engine, model, state } = this;
    if (!engine || !model?.geo.roofs.length) return;
    if (this.roof) return this.patch({ cover: false });
    if (this.noRoof) return this.toast(this.noRoof);
    for (const r of model.geo.roofs) engine.hidden.delete(r.id);
    const leave = engine.level !== null || state.view === 'top' || state.scope === 'plot';
    this.patch({
      cover: true, hide: state.hide.filter((x) => x !== 'roofs'), structure: 'all',
      ...(leave ? { storey: null, room: null, cam: null, view: 'orbit' as const, scope: state.scope === 'plot' ? ('all' as const) : state.scope } : {}),
    }, leave);
  }
  private get roof(): boolean {
    return this.engine!.shows((p) => p.entity.kind === 'roof');
  }
  private get furniture(): boolean {
    return this.engine!.shows((p) => this.model!.isFurniture(p.entity), { sel: null, mark: [] });
  }
  /** What the button has to change for the furniture that belongs here to be seen. */
  private get furnished(): Partial<ViewState> {
    const { off, hide, structure } = this.state;
    return { off: off.filter((g) => g !== 'furniture'), hide: hide.filter((x) => x !== 'elements'), structure: structure === 'only' ? 'all' : structure };
  }
  private toggleFurniture() {
    const { engine, model, state } = this;
    if (!engine || !model) return;
    if (this.furniture) return this.patch({ off: [...state.off, 'furniture'] });
    if (this.noFurniture) return this.toast(this.noFurniture);
    for (const id of [...engine.hidden]) if (model.isFurniture(model.entities.get(id)!)) engine.hidden.delete(id);
    this.patch(this.furnished);
  }
  private get noRoof(): string {
    return this.model!.geo.roofs.length ? this.absent(this.model!.geo.roofs.map((r) => r.state)) : '';
  }
  private get noFurniture(): string {
    const { engine, model, furnished: change } = this;
    if (!hasFurniture(model!)) return '';
    const there = (more: Partial<ViewState> = {}) => {
      const [hidden, none] = [engine!.hidden, new Set<string>()];
      engine!.hidden = none; // what was hidden piece by piece comes back with the button
      const seen = engine!.shows((p) => model!.isFurniture(p.entity), { ...change, sel: null, mark: [], ...more });
      engine!.hidden = hidden;
      return seen;
    };
    if (there()) return '';
    const t = dict[this.language];
    return there({ states: ['existing', 'under_construction', 'planned'] }) ? t.show.notWith(t.planModes[planShown(this.state)]) : t.show.none;
  }
  /** Why nothing of these states is there with the plan as it is chosen. With the plan alone the house stays as the place it is planned in. */
  private absent(states: string[]): string {
    const chosen: readonly string[] = this.state.states;
    const t = dict[this.language];
    return states.some((x) => chosen.includes(x) || (x !== 'removed' && chosen.includes('planned') && !chosen.includes('existing'))) ? '' : t.show.notWith(t.planModes[planShown(this.state)]);
  }
  private toggleNames() {
    this.patch({ labels: !this.state.labels });
  }
  /** The choices of a ceiling here; none where the roof is on it, or while walking below it. */
  private get ceilings(): Ceiling[] {
    const { engine, model, state } = this;
    const level = engine?.level ?? null;
    if (!engine || !model || state.view === 'walk' || underRoof(state, model, level, engine.hidden)) return [];
    const some: Ceiling[] = [];
    if (level !== null && engine.shows((p) => !!model.ceilingBeams.get(p.entity.id)?.has(level), { ceiling: 'beams', sel: null, mark: [] })) some.push('beams');
    if (engine.shows((p) => p.when === 'lid', { ceiling: 'whole', sel: null, mark: [] })) some.push('whole');
    return some.length ? ['off', ...some] : [];
  }
  private ceilingOf(some: Ceiling[]): Ceiling {
    const { ceiling } = this.state;
    if (some.includes(ceiling)) return ceiling;
    return ceiling === 'whole' && some.includes('beams') ? 'beams' : 'off'; // the beams are a part of the whole
  }
  private setCeiling(ceiling: Ceiling) {
    this.patch({ ceiling });
  }
  private nextCeiling() {
    const some = this.ceilings;
    if (some.length) this.setCeiling(some[(some.indexOf(this.ceilingOf(some)) + 1) % some.length]);
    else this.toast(this.noCeiling);
  }
  private get noCeiling(): string {
    const t = dict[this.language].show;
    const { engine, model, state } = this;
    if (state.view === 'walk') return t.walk;
    if (underRoof(state, model!, engine!.level, engine!.hidden)) return t.under;
    return state.structure === 'only' && state.scope !== 'plot' ? t.bones : t.none;
  }
  private get around(): Around {
    return this.model ? aroundShown(this.state, this.model, this.engine?.level ?? null) : 'off';
  }
  /** What stands next door is not to be seen around an upper storey, a room or storeys pulled apart: who asks for it leaves them. */
  private setAround(around: Around) {
    const { engine, model, state } = this;
    const level = engine!.level;
    const leave = around !== 'off' && (state.explode || state.room !== null || (level !== null && level !== model!.groundLevel));
    this.patch({ around, ...(leave ? { room: null, explode: false, cam: null, storey: level === model!.groundLevel ? this.outer : null } : {}) }, leave);
  }
  private nextAround() {
    this.setAround(({ off: 'faint', faint: 'solid', solid: 'off' } as const)[this.around]);
  }
  /** A planned line in a wall or in the ground is only seen through them; the walls close again with the plan. */
  private setPlan(plan: PlanShown) {
    const { mode, systems } = this.state;
    const states: ViewState['states'] = plan === 'planned' ? ['planned'] : plan === 'both' ? ['existing', 'under_construction', 'planned'] : ['existing', 'under_construction'];
    const open = plan !== 'existing' && mode === 'solid' && planHidden(this.model!);
    const close = plan === 'existing' && mode === 'xray' && this.planXray && !systems.length;
    const kept = this.planXray && plan !== 'existing';
    this.patch({ states, ...(open ? { mode: 'xray' as const } : close ? { mode: 'solid' as const } : {}) });
    this.planXray = open || kept;
  }
  private get present(): Set<string> {
    return new Set([...this.model!.entities.values()].map((e) => e.status.state));
  }
  /** Something is switched off that is normally there. A storey alone has no roof: that is no loss. */
  private get less(): boolean {
    const { cover, hide, off, labels, structure, states } = this.state;
    return !cover || !!hide.length || !!off.length || !labels || structure !== 'all' || !!this.engine?.hidden.size || !initialState().states.every((x) => states.includes(x) || !this.present.has(x));
  }
  /** Ends whatever hides something; the storey, the room and the camera stay. */
  private showEverything() {
    this.engine?.hidden.clear();
    this.patch({ cover: true, hide: [], off: [], labels: true, structure: 'all', states: [...new Set([...initialState().states, ...this.state.states])] });
  }

  /** As in the styles: a phone, and a phone held sideways. */
  private get narrow(): boolean {
    return this.ui!.root.clientWidth <= 760;
  }
  private get oneSheet(): boolean {
    return this.narrow || this.ui!.root.clientHeight <= 500;
  }

  // The cards above the toolbar --------------------------------------------------------------------------------------

  private openCard(card: Card) {
    const { ui } = this;
    if (!ui || this.hasAttribute('embed')) return;
    if (this.card === card) return this.closeCard();
    if (!this.card) this.opener = this.root.activeElement as HTMLElement | null;
    if (this.oneSheet) {
      if (this.narrow) this.sideOpen = false;
      if (this.state.sel) this.patch({ sel: null });
    }
    this.card = card;
    if (card === 'show') this.renderShow();
    this.renderCards();
    [...ui[card].el.querySelectorAll<HTMLElement>('button:not([tabindex="-1"]):not(:disabled)')].find((b) => b.offsetWidth)?.focus({ preventScroll: true });
  }
  /** The focus goes back to where it was, unless somebody has gone on already. */
  private closeCard() {
    const { ui, card } = this;
    if (!ui || !card) return;
    const inside = ui[card].el.contains(this.root.activeElement);
    this.card = null;
    this.renderCards();
    if (inside) (this.opener?.isConnected && this.opener.offsetWidth ? this.opener : ui.cards[card]).focus({ preventScroll: true });
    this.opener = null;
  }
  private renderCards() {
    const { ui, engine } = this;
    if (!ui || !engine) return;
    const changed = (['show', 'more'] as const).some((k) => ui[k].el.hidden === (this.card === k));
    for (const k of ['show', 'more'] as const) {
      ui[k].el.hidden = this.card !== k;
      ui.cards[k].setAttribute('aria-expanded', String(this.card === k));
    }
    ui.root.classList.toggle('card-open', this.card !== null);
    this.renderSide();
    // The house moves into what the card leaves free, as long as nobody has turned it.
    if (changed && !this.state.cam && this.state.view !== 'walk') engine.home();
  }
  private openLayers() {
    this.side = 'layers';
    this.sideOpen = true;
    if (this.narrow) this.closeCard();
    this.renderSide();
    this.ui!.tabs.layers.focus({ preventScroll: true });
  }

  /** The storey that stays when the room is left. The only one would stand there without roof and plot, with nothing on the screen that leads back out. */
  private get outer(): string | null {
    const { room, storey } = this.state;
    return room && (this.model!.onlyRoom || this.model!.storeyIds.length < 2) ? null : storey;
  }
  private leaveRoom() {
    const { room, sel } = this.state;
    this.patch({ room: null, storey: this.outer, sel: sel === room ? null : sel, cam: null }, true);
  }
  private setView(view: View) {
    this.patch({ view, cam: null, explode: view === 'orbit' && this.state.explode });
  }
  private goHome() {
    this.engine?.hidden.clear();
    this.engine?.restyle();
    this.patch({ cam: null, view: this.state.view === 'walk' ? 'orbit' : this.state.view }, true);
  }
  /** One click on a discipline: walls turn see-through, its lines stay, the list opens. Another one adds to it. */
  private toggleDiscipline(ids: string[]) {
    const on = !ids.every((id) => this.state.systems.includes(id));
    if (on) this.openLines();
    this.chooseSystems(on ? [...this.state.systems, ...ids] : this.state.systems.filter((id) => !ids.includes(id)));
  }
  private openLines() {
    this.side = 'lines';
    this.sideOpen = this.sideOpen || !this.narrow;
  }
  private chooseSystems(ids: string[]) {
    const { systems, mode, view } = this.state;
    const next = ids.length && !systems.length && mode === 'solid' ? 'xray' : !ids.length && mode === 'xray' ? 'solid' : mode;
    this.patch({ systems: this.model!.geo.systems.map((s) => s.id).filter((id) => ids.includes(id)), mode: next, view: view === 'walk' ? 'orbit' : view, sel: null }, this.state.cam === null);
  }
  private onlySystems(ids: string[]) {
    this.patch({ systems: ids, mode: 'xray', room: null, storey: this.outer, sel: null, view: this.state.view === 'walk' ? 'orbit' : this.state.view });
  }
  /** Selects an object from a list and makes sure it can be seen. */
  private reveal(id: string) {
    const e = this.model?.entities.get(id);
    if (!e) return;
    if (e.kind === 'room') return this.focusRoom(id);
    const p: Partial<ViewState> = { sel: id, cam: null };
    const { storey, room } = this.state;
    if (isOutside(e)) {
      const garden = e.kind !== 'segment' || this.state.storey === null; // a line into the garden also has a part in the house
      const here = gardenShown(this.state, this.model!, this.engine?.level ?? null) || (e.kind === 'around' && this.around !== 'off');
      if (garden && !here) Object.assign(p, { storey: null, room: null, explode: false });
      const alsoInside = e.kind === 'found' && !e.data.points.every(inGarden);
      if (garden && !here && (this.state.scope === 'house' || alsoInside)) p.scope = 'all';
      if (['node', 'segment', 'trench', 'found'].includes(e.kind)) p.earth = true;
      this.spot = null;
      this.patch(p);
      this.engine?.zoomTo(id);
      return;
    }
    if (this.state.scope === 'plot') p.scope = 'all';
    if (room && !e.rooms.includes(room)) p.room = null;
    if (storey && e.storey && e.storey !== storey) p.storey = e.storey;
    if (!storey && e.storey && this.state.mode === 'solid' && e.kind !== 'roof' && !this.state.explode) p.storey = e.storey;
    this.patch(p);
    this.engine?.zoomTo(id);
  }
  /** Walls step back in front of a room now, or would. */
  private get fronts(): boolean {
    const { room, view, mode } = this.state;
    return room !== null && view === 'orbit' && mode === 'solid';
  }
  private toggleFront() {
    this.patch({ front: !this.state.front });
  }
  private toggleDims() {
    const on = !this.state.dims;
    const { model, state } = this;
    // Without a room there is nothing to dimension: take the selected one or the largest of the storey.
    let room = state.room;
    if (on && !room && model) {
      const e = state.sel ? model.entities.get(state.sel) : undefined;
      const storey = state.storey ?? model.storeyIds.find((id) => (model.storey(id)!.elevation.value ?? 0) >= -100) ?? model.storeyIds[0];
      room = e?.rooms[0] ?? [...model.geo.rooms].filter((r) => r.storey === storey).sort((a, b) => (b.area.value ?? 0) - (a.area.value ?? 0))[0]?.id ?? null;
    }
    this.patch({ dims: on, room, ...(room !== state.room ? { cam: null } : {}) }, room !== state.room);
  }
  private toggleSection() {
    this.sectionOpen = !this.sectionOpen;
    this.patch(this.sectionOpen ? { cutZ: this.state.cutZ ?? (this.state.cutV ? null : this.defaultCut()) } : { cutZ: null, cutV: null }, this.state.cam === null);
  }
  private setTool(tool: Exclude<Tool, null>) {
    if (tool === 'demo' && this.now) return;
    this.tool = this.tool === tool ? null : tool;
    const o = this.engine!.overlay;
    o.pending = o.cursor = null;
    if (this.tool !== 'measure') o.measurements.length = 0;
    this.render(false);
  }
  private toggleSide() {
    this.sideOpen = !this.sideOpen;
    if (this.sideOpen && this.ui && this.narrow) this.closeCard();
    this.renderSide();
    if (this.sideOpen) this.ui?.side.querySelector<HTMLElement>('[role=tab][aria-selected=true]')?.focus({ preventScroll: true });
    else this.ui?.menu.focus({ preventScroll: true });
  }
  private setting(name: 'lang' | 'theme' | 'units', value: string) {
    this.setAttribute(name, value);
    this.emit('nosquare-settings', { lang: this.language, theme: this.themeName, units: this.unit });
  }
  private toggleLamps(id: string) {
    if (this.now) return;
    const lamps = this.model!.lampsOf(id);
    const on = !lamps.some((l) => this.engine!.lit.has(l));
    for (const lamp of lamps) {
      this.setElementState(lamp, { on });
      this.emit('nosquare-toggle', { id: lamp, on });
    }
  }
  /** Marks what is on or open; a second click ends it. */
  private showBusy() {
    if (this.state.mark.length) return void this.mark([]);
    if (!this.now || !this.model) return;
    const { lamps, openings } = busy(this.model, this.now);
    this.mark([...lamps, ...openings]);
  }
  private toggleShutter(id: string) {
    const { shut } = this.engine!;
    if (!shut.delete(id)) shut.add(id);
    this.engine!.restyle();
    this.render(true);
  }
  /** Opens all as soon as one is closed. */
  private toggleAllShutters() {
    const { shut } = this.engine!;
    if (shut.size) shut.clear();
    else for (const id of this.model!.shutters) shut.add(id);
    this.engine!.restyle();
    this.render(true);
  }
  private toggleAllLamps() {
    if (this.now) return;
    const e = this.engine!;
    const lamps = [...this.model!.entities.keys()].filter((id) => this.model!.isLamp(id));
    const on = e.lit.size === 0;
    for (const id of lamps) {
      on ? e.lit.add(id) : e.lit.delete(id);
      this.emit('nosquare-toggle', { id, on });
    }
    e.restyle();
    this.renderDetail();
  }
  private async copyLink() {
    const url = new URL(location.href);
    url.hash = this.view;
    try {
      await navigator.clipboard.writeText(url.href);
      this.toast(dict[this.language].copied);
    } catch {
      this.toast(url.href);
    }
  }
  private toast(text: string) {
    const el = this.ui!.toast;
    el.textContent = text;
    el.hidden = false;
    clearTimeout(this.toastTimer);
    this.toastTimer = window.setTimeout(() => (el.hidden = true), 2500);
  }

  // Rendering of the interface ---------------------------------------------------------------------------------------

  /** Only while the card is open: finding out what can be seen takes time in a large building. */
  private renderShow() {
    const { roof, furniture, ceilings, state, less } = this;
    this.ui!.show.update({ roof, furniture, noRoof: roof ? '' : this.noRoof, noFurniture: furniture ? '' : this.noFurniture, names: state.labels, ceiling: this.ceilingOf(ceilings), ceilings, note: ceilings.length ? '' : this.noCeiling, around: this.around, plan: planShown(state), less });
  }
  private render(detail: boolean) {
    const { ui, state, model } = this;
    if (!ui || !model) return;
    const t = dict[this.language];
    for (const [id, b] of ui.storeyButtons) b.setAttribute('aria-checked', String(id === state.storey));
    for (const [x, b] of ui.scopes) b.setAttribute('aria-checked', String(x === scopeShown(state, model) && !state.room && !state.explode && (!state.storey || model.order.get(state.storey) === model.groundLevel)));
    ui.earth.setAttribute('aria-pressed', String(state.earth));
    ui.explode.setAttribute('aria-pressed', String(state.explode));
    for (const [k, b] of Object.entries(ui.views)) b.setAttribute('aria-checked', String(k === state.view));
    for (const [k, b] of Object.entries(ui.modes)) b.setAttribute('aria-checked', String(k === state.mode));
    const { roof, furniture } = this;
    const tools = { dims: state.dims, measure: this.tool === 'measure' };
    const pressed = { ...tools, cover: roof, furniture, section: this.sectionOpen };
    for (const [k, b] of Object.entries(ui.toggles)) b.setAttribute('aria-pressed', String(pressed[k as keyof typeof pressed]));
    const { less } = this;
    if (this.card === 'show') this.renderShow();
    this.dot(ui.cards.show, t.show.title, less ? t.show.less : '');
    this.renderMore();
    ui.focus.hidden = !state.room;
    ui.front.hidden = !this.fronts;
    ui.front.setAttribute('aria-pressed', String(state.front));
    if (state.room) ui.crumb.replaceChildren(h('span', {}, model.roomName(state.room, this.language)), icon('close', 14));
    ui.crumb.setAttribute('aria-label', `${t.unfocus}: ${state.room ? model.roomName(state.room, this.language) : ''}`);
    ui.section.update(state);
    ui.canvas.style.cursor = this.tool === 'measure' ? 'crosshair' : '';

    const hint = this.tool === 'measure' ? t.measureHint : this.tool === 'demo' ? t.demoHint : state.view === 'walk' ? this.walkHint() : '';
    const crossed = !hint && this.engine?.shaded.size && state.states.includes('planned') && state.cover && !state.sel && !state.storey && !state.room && state.scope !== 'plot';
    if (crossed) ui.hint.replaceChildren(h('span', {}, crossedHint(typeof this.sunshine === 'object' ? this.sunshine : null, t.solar)));
    const left = !hint && this.engine?.level === null && state.scope !== 'plot' ? model.leftOut : [];
    const broken = hint ? [] : model.broken(this.language);
    if (broken.length || (left.length && !crossed)) {
      const more = broken.length > 4 ? t.andMore(broken.length - 3) : '';
      const names = broken.slice(0, more ? 3 : 4).join(', ');
      ui.hint.replaceChildren(h('span', {}, [broken.length ? t.broken(names + more) : '', left.length ? t.leftOut(left.map((id) => model.storeyName(id, this.language)).join(', ')) : ''].filter(Boolean).join(' ')));
    }
    ui.hint.hidden = !hint && !crossed && !left.length && !broken.length;
    if (hint) ui.hint.replaceChildren(h('span', {}, hint), this.tool === 'demo' ? h('button', { class: 'btn', onclick: () => this.toggleAllLamps() }, icon('lamp'), t.demoAll) : '');
    if (detail) this.renderDetail();
    this.renderLive();
    this.renderSide();
    this.refreshOverlay();
  }
  /** A dot says that something is off, or on, that the bar itself does not name. */
  private dot(b: HTMLElement, name: string, what: string) {
    b.classList.toggle('dotted', !!what);
    b.setAttribute('aria-label', what ? `${name}: ${what}` : name);
  }
  /** What stands under "More" depends on the width as well. */
  private renderMore() {
    const { state, narrow } = this;
    const ui = this.ui!;
    const t = dict[this.language];
    const on: Record<Exclude<More, 'home'>, boolean> = {
      dims: state.dims, measure: this.tool === 'measure', xray: state.mode === 'xray', wire: state.mode === 'wire', controls: state.controls, demo: this.tool === 'demo', shutters: this.engine!.shut.size > 0,
    };
    const running: string[] = [];
    for (const [k, b] of ui.more.buttons) {
      if (k === 'home') continue;
      b.setAttribute('aria-pressed', String(on[k]));
      if (on[k] && !b.hidden && (narrow || !b.classList.contains('slim'))) running.push(t.short[k]);
    }
    this.dot(ui.cards.more, t.more, running.join(', '));
  }
  private renderLive() {
    const { ui, now, model } = this;
    if (!ui || !model) return;
    ui.live.hidden = !now;
    const switching = ui.more.buttons.get('demo');
    if (switching) switching.hidden = !!now;
    if (!now) return;
    const t = dict[this.language].live;
    const { lamps, openings, missing } = busy(model, now);
    const text = now.problem ? (t.problems[now.problem] ?? t.problems.unexpected) : [t.chip, `${lamps.length} ${lamps.length === 1 ? t.lampOn : t.lampsOn}`, `${openings.length} ${t.openings}`, ...(missing ? [`${missing} ${t.missing}`] : [])].join(' · ');
    ui.live.classList.toggle('problem', !!now.problem);
    ui.live.setAttribute('aria-pressed', String(this.state.mark.length > 0));
    if (ui.live.textContent !== text) ui.live.replaceChildren(h('span', { class: 'dot' }), text);
  }
  private colorName(color: ColorBy): string {
    const t = dict[this.language];
    const fixed: Record<string, string> = { natural: t.natural, provenance: t.provenance, uncertainty: t.uncertainty };
    return fixed[color] ?? propertyName(this.model!, color, this.language);
  }
  private renderSide() {
    const { ui, state } = this;
    if (!ui) return;
    ui.side.hidden = !this.sideOpen;
    ui.menu.setAttribute('aria-expanded', String(this.sideOpen));
    ui.root.classList.toggle('side-open', this.sideOpen);
    for (const [k, b] of Object.entries(ui.tabs)) b.setAttribute('aria-selected', String(k === this.side));
    ui.tree.hidden = this.side !== 'tree';
    ui.layers.el.hidden = this.side !== 'layers';
    ui.lines.el.hidden = this.side !== 'lines';
    if (this.sideOpen && this.side === 'lines') ui.lines.update(state);
    ui.layers.update(state);
    ui.colors.hidden = state.color === 'natural';
    ui.colors.querySelector('b')!.textContent = `${dict[this.language].colorBy}: ${this.colorName(state.color)}`;
    ui.colors.querySelector('.legend')!.replaceChildren(...colorKey(this.model!, state, ui.format, (value) => this.patch({ value })));
    for (const [d, chip] of ui.chips) {
      const n = ui.groups.get(d)!.filter((id) => state.systems.includes(id)).length;
      chip.setAttribute('aria-pressed', !n ? 'false' : n === ui.groups.get(d)!.length ? 'true' : 'mixed');
    }
    for (const el of ui.tree.querySelectorAll('[data-id]')) {
      const id = el.getAttribute('data-id');
      el.setAttribute('aria-selected', String(id === state.sel || id === state.room || (id === state.storey && !state.room)));
    }
    this.updateInsets();
  }
  private renderDetail() {
    const { ui, state, model } = this;
    if (!ui || !model) return;
    const e = state.sel ? model.entities.get(state.sel) : undefined;
    ui.detail.hidden = !e;
    ui.root.classList.toggle('detail-open', !!e);
    if (!e) return ui.detail.replaceChildren();
    const same = ui.detail.dataset.for === e.id;
    this.waiting = this.held && same;
    if (this.waiting) return;
    const scroll = ui.detail.firstElementChild?.scrollTop ?? 0;
    // what the person has just pressed or opened stays so when the card is drawn again
    const held = (this.shadowRoot!.activeElement as HTMLElement | null)?.dataset.hold;
    const opened = [...ui.detail.querySelectorAll<HTMLDetailsElement>('details[data-hold][open]')].map((x) => x.dataset.hold);
    ui.detail.dataset.for = e.id;
    ui.detail.replaceChildren(detailPanel(e, {
      model, format: ui.format, lang: this.language, room: state.room, storey: state.storey, trace: this.trace, scope: this.scope, spot: this.spot, lit: this.engine!.lit, shut: this.engine!.shut, live: this.now && { now: this.engine!.live.get(e.id) },
      sun: this.sunshine, walls: this.getAttribute('walls-href'), roof: this.getAttribute('roof-href'), panels: this.getAttribute('panels-href'), planned: state.states.includes('planned'), rafters: state.rafters, battens: state.battens, mark: state.mark,
      actions: {
        side: (ids) => this.patch(ids.length ? { mark: ids, sel: ids.includes(state.sel!) ? state.sel : ids[0] } : { mark: [] }),
        rafters: () => this.patch({ rafters: !state.rafters }),
        batten: (kind) => this.patch({ battens: LATHS.filter((x) => state.battens.includes(x) !== (x === kind)) }),
        select: (id) => this.reveal(id),
        focus: (room) => (room ? this.focusRoom(room) : this.leaveRoom()),
        zoom: (id) => this.engine!.zoomTo(id),
        hide: (id) => { this.engine!.hidden.add(id); this.patch({ sel: null }); },
        close: () => { this.patch({ sel: null }); ui.canvas.focus({ preventScroll: true }); },
        toggle: (id) => this.toggleLamps(id),
        shutter: (id) => this.toggleShutter(id),
        showRun: () => this.patch({ storey: null, room: null, mode: 'xray', cam: null, view: 'orbit' }, true),
        show: (ids) => {
          this.engine!.traced = new Set(ids);
          this.engine!.restyle();
        },
        colorBy: (key) => this.patch({ color: key }),
        setTrace: (scope) => {
          this.scope = scope;
          this.engine!.traced = new Set(this.trace ? this.trace[scope] : []);
          this.engine!.restyle();
          this.renderDetail();
        },
      },
    }));
    for (const x of ui.detail.querySelectorAll<HTMLElement>('[data-hold]')) {
      if (x instanceof HTMLDetailsElement) x.open ||= opened.includes(x.dataset.hold);
      if (x.dataset.hold === held) x.focus({ preventScroll: true });
    }
    if (same && ui.detail.firstElementChild) ui.detail.firstElementChild.scrollTop = scroll;
  }
  private refreshOverlay() {
    if (!this.engine || !this.ui) return;
    this.engine.overlay.spot = this.spot;
    this.engine.overlay.update(this.ui.format, this.language);
    this.engine.invalidate();
  }
  private resized() {
    this.renderMore();
    this.updateInsets();
  }
  /** Tells the camera which part of the canvas the panels leave free. */
  private updateInsets() {
    const { ui, engine } = this;
    if (!ui || !engine) return;
    const { clientHeight: hgt } = ui.root;
    const { narrow } = this;
    ui.root.classList.toggle('roomy', narrow || matchMedia('(pointer: coarse)').matches); // rows for a finger
    const cards = [ui.show.el, ui.more.el];
    const aside = Math.max(0, ...cards.map((el) => (getComputedStyle(el).position === 'absolute' ? el.offsetWidth : 0)));
    const embed = this.hasAttribute('embed');
    // A way back stays in sight, a list of buildings moves into the panel.
    const back = ui.slot.assignedElements().some((x) => x.localName === 'a');
    const home = ui.root.querySelector(narrow && !back ? '.side > header > .grow' : '.start');
    if (home && ui.slot.parentElement !== home) home.append(ui.slot);
    const sheet = narrow && (!ui.side.hidden || !ui.detail.hidden);
    engine.setInsets({
      left: !narrow && !ui.side.hidden ? ui.side.offsetWidth + 12 : 0,
      right: !narrow && !ui.detail.hidden ? ui.detail.offsetWidth + 12 : aside && aside + 12,
      top: embed && hgt < 420 ? 40 : ui.centre.getBoundingClientRect().bottom - ui.root.getBoundingClientRect().top + 8,
      bottom: sheet && !this.card ? Math.max(ui.side.offsetHeight, ui.detail.offsetHeight) + 12 : (ui.dock.offsetHeight || 40) + 26 + [ui.section.el, ...(aside ? [] : cards)].reduce((n, el) => n + (el.offsetHeight ? el.offsetHeight + 10 : 0), 0),
    });
  }

  // Input ------------------------------------------------------------------------------------------------------------

  private bindCanvas(canvas: HTMLCanvasElement) {
    const engine = this.engine!;
    let down: { x: number; y: number; id: number } | null = null;
    let last: { x: number; y: number } | null = null;
    let queued: PointerEvent | null = null;
    const place = (e: PointerEvent | MouseEvent) => {
      const r = canvas.getBoundingClientRect();
      return { x: e.clientX - r.left, y: e.clientY - r.top };
    };
    canvas.addEventListener('pointerdown', (e) => {
      down = { x: e.clientX, y: e.clientY, id: e.pointerId };
      last = { x: e.clientX, y: e.clientY };
      canvas.focus({ preventScroll: true });
      if (this.state.view === 'walk') canvas.setPointerCapture(e.pointerId);
    });
    canvas.addEventListener('pointermove', (e) => {
      if (this.state.view === 'walk' && down?.id === e.pointerId && last) {
        engine.look(e.clientX - last.x, e.clientY - last.y);
        last = { x: e.clientX, y: e.clientY };
        return;
      }
      if (down || e.pointerType === 'touch') return;
      if (!queued) requestAnimationFrame(() => {
        const at = queued ? place(queued) : null;
        queued = null;
        if (at && this.engine === engine) this.hover(at.x, at.y);
      });
      queued = e;
    });
    canvas.addEventListener('pointerleave', () => {
      engine.setHover(null);
    });
    canvas.addEventListener('pointercancel', () => (down = null));
    canvas.addEventListener('pointerup', (e) => {
      const click = down && e.button === 0 && Math.hypot(e.clientX - down.x, e.clientY - down.y) < (e.pointerType === 'touch' ? 10 : 5);
      down = null;
      if (click) {
        const p = place(e);
        this.activate(p.x, p.y, e.pointerType === 'touch' ? 16 : 7);
      }
    });
    canvas.addEventListener('dblclick', (e) => {
      const p = place(e);
      const hit = engine.pick(p.x, p.y);
      if (hit && hit.entity.kind !== 'room' && !this.tool && this.state.view !== 'walk') engine.zoomTo(hit.entity.id);
    });
    canvas.addEventListener('keydown', (e) => {
      if (engine.keyDown(e)) e.preventDefault();
    });
    canvas.addEventListener('keyup', (e) => engine.keyUp(e));
    canvas.addEventListener('blur', () => engine.keyUp(null));
    new ResizeObserver(() => this.engine === engine && this.resized()).observe(canvas);
  }

  private hover(x: number, y: number) {
    const engine = this.engine!;
    if (this.hasAttribute('place')) return void (engine.canvas.style.cursor = 'crosshair');
    const hit = engine.pick(x, y);
    if (this.tool === 'measure') {
      engine.overlay.cursor = hit ? this.measuredAt(hit, x, y) : null;
      this.refreshOverlay();
      return;
    }
    const id = hit?.entity.id ?? null;
    engine.canvas.style.cursor = id ? 'pointer' : '';
    if (id === engine.hovered) return;
    engine.setHover(id);
    engine.canvas.title = id ? this.model!.label(id, this.language) : '';
  }

  private measuredAt(hit: Hit, x: number, y: number, radius?: number) {
    const engine = this.engine!;
    const p = engine.snap(hit, x, y, radius) ?? hit.world;
    if (hit.entity.kind === 'solar') engine.overlay.onPanel.set(p, heightOver(this.model!, hit.entity.data, engine.toModel(p)));
    return p;
  }
  private activate(x: number, y: number, tolerance: number) {
    const engine = this.engine!;
    if (this.hasAttribute('place')) return this.choosePlace(x, y, tolerance / 4);
    const hit = engine.pick(x, y, tolerance);
    if (this.tool === 'measure') {
      if (!hit) return;
      const p = this.measuredAt(hit, x, y, tolerance * 2);
      const o = engine.overlay;
      if (o.pending) {
        o.measurements.push([o.pending, p]);
        o.pending = o.cursor = null;
      } else o.pending = p;
      this.refreshOverlay();
      return;
    }
    if (!hit) {
      if (this.state.sel) this.patch({ sel: null });
      return;
    }
    const { entity, part } = hit;
    if (this.tool === 'demo' && this.model!.lampsOf(entity.id).length) return this.toggleLamps(entity.id);
    if (this.state.view === 'walk' && (part.role === 'floor' || entity.kind === 'stair')) {
      const p: P3 = hit.point;
      const ground = engine.walker.groundAt(p[0], p[1], p[2] + 50);
      if (ground !== null) engine.walkTo([p[0], p[1], ground]);
      return;
    }
    if (entity.kind === 'room' && this.state.view !== 'walk' && this.state.room !== entity.id && (engine.level !== null || this.state.explode || this.state.view === 'top')) return this.focusRoom(entity.id);
    // On the ground the place matters: every click asks what lies there.
    const ground = entity.kind === 'plot' || entity.kind === 'area';
    const same = entity.id === this.state.sel && !ground;
    this.spot = same || !isOutside(entity) ? null : hit.point;
    const again = entity.id === this.state.sel;
    this.patch({ sel: same ? null : entity.id });
    if (again) this.renderDetail();
  }

  /** Moves the focus into the 3D view. */
  override focus(options?: FocusOptions) {
    this.ui?.canvas.focus(options);
  }
  /** Lets a page pass on a key that was pressed while nothing had the focus. */
  handleKey(e: KeyboardEvent) {
    if (!this.ui) return;
    this.focus({ preventScroll: true });
    if (!this.ui.canvas.dispatchEvent(new KeyboardEvent(e.type, e))) e.preventDefault();
  }

  private shortcut(e: KeyboardEvent) {
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k' && !this.hasAttribute('embed')) {
      e.preventDefault();
      this.openPalette();
      return;
    }
    const field = (e.composedPath()[0] as HTMLElement).tagName === 'INPUT' && (e.composedPath()[0] as HTMLInputElement).type === 'text';
    if (e.ctrlKey || e.metaKey || e.altKey || field) return;
    if (e.key === 'Escape') {
      if (this.escape()) e.preventDefault();
      return;
    }
    const key = e.key.toLowerCase();
    const walk = this.state.view === 'walk';
    const run: Record<string, () => void> = {
      ...(this.model?.geo.site ? { g: () => this.toggleEarth(), p: () => this.setScope(({ house: 'all', all: 'plot', plot: 'house' } as const)[scopeShown(this.state, this.model!)]) } : {}),
      '/': () => this.openPalette(), b: () => this.toggleSide(), 1: () => this.setView('orbit'), 2: () => this.setView('top'), 3: () => this.setView('walk'),
      4: () => this.patch({ mode: 'solid' }), 5: () => this.patch({ mode: 'xray' }), 6: () => this.patch({ mode: 'wire' }), c: () => this.toggleRoof(), k: () => this.nextCeiling(), s: () => this.openCard('show'),
      ...(this.model && hasFurniture(this.model) ? { t: () => this.toggleFurniture() } : {}),
      ...(this.model?.geo.around?.length ? { u: () => this.nextAround() } : {}),
      v: () => this.toggleSection(), m: () => this.toggleDims(), n: () => this.toggleNames(), l: () => this.setTool('measure'), r: () => this.patch({ controls: !this.state.controls }),
      ...(this.model?.shutters.length ? { j: () => this.toggleAllShutters() } : {}),
      ...(this.fronts ? { f: () => this.toggleFront() } : {}),
      o: () => this.setTool('demo'), h: () => this.goHome(), x: () => this.patch({ explode: !this.state.explode, storey: null, room: null, cam: null, view: 'orbit' }, true),
    };
    if (this.hasAttribute('embed') || !run[key] || (walk && 'wasdqe'.includes(key))) return;
    e.preventDefault();
    run[key]();
  }
  /** Leaves one step: an open card, tool, colour mode, walk, selection, marks, room, storey. */
  private escape(): boolean {
    const s = this.state;
    if (this.card) this.closeCard();
    else if (this.tool) this.setTool(this.tool);
    else if (s.color !== 'natural') this.patch({ color: 'natural' });
    else if (s.view === 'walk') this.setView('orbit');
    else if (s.sel && s.sel !== s.room) this.patch({ sel: null });
    else if (s.mark.length) this.patch({ mark: [] });
    else if (s.room) this.leaveRoom();
    else if (s.explode) this.patch({ explode: false, cam: null }, true);
    else if (s.storey) this.showStorey(null);
    else return false;
    return true;
  }

  private openPalette() {
    const { ui, model } = this;
    if (!ui || !model || ui.palette.dialog.open) return;
    const t = dict[this.language];
    const commands: Command[] = [
      { label: t.whole, icon: 'building', run: () => this.showStorey(null) },
      ...model.storeyIds.map((id): Command => ({ label: model.storeyName(id, this.language), icon: 'layers', run: () => this.showStorey(id) })),
      { label: t.explode, icon: 'explode', keys: 'X', run: () => this.patch({ explode: !this.state.explode, storey: null, room: null, cam: null, view: 'orbit' }, true) },
      ...(model.geo.site ? [...ui.scopes.keys()].map((x): Command => ({ label: t.scopes[x], icon: 'home', keys: 'P', run: () => this.setScope(x) })) : []),
      ...(model.geo.site ? [{ label: t.earth, icon: 'earth', keys: 'G', run: () => this.toggleEarth() } as Command] : []),
      ...[...ui.groups].map(([d, ids]): Command => ({ label: disciplineName(d, this.language), words: t.disciplines[d]?.words, icon: 'layers', run: () => { this.openLines(); this.onlySystems(ids); } })),
      ...[...new Set(model.geo.systems.map((s) => s.type))].map((type): Command => ({
        label: `${t.only}: ${model.typeName(type, this.language)}`, icon: 'layers', run: () => this.onlySystems(model.geo.systems.filter((s) => s.type === type).map((s) => s.id)),
      })),
      { label: t.orbit, icon: 'orbit', keys: '1', run: () => this.setView('orbit') },
      { label: t.top, icon: 'top', keys: '2', run: () => this.setView('top') },
      { label: t.walk, icon: 'walk', keys: '3', run: () => this.setView('walk') },
      { label: t.solid, icon: 'solid', keys: '4', run: () => this.patch({ mode: 'solid' }) },
      { label: t.xray, icon: 'xray', keys: '5', run: () => this.patch({ mode: 'xray' }) },
      { label: t.wire, icon: 'wire', keys: '6', run: () => this.patch({ mode: 'wire' }) },
      ...(this.fronts ? [{ label: t.front, icon: 'front', keys: 'F', run: () => this.toggleFront() } as Command] : []),
      { label: t.section, icon: 'section', keys: 'V', run: () => this.toggleSection() },
      { label: t.dims, icon: 'dims', keys: 'M', run: () => this.toggleDims() },
      { label: t.measure, icon: 'ruler', keys: 'L', run: () => this.setTool('measure') },
      { label: `${t.colorBy}: ${t.provenance}`, icon: 'layers', run: () => this.patch({ color: 'provenance' }) },
      { label: `${t.colorBy}: ${t.uncertainty}`, icon: 'layers', run: () => this.patch({ color: 'uncertainty' }) },
      ...propertyKeys(model).flatMap((key): Command[] => [
        { label: `${t.colorBy}: ${propertyName(model, key, this.language)}`, icon: 'layers', run: () => this.patch({ color: key }) },
        ...new PropertyColors(model, key).buckets.filter((b) => b.id !== REST).map((b): Command => ({
          label: `${propertyName(model, key, this.language)}: ${propertyText(model.geo.properties[key], b.value, this.language, ui.format)} (${b.count})`, icon: 'layers', run: () => this.patch({ color: key, value: b.id }),
        })),
      ]),
      ...(model.geo.roofs.length ? [{ label: t.show.roof, icon: 'cover', keys: 'C', run: () => this.toggleRoof() } as Command] : []),
      ...(hasFurniture(model) ? [{ label: t.groups.furniture, icon: 'sofa', keys: 'T', run: () => this.toggleFurniture() } as Command] : []),
      { label: t.labels, icon: 'tag', keys: 'N', run: () => this.toggleNames() },
      ...this.ceilings.map((x): Command => ({ label: `${t.show.ceiling}: ${t.show[x]}`, icon: 'layers', keys: 'K', run: () => this.setCeiling(x) })),
      ...(model.geo.around?.length ? (['off', 'faint', 'solid'] as const).map((x): Command => ({ label: `${t.show.around}: ${t.show[x]}`, icon: 'building', keys: 'U', run: () => this.setAround(x) })) : []),
      ...(hasPlan(model) ? (['existing', 'both', 'planned'] as const).map((x): Command => ({ label: `${t.plan}: ${t.planModes[x]}`, icon: 'layers', run: () => this.setPlan(x) })) : []),
      ...(this.less ? [{ label: t.show.again, icon: 'eye', run: () => this.showEverything() } as Command] : []),
      { label: `${t.colorBy}: ${t.natural}`, icon: 'layers', run: () => this.patch({ color: 'natural' }) },
      { label: t.controls, icon: 'relation', keys: 'R', run: () => this.patch({ controls: !this.state.controls }) },
      ...(this.now ? [] : [{ label: t.demo, icon: 'lamp', keys: 'O', run: () => this.setTool('demo') }, { label: t.demoAll, icon: 'lamp', run: () => this.toggleAllLamps() }] as Command[]),
      ...(model.shutters.length ? [{ label: t.shutter.all, icon: 'shutter', keys: 'J', run: () => this.toggleAllShutters() } as Command] : []),
      { label: t.home, icon: 'home', keys: 'H', run: () => this.goHome() },
      { label: t.copyLink, icon: 'link', run: () => this.copyLink() },
    ];
    ui.palette.open(model, this.language, commands, (id) => this.reveal(id));
  }
}

interface Ui {
  root: HTMLElement;
  stage: HTMLElement;
  canvas: HTMLCanvasElement;
  storeyButtons: Map<string | null, HTMLButtonElement>;
  explode: HTMLButtonElement;
  scopes: Map<Scope, HTMLButtonElement>;
  earth: HTMLButtonElement;
  /** The focused room with its way back, and its walls in front. */
  focus: HTMLElement;
  crumb: HTMLButtonElement;
  front: HTMLButtonElement;
  menu: HTMLButtonElement;
  views: Record<View, HTMLButtonElement>;
  modes: Record<Exclude<Mode, 'wire'>, HTMLButtonElement>;
  toggles: Record<'cover' | 'furniture' | 'section' | 'dims' | 'measure', HTMLButtonElement>;
  /** The buttons that open a card, and the cards. */
  cards: Record<Card, HTMLButtonElement>;
  show: ShowCard;
  more: { el: HTMLElement; buttons: Map<More, HTMLButtonElement> };
  tree: HTMLElement;
  layers: LayersPanel;
  colors: HTMLElement;
  live: HTMLButtonElement;
  lines: { el: HTMLElement; update(s: ViewState): void };
  chips: Map<string, HTMLButtonElement>;
  groups: Map<string, string[]>;
  tabs: Record<'tree' | 'lines' | 'layers', HTMLButtonElement>;
  side: HTMLElement;
  detail: HTMLElement;
  section: { el: HTMLElement; update(s: ViewState): void };
  hint: HTMLElement;
  toast: HTMLElement;
  palette: Palette;
  slot: HTMLSlotElement;
  dock: HTMLElement;
  centre: HTMLElement;
  north: HTMLElement | null;
  format: Format;
}

if (!customElements.get('nosquare-viewer')) customElements.define('nosquare-viewer', NosquareViewer);

declare global {
  interface HTMLElementTagNameMap {
    'nosquare-viewer': NosquareViewer;
  }
}
