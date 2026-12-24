// The planning page: a floor plan to draw planned lines and devices on. What is drawn is sent as one change and becomes
// one version; until then it lives in this page only, with its own undo.
const root = document.querySelector('#planning');
if (root) {
  const data = JSON.parse(root.dataset.plan);
  const { floors, types, devices, text: t, write } = data;
  // a plan that is sent and refused must not be lost: it is kept until the page says it is saved
  const kept = `nosquare.plan.${data.building}`;
  const form = document.querySelector('#plansave');
  const NS = 'http://www.w3.org/2000/svg';
  const el = (tag, attrs = {}, ...children) => {
    const node = document.createElement(tag);
    for (const [k, v] of Object.entries(attrs)) {
      if (k.startsWith('on')) node.addEventListener(k.slice(2), v);
      else if (v !== false && v !== null && v !== undefined) node.setAttribute(k, v === true ? '' : v);
    }
    node.append(...children.filter((c) => c !== null && c !== undefined && c !== false));
    return node;
  };
  const shape = (tag, attrs) => {
    const node = document.createElementNS(NS, tag);
    for (const [k, v] of Object.entries(attrs)) node.setAttribute(k, v);
    return node;
  };
  const outside = () => floors[at]?.id === '';
  let at = Math.max(0, floors.findIndex((f) => f.devices.length || f.lines.length || f.rooms.length));
  let draft = null; // { mode: 'line'|'device', id, type, size, name, conduit, startType, endType, height, points: [] }
  let past = [];
  let others = false; // lines and devices of other trades than the one being planned are shown only when asked for
  let more = false;
  let marked = null; // [x, y] of the place a finding is about
  let view = null; // { x, y, w, h } in plan millimetres, y pointing down

  // every change of the draft goes through here, so that it can be taken back
  const change = (fn) => { past.push(JSON.stringify(draft)); if (past.length > 100) past.shift(); fn(); draw(); };
  const undo = () => { if (past.length) { draft = JSON.parse(past.pop()); draw(); } };
  const start = (mode) => {
    draft = { mode, id: '', type: mode === 'line' ? 'elec:cable' : 'elec:socket', size: '', name: '', conduit: '', startType: '', endType: '',
      cm: 30, depth: outside() ? 60 : null, points: [] };
    past = [];
    draw();
  };

  const bounds = () => {
    const f = floors[at];
    // a storey is framed by its walls, not by what runs out into the garden
    const house = [...f.rooms.flatMap((r) => r.polygon), ...(f.walls ?? []).flat()];
    const all = house.length ? house : [...(f.outlines ?? []).flat(), ...f.devices.map((d) => [d.x, d.y]),
      ...f.lines.flatMap((l) => l.points.map((p) => [p.x, p.y]))];
    if (!all.length) return { x: -5000, y: -5000, w: 10000, h: 10000 };
    const xs = all.map((p) => p[0]); const ys = all.map((p) => -p[1]);
    const x = Math.min(...xs); const y = Math.min(...ys);
    const w = Math.max(1000, Math.max(...xs) - x); const h = Math.max(1000, Math.max(...ys) - y);
    return { x: x - w * 0.06, y: y - h * 0.06, w: w * 1.12, h: h * 1.12 };
  };

  const trade = (type) => (type ?? '').split(':')[0];
  const planning = () => {
    if (draft) return new Set([trade(draft.type)]);
    const planned = floors.flatMap((f) => [...f.lines, ...f.devices]).filter((x) => x.planned).map((x) => trade(x.type));
    return new Set(planned.length ? planned : ['elec']);
  };
  const visible = (x, trades = planning()) => x.planned || others || trades.has(trade(x.type));

  // What a tap is meant to hit: a device, a corner, a wall, else a grid of 5 cm.
  const snap = (x, y, reach) => {
    const f = floors[at];
    let best = null;
    const offer = (distance, value) => { if (distance <= reach && (!best || distance < best.d)) best = { d: distance, ...value }; };
    for (const d of f.devices.filter((d) => visible(d))) offer(Math.hypot(d.x - x, d.y - y) * 0.6, { x: d.x, y: d.y, node: d.id, label: d.name });
    if (best) return best;
    for (const r of f.rooms) {
      for (let i = 0; i < r.polygon.length; i += 1) {
        const [ax, ay] = r.polygon[i]; const [bx, by] = r.polygon[(i + 1) % r.polygon.length];
        offer(Math.hypot(ax - x, ay - y) * 0.7, { x: ax, y: ay });
        const len = (bx - ax) ** 2 + (by - ay) ** 2;
        if (!len) continue;
        const s = Math.max(0, Math.min(1, ((x - ax) * (bx - ax) + (y - ay) * (by - ay)) / len));
        const px = ax + s * (bx - ax); const py = ay + s * (by - ay);
        offer(Math.hypot(px - x, py - y), { x: Math.round(px), y: Math.round(py) });
      }
    }
    return best ?? { x: Math.round(x / 50) * 50, y: Math.round(y / 50) * 50 };
  };
  // farther than this from every room, a place on the ground floor is in the garden
  const inGarden = (x, y) => floors[at].rooms.every(({ polygon }) => {
    let inside = false;
    return polygon.every(([ax, ay], i) => {
      const [bx, by] = polygon[(i + 1) % polygon.length];
      if (ay > y !== by > y && x < ax + ((y - ay) / (by - ay)) * (bx - ax)) inside = !inside;
      const len = (bx - ax) ** 2 + (by - ay) ** 2;
      const s = len ? Math.max(0, Math.min(1, ((x - ax) * (bx - ax) + (y - ay) * (by - ay)) / len)) : 0;
      return Math.hypot(ax + s * (bx - ax) - x, ay + s * (by - ay) - y) > 600;
    }) && !inside;
  });
  const point = (s) => {
    const garden = !outside() && floors[at].ground && inGarden(s.x, s.y);
    const out = outside() || garden;
    // a new point gets what the field shows; where the points differ, the usual value, and the list shows it
    const { value } = common(out);
    return { x: s.x, y: s.y, node: s.node ?? '', label: s.label ?? '', cm: value !== '' ? value : out ? draft.depth ?? null : draft.cm, out };
  };

  const svg = shape('svg', { class: 'plan', role: 'img' });
  const toPlan = (event) => {
    const p = new DOMPoint(event.clientX, event.clientY).matrixTransform(svg.getScreenCTM().inverse());
    return [p.x, -p.y];
  };
  // millimetres of the plan per pixel: the view is fitted into the picture whole
  const unit = () => Math.max(view.w / Math.max(1, svg.clientWidth), view.h / Math.max(1, svg.clientHeight));

  const render = () => {
    const f = floors[at];
    view ??= bounds();
    svg.setAttribute('viewBox', `${view.x} ${view.y} ${view.w} ${view.h}`);
    const u = unit();
    const path = (ring, close) => ring.map(([x, y], i) => `${i ? 'L' : 'M'}${x} ${-y}`).join('') + (close ? 'Z' : '');
    const parts = [];
    const trades = planning();
    const text = (content, x, y, size, name) => {
      const node = shape('text', { class: name, x, y: -y, 'font-size': size * u });
      node.textContent = content;
      return node;
    };
    for (const ring of f.outlines ?? []) parts.push(shape('path', { class: 'outline', d: path(ring, true) }));
    for (const r of f.rooms) parts.push(shape('path', { class: 'room', d: path(r.polygon, true) }));
    for (const ring of f.walls ?? []) parts.push(shape('path', { class: 'wall', d: path(ring, true) }));
    for (const o of f.openings ?? []) {
      parts.push(shape('path', { class: `opening ${o.kind}`, d: path(o.polygon, true) }));
      const [a, b, c, e] = o.polygon;
      const mid = (p, q) => [(p[0] + q[0]) / 2, (p[1] + q[1]) / 2];
      if (o.kind === 'window') parts.push(shape('path', { class: 'leaf', d: path([mid(a, e), mid(b, c)], false) }));
      for (const [hinge, closed, open] of o.leaves ?? []) {
        const r = Math.hypot(closed[0] - hinge[0], closed[1] - hinge[1]);
        // which way round the arc goes, seen with y pointing down
        const turn = (closed[0] - hinge[0]) * (open[1] - hinge[1]) - (closed[1] - hinge[1]) * (open[0] - hinge[0]);
        parts.push(shape('path', { class: 'leaf', d: path([hinge, open], false) }),
          shape('path', { class: 'swing', d: `M${open[0]} ${-open[1]}A${r} ${r} 0 0 ${turn > 0 ? 1 : 0} ${closed[0]} ${-closed[1]}` }));
      }
    }
    for (const [x, y, r] of f.trees ?? []) parts.push(shape('circle', { class: 'tree', cx: x, cy: -y, r }));
    const shown = f.lines.filter((l) => draft?.id !== l.id && visible(l, trades));
    for (const l of shown.filter((l) => !l.planned)) parts.push(shape('path', { class: 'run', stroke: l.color || 'currentColor', d: path(l.points.map((p) => [p.x, p.y]), false) }));
    // from far away the recorded devices are only noise
    for (const d of u > 60 ? [] : f.devices.filter((d) => !d.planned && visible(d, trades))) {
      const mark = shape('circle', { class: 'device', fill: d.color || 'currentColor', cx: d.x, cy: -d.y, r: 3.5 * u });
      const title = shape('title', {});
      title.textContent = d.name;
      mark.append(title);
      parts.push(mark);
    }
    const planned = (line, name, color) => {
      const d = path(line.map((p) => [p.x, p.y]), false);
      parts.push(shape('path', { class: 'halo', d }), shape('path', { class: name, stroke: color || 'currentColor', d }));
    };
    for (const l of shown.filter((l) => l.planned)) planned(l.points, 'run planned', l.color);
    for (const d of f.devices.filter((d) => d.planned)) {
      const mark = shape('rect', { class: 'device planned', stroke: d.color || 'currentColor', x: d.x - 6 * u, y: -d.y - 6 * u, width: 12 * u, height: 12 * u });
      const title = shape('title', {});
      title.textContent = d.name;
      mark.append(title);
      parts.push(mark);
    }
    const color = draft && (draft.mode === 'line' ? types.find((x) => x.type === draft.type && (x.system ?? '') === (draft.system ?? ''))?.color : null);
    if (draft?.mode === 'line' && draft.points.length > 1) planned(draft.points, 'run planned chosen', color);
    // names last, so that no line hides them; where two would lie on each other the larger room keeps its name, and the
    // other one shows when one comes closer
    const taken = [];
    const named = f.rooms.map((r) => {
      const xs = r.polygon.map((p) => p[0]); const ys = r.polygon.map((p) => p[1]);
      const [left, right, low, high] = [Math.min(...xs), Math.max(...xs), Math.min(...ys), Math.max(...ys)];
      return { name: r.name, x: (left + right) / 2, y: (low + high) / 2, area: (right - left) * (high - low) };
    }).sort((a, b) => b.area - a.area);
    for (const r of named) {
      const w = r.name.length * 3.8 * u; const h = 8 * u;
      if (taken.some((q) => Math.abs(q.x - r.x) < q.w + w && Math.abs(q.y - r.y) < q.h + h)) continue;
      taken.push({ x: r.x, y: r.y, w, h });
      parts.push(text(r.name, r.x, r.y, 13, 'label'));
    }
    if (marked) parts.push(shape('circle', { class: 'marked', cx: marked[0], cy: -marked[1], r: 18 * u }));
    if (draft?.points.length) {
      draft.points.forEach((p, i) => {
        parts.push(shape('circle', { class: 'handle', cx: p.x, cy: -p.y, r: 9 * u, 'data-point': i }));
        const n = shape('text', { class: 'number', x: p.x, y: -p.y, 'font-size': 11 * u });
        n.textContent = i + 1;
        parts.push(n);
        const q = draft.points[i + 1];
        if (q && draft.mode === 'line') parts.push(shape('circle', { class: 'middle', cx: (p.x + q.x) / 2, cy: -(p.y + q.y) / 2, r: 6 * u, 'data-middle': i }));
      });
    }
    svg.replaceChildren(...parts);
  };

  // one finger or the mouse: drag a point to move it, drag elsewhere to move the plan, tap to add
  let drag = null;
  svg.addEventListener('pointerdown', (e) => {
    const handle = e.target.dataset?.point;
    drag = { x: e.clientX, y: e.clientY, from: { ...view }, handle: handle === undefined ? -1 : Number(handle), middle: e.target.dataset?.middle, moved: false, before: JSON.stringify(draft) };
    svg.setPointerCapture(e.pointerId);
  });
  svg.addEventListener('pointermove', (e) => {
    if (!drag) return;
    if (Math.hypot(e.clientX - drag.x, e.clientY - drag.y) > 6) drag.moved = true;
    if (!drag.moved) return;
    if (drag.handle >= 0) {
      const s = snap(...toPlan(e), 14 * unit());
      Object.assign(draft.points[drag.handle], { x: s.x, y: s.y, node: s.node ?? '', label: s.label ?? '' });
    } else {
      view = { ...view, x: drag.from.x - (e.clientX - drag.x) * unit(), y: drag.from.y - (e.clientY - drag.y) * unit() };
    }
    render();
  });
  svg.addEventListener('pointerup', (e) => {
    const was = drag; drag = null;
    if (!was || !draft) return;
    if (was.moved) {
      if (was.handle >= 0) { past.push(was.before); draw(); }
      return;
    }
    if (was.handle >= 0) return;
    if (was.middle !== undefined) {
      const i = Number(was.middle);
      const a = draft.points[i]; const b = draft.points[i + 1];
      change(() => draft.points.splice(i + 1, 0, { x: Math.round((a.x + b.x) / 2), y: Math.round((a.y + b.y) / 2), node: '', label: '', cm: a.cm, out: a.out && b.out }));
      return;
    }
    const s = snap(...toPlan(e), 18 * unit());
    // upstairs there is no garden to step into
    if (!outside() && !floors[at].ground && inGarden(s.x, s.y)) return;
    change(() => { if (draft.mode === 'device') draft.points = [point({ x: s.x, y: s.y })]; else draft.points.push(point(s)); });
  });
  const zoom = (factor) => {
    view = { x: view.x + view.w * (1 - factor) / 2, y: view.y + view.h * (1 - factor) / 2, w: view.w * factor, h: view.h * factor };
    render();
  };

  const place = (p) => {
    const value = Number.isFinite(p.cm) ? p.cm * 10 : undefined;
    return p.out ? { x: p.x, y: p.y, depth: value } : { storey: floors[at].id, x: p.x, y: p.y, height: value };
  };
  const end = (p, type) => (p.node ? { node: p.node } : { type: type || undefined, ...place(p) });
  const send = () => {
    const d = draft;
    const request = d.mode === 'device'
      ? { type: d.type, name: d.name, ...place(d.points[0]) }
      : { id: d.id || undefined, type: d.type, system: d.system || undefined, name: d.name, conduit: d.conduit,
        clear: d.id ? ['name', 'size', 'conduit'].filter((k) => d[k] === '') : undefined,
        size: d.size === '' ? undefined : Number(d.size.replace(',', '.')),
        from: end(d.points[0], d.startType), via: d.points.slice(1, -1).map(place), to: end(d.points.at(-1), d.endType) };
    form.elements.do.value = d.mode;
    form.elements.request.value = JSON.stringify(request);
    try { sessionStorage.setItem(kept, JSON.stringify({ at, draft })); } catch { /* storage is off */ }
    draft = null;
    form.requestSubmit();
  };

  const field = (label, value, set, attrs = {}) => el('label', {}, label, el('input', { value, ...attrs, onchange: (e) => change(() => set(e.target.value)) }));
  const choose = (label, options, value, set) => el('label', {}, label, el('select', { onchange: (e) => change(() => set(e.target.value)) },
    ...options.map((o) => el('option', { value: o.type, selected: o.type === value }, o.name))));
  const button = (label, onclick, attrs = {}) => el('button', { type: 'button', class: 'btn', onclick, ...attrs }, label);

  const tools = el('div', { class: 'tools' });
  // how much of this floor is left out because it belongs to another trade
  const hidden = () => {
    const trades = planning();
    const f = floors[at];
    return [...f.lines.filter((l) => draft?.id !== l.id), ...f.devices].filter((x) => !x.planned && !trades.has(trade(x.type))).length;
  };
  const bar = () => el('div', { class: 'row', role: 'group', 'aria-label': t.floor }, ...floors.map((f, i) => button(f.name, () => {
    if (draft?.points.length) return; // a draft stays on its floor
    at = i; view = null; marked = null; draw();
  }, { 'aria-pressed': String(i === at), disabled: Boolean(draft?.points.length) && i !== at })),
  el('span', { class: 'gap' }),
  el('label', { class: 'inline' }, el('input', { type: 'checkbox', checked: others, onchange: (e) => { others = e.target.checked; render(); } }), ` ${t.others} (${hidden()})`),
  button('+', () => zoom(0.75), { 'aria-label': t.zoom_in }), button('−', () => zoom(1.33), { 'aria-label': t.zoom_out }),
  button('⤢', () => { view = null; marked = null; render(); }, { 'aria-label': t.fit, title: t.fit }));

  // one height for every point in a room and one depth for every point outside, unless somebody sets them one by one
  const common = (out) => {
    const free = draft.points.filter((p) => !p.node && Boolean(p.out) === out);
    if (!free.length) return { value: (out ? draft.depth : draft.cm) ?? '' };
    return free.every((p) => p.cm === free[0].cm) ? { value: free[0].cm ?? '' } : { value: '', placeholder: t.various };
  };
  // "60", "60 cm" or "62,5"; anything else is refused and the field shows what it was before
  const centimetres = (text, then) => {
    const typed = text.trim().replace(/\s*cm$/i, '').replace(',', '.');
    const n = typed === '' ? null : Number(typed);
    if (n !== null && !Number.isFinite(n)) return draw();
    return change(() => then(n));
  };
  const set = (out, cm) => {
    if (out) draft.depth = cm; else draft.cm = cm;
    for (const p of draft.points) if (Boolean(p.out) === out) p.cm = cm;
  };
  const measure = (out) => {
    const { value, placeholder } = common(out);
    return el('div', {}, el('label', {}, out ? t.depth : t.height,
      el('input', { value, placeholder, inputmode: 'numeric', onchange: (e) => centimetres(e.target.value, (cm) => set(out, cm)) })),
    el('div', { class: 'row chips', role: 'group', 'aria-label': t.quick }, ...(out ? [40, 60, 80] : [30, 105, 230]).map((cm) => button(`${cm}`, () => change(() => set(out, cm)), { class: 'btn small' }))));
  };

  const panel = () => {
    if (!write) return [];
    if (!draft) return [el('div', { class: 'row' }, button(t.draw_line, () => start('line'), { class: 'btn primary' }), button(t.draw_device, () => start('device')))];
    const d = draft;
    const line = d.mode === 'line';
    const ends = [{ type: '', name: t.no_device }, ...devices];
    const inside = d.points.some((p) => !p.out) || !d.points.length && !outside();
    const out = d.points.some((p) => p.out) || !d.points.length && outside();
    return [
      el('p', { class: 'muted small' }, d.id ? `${t.change_line}. ` : '', line ? t.tap : t.tap_device),
      el('div', { class: 'fields' },
        line ? choose(t.kind, types.map((x) => ({ type: `${x.type}|${x.system ?? ''}`, name: x.name })), `${d.type}|${d.system ?? ''}`, (v) => { [d.type, d.system] = v.split('|'); }) : choose(t.device, devices, d.type, (v) => { d.type = v; }),
        inside && measure(false),
        out && measure(true),
        field(t.name, d.name, (v) => { d.name = v; }, { maxlength: 120 })),
      line && el('details', { class: 'more', open: more, ontoggle: (e) => { more = e.target.open; } }, el('summary', {}, t.more), el('div', { class: 'fields' },
        field(t.size, d.size, (v) => { d.size = v; }, { inputmode: 'decimal' }),
        field(t.conduit, d.conduit, (v) => { d.conduit = v; }, { maxlength: 120 }),
        !d.id && choose(t.start, ends, d.startType, (v) => { d.startType = v; }),
        !d.id && choose(t.end, ends, d.endType, (v) => { d.endType = v; })),
      d.points.length > 0 && el('ol', { class: 'points', 'aria-label': t.points }, ...d.points.map((p, i) => el('li', {},
        p.label && el('span', {}, p.label),
        !p.node && el('label', { class: 'inline' }, p.out ? t.depth_short : t.height_short,
          el('input', { value: p.cm ?? '', inputmode: 'numeric', size: 4, onchange: (e) => centimetres(e.target.value, (cm) => { p.cm = cm; }) }), 'cm'),
        button('×', () => change(() => d.points.splice(i, 1)), { 'aria-label': `${t.remove_point} ${i + 1}` }))))),
      el('div', { class: 'row actions' },
        button(t.save, send, { class: 'btn primary', disabled: d.points.length < (line ? 2 : 1) }),
        button(t.undo, undo, { disabled: !past.length }),
        button(t.cancel, () => { draft = null; try { sessionStorage.removeItem(kept); } catch { /* storage is off */ } draw(); })),
    ];
  };
  const draw = () => {
    tools.replaceChildren(...panel().filter(Boolean));
    floorBar.replaceChildren(bar());
    // a place on another floor cannot be shown while something is being drawn here
    for (const b of document.querySelectorAll('[data-show]')) b.disabled = Boolean(draft?.points.length) && b.dataset.show.split('|')[0] !== floors[at].id;
    render();
  };

  const floorBar = el('div', { class: 'floors' });
  const aside = el('div', { class: 'aside' }, tools, document.querySelector('#beside'));
  root.append(floorBar, svg, aside);
  try {
    if (data.saved) {
      sessionStorage.removeItem(kept);
      // once is enough: loaded again from this address, a later draft that was refused must not be thrown away
      history.replaceState(null, '', location.pathname);
    }
    const before = write && JSON.parse(sessionStorage.getItem(kept));
    if (before?.draft && floors[before.at]) ({ at, draft } = before);
  } catch { /* storage is off or holds nothing usable */ }
  draw();
  new ResizeObserver(() => render()).observe(svg);

  // change a planned line that lies on one floor
  for (const b of document.querySelectorAll('[data-change]')) {
    const id = b.dataset.change;
    // the storey it runs on; a line in the garden only is drawn on the plot
    const all = floors.map((f, i) => [f, i]).filter(([f]) => f.lines.some((l) => l.id === id));
    const storeys = all.filter(([f]) => f.id !== '');
    const on = storeys.length ? storeys : all;
    if (!on.length) continue;
    b.hidden = false;
    b.addEventListener('click', () => {
      if (on.length > 1) { b.after(el('p', { class: 'muted small' }, t.not_here)); b.disabled = true; return; }
      const [floor, index] = on[0];
      const l = floor.lines.find((x) => x.id === id);
      at = index; view = null; start('line');
      draft.id = id; draft.type = l.type; draft.name = l.name ?? '';
      draft.size = l.size ?? ''; draft.conduit = l.conduit ?? '';
      draft.system = types.some((x) => x.type === l.type && x.system === l.system) ? l.system : '';
      draft.points = l.points.map((p, i) => {
        let node = i === 0 ? l.from : i === l.points.length - 1 ? l.to : '';
        // an open end that only this line has can be moved and given a height like any point
        if (node.startsWith('n-plan-end-') && !floors.some((f) => f.lines.some((x) => x.id !== l.id && (x.from === node || x.to === node)))) node = '';
        const mm = p.outside ? p.depth : p.height;
        return { x: p.x, y: p.y, node, label: floor.devices.find((d) => d.id === node)?.name ?? '', cm: mm === undefined ? null : Math.round(mm / 10), out: Boolean(p.outside) };
      });
      draw();
      root.scrollIntoView({ behavior: 'smooth' });
    });
  }
  // show the place a finding is about
  for (const b of document.querySelectorAll('[data-show]')) {
    const [floor, x, y] = b.dataset.show.split('|');
    const index = floors.findIndex((f) => f.id === floor);
    if (index < 0) continue;
    b.hidden = false;
    b.addEventListener('click', () => {
      if (draft?.points.length && at !== index) return;
      at = index;
      marked = [Number(x), Number(y)];
      const ratio = svg.clientHeight / Math.max(1, svg.clientWidth);
      view = { x: marked[0] - 6000, y: -marked[1] - 6000 * ratio, w: 12000, h: 12000 * ratio };
      draw();
      root.scrollIntoView({ behavior: 'smooth' });
    });
  }
  window.addEventListener('beforeunload', (e) => { if (draft?.points.length) e.preventDefault(); });
}
