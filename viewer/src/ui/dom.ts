type Child = Node | string | null | undefined | false;
type Props = Record<string, unknown>;

/** Creates an element. `on…` keys are listeners, booleans toggle attributes, `class` and the rest are attributes. */
export function h<K extends keyof HTMLElementTagNameMap>(tag: K, props: Props = {}, ...children: Child[]): HTMLElementTagNameMap[K] {
  const el = document.createElement(tag);
  for (const [key, value] of Object.entries(props)) {
    if (key.startsWith('on') && typeof value === 'function') el.addEventListener(key.slice(2), value as EventListener);
    else if (key === 'style') el.style.cssText = String(value); // a style attribute would need 'unsafe-inline' in the page's policy
    else if (value === true) el.setAttribute(key, '');
    else if (value !== false && value !== null && value !== undefined) el.setAttribute(key, String(value));
  }
  el.append(...children.filter((c): c is Node | string => c !== null && c !== undefined && c !== false));
  return el;
}

/** Drawn for this project on a 24 px grid. */
const PATHS = {
  menu: 'M4 6h16M4 12h16M4 18h10',
  search: 'M11 18a7 7 0 1 0 0-14 7 7 0 0 0 0 14ZM20 20l-4-4',
  close: 'M6 6l12 12M18 6L6 18',
  orbit: 'M12 3l8 4.5v9L12 21l-8-4.5v-9L12 3ZM4 7.5l8 4.5 8-4.5M12 12v9',
  top: 'M4 4h16v16H4zM4 10h8v10M12 4v2.5M12 14h8',
  walk: 'M13 4.5a1.4 1.4 0 1 1-2.8 0 1.4 1.4 0 0 1 2.8 0M9 21l2-6-2-2.5L10 8l3 .5 2 3 3 1M9.8 8.5L7 10l-.7 3.5M11 15l3 2 1 4',
  solid: 'M5 8l7-4 7 4v8l-7 4-7-4z',
  xray: 'M5 8l7-4 7 4v8l-7 4-7-4zM5 8l7 4 7-4M12 12v8M12 4v5M5 16l5-3M19 16l-5-3',
  wire: 'M4 4h16v16H4zM4 12h16M12 4v16',
  cover: 'M3 12l9-7 9 7M6 10v9h12v-9',
  front: 'M4 4l6 3h10v10H10M10 7v10L4 20V4M4 20h10v-3',
  section: 'M4 12h16M7 8V4h10v4M7 16v4h10v-4M2 12h.01M22 12h.01',
  ruler: 'M3 16L16 3l5 5L8 21zM7 12l2 2M10 9l2 2M13 6l2 2',
  dims: 'M3 7v10M21 7v10M3 12h18M6 9l-3 3 3 3M18 9l3 3-3 3',
  shutter: 'M4 4h16v4H4zM6 8v12h12V8M6 12h12M6 16h12',
  lamp: 'M9 18h6M10 21h4M8.5 15c-1.6-1.2-2.5-2.9-2.5-5a6 6 0 1 1 12 0c0 2.1-.9 3.8-2.5 5z',
  link: 'M10 14a4 4 0 0 0 6 .4l3-3a4 4 0 0 0-5.700-5.700l-1 1M14 10a4 4 0 0 0-6-.4l-3 3a4 4 0 0 0 5.700 5.700l1-1',
  relation: 'M7 17a2.500 2.500 0 1 1-5 0 2.500 2.500 0 0 1 5 0M22 7a2.500 2.500 0 1 1-5 0 2.500 2.500 0 0 1 5 0M5 14C6 8 11 6 16.500 7',
  explode: 'M5 15l7 4 7-4M5 9l7-4 7 4-7 4zM12 13v2',
  home: 'M4 12a8 8 0 1 0 2.500-5.800M4 4v4h4',
  sun: 'M12 16a4 4 0 1 0 0-8 4 4 0 0 0 0 8ZM12 2v2M12 20v2M2 12h2M20 12h2M5 5l1.400 1.400M17.600 17.600L19 19M5 19l1.400-1.400M17.600 6.400L19 5',
  chevron: 'M9 6l6 6-6 6',
  tag: 'M4 6h16M4 12h10M4 18h13',
  target: 'M12 19a7 7 0 1 0 0-14 7 7 0 0 0 0 14ZM12 2v5M12 17v5M2 12h5M17 12h5',
  hide: 'M3 3l18 18M10 6.200C16 5 20 9.500 21 12c-.400 1-1.300 2.500-2.700 3.800M6.500 7.500C4.600 8.800 3.400 10.700 3 12c1 2.500 4.500 6.500 9 6.500 1.400 0 2.700-.400 3.800-.900',
  full: 'M14 4h6v6M20 4l-8 8M18 14v6H4V6h6',
  flip: 'M8 4L4 8l4 4M4 8h12M16 12l4 4-4 4M20 16H8',
  eye: 'M3 12c1.500-3.500 4.800-6 9-6s7.500 2.500 9 6c-1.500 3.500-4.800 6-9 6s-7.500-2.500-9-6ZM12 14.500a2.500 2.500 0 1 0 0-5 2.500 2.500 0 0 0 0 5Z',
  more: 'M5 12h.01M12 12h.01M19 12h.01',
  sofa: 'M6 11V8a3 3 0 0 1 3-3h6a3 3 0 0 1 3 3v3M4 10a2 2 0 0 1 2 2v2h12v-2a2 2 0 1 1 3 1.700V18H3v-4.300A2 2 0 0 1 4 10ZM6 18v2M18 18v2',
  layers: 'M12 4l9 5-9 5-9-5zM3 14l9 5 9-5',
  file: 'M6 3h8l4 4v14H6zM14 3v4h4',
  earth: 'M3 9h18M6 5l1 4M12 4v5M18 5l-1 4M3 15h7a3 3 0 0 1 3 3v3M3 19h5',
  building: 'M5 21V4h9v17M14 9h5v12M3 21h18M8 8h3M8 12h3M8 16h3',
};
export type IconName = keyof typeof PATHS;

export function icon(name: IconName, size = 16): SVGSVGElement {
  const ns = 'http://www.w3.org/2000/svg';
  const svg = document.createElementNS(ns, 'svg');
  for (const [k, v] of Object.entries({ viewBox: '0 0 24 24', width: size, height: size, fill: 'none', stroke: 'currentColor', 'stroke-width': 1.75, 'stroke-linecap': 'round', 'stroke-linejoin': 'round', 'aria-hidden': 'true' })) {
    svg.setAttribute(k, String(v));
  }
  const path = document.createElementNS(ns, 'path');
  path.setAttribute('d', PATHS[name]);
  svg.append(path);
  return svg;
}
