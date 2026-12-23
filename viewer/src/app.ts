/**
 * Full-page app around <nosquare-viewer>. The URL carries everything:
 *   ?building=<id> or ?src=<same-origin url>, &embed, &lang, &theme, &units   and the view after the #.
 */
import './element.ts';
import type { Live } from './live.ts';

const query = new URLSearchParams(location.search);
const viewer = document.createElement('nosquare-viewer');
const embed = query.has('embed');
const stored = (key: string) => {
  try {
    return localStorage.getItem(`nosquare.${key}`);
  } catch {
    return null; // storage can be blocked in an iframe
  }
};

const lang = query.get('lang') ?? stored('lang') ?? (navigator.language.startsWith('de') ? 'de' : 'en');
viewer.setAttribute('lang', lang);
viewer.setAttribute('theme', query.get('theme') ?? stored('theme') ?? 'auto');
viewer.setAttribute('units', query.get('units') ?? stored('units') ?? 'm');
document.documentElement.lang = lang;
if (embed) viewer.setAttribute('embed', '');
if (location.hash) viewer.setAttribute('view', location.hash.slice(1));

const fullHref = () => {
  const url = new URL(location.href);
  url.searchParams.delete('embed');
  return url.href;
};

viewer.addEventListener('nosquare-view', (e) => {
  const { view } = (e as CustomEvent<{ view: string }>).detail;
  history.replaceState(null, '', `${location.pathname}${location.search}${view ? `#${view}` : ''}`);
  viewer.shadowRoot?.querySelector('.open-full')?.setAttribute('href', fullHref());
});
viewer.addEventListener('nosquare-ready', (e) => {
  document.title = `${(e as CustomEvent<{ name: string }>).detail.name} · Nosquare`;
});
viewer.addEventListener('nosquare-settings', (e) => {
  const d = (e as CustomEvent<Record<string, string>>).detail;
  document.documentElement.lang = d.lang;
  try {
    for (const [k, v] of Object.entries(d)) localStorage.setItem(`nosquare.${k}`, v);
  } catch {
    // settings then last for this visit
  }
});
// The page is the viewer: its shortcuts work before anything has the focus.
if (!embed) addEventListener('keydown', (e) => e.target === document.body && viewer.handleKey(e));
addEventListener('hashchange', () => (viewer.view = location.hash.slice(1)));

async function start() {
  if (embed) viewer.setAttribute('full-href', fullHref());
  const src = query.get('src');
  if (src) {
    viewer.setAttribute('src', src);
    document.body.append(viewer);
    return;
  }
  const buildings = (await (await fetch('./buildings/index.json')).json()) as { id: string; name: string; names?: Record<string, string>; live?: boolean }[];
  const { id, live } = buildings.find((b) => b.id === query.get('building')) ?? buildings[0];
  viewer.setAttribute('src', `./buildings/${id}.json`);
  document.body.append(viewer);
  if (live) follow(`./states/${id}.json`);
  if (embed || buildings.length < 2) return;
  const select = document.createElement('select');
  select.setAttribute('aria-label', lang === 'de' ? 'Gebäude' : 'Building');
  for (const b of buildings) select.add(new Option(b.names?.[lang] ?? b.name, b.id, false, b.id === id));
  select.addEventListener('change', () => {
    query.set('building', select.value);
    location.href = `${location.pathname}?${query}`;
  });
  select.slot = 'building';
  viewer.append(select);
}
/** Asks for the present states while the page can be seen. */
async function follow(address: string) {
  for (;;) {
    if (!document.hidden) {
      viewer.live = await fetch(address).then(
        async (answer) => (answer.ok ? ((await answer.json()) as Live) : { states: [], problem: 'unexpected' }),
        () => ({ states: [], problem: 'gone' }),
      );
    }
    await new Promise((done) => setTimeout(done, 3000));
  }
}
start();

// A local geometry.json can be dropped on the page; it is read in the browser and goes nowhere.
addEventListener('dragover', (e) => e.preventDefault());
addEventListener('drop', async (e) => {
  e.preventDefault();
  const file = e.dataTransfer?.files[0];
  if (!file) return;
  history.replaceState(null, '', location.pathname);
  viewer.removeAttribute('view');
  viewer.data = JSON.parse(await file.text());
  viewer.replaceChildren();
});
