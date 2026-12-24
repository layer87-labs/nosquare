// The form for a distribution board. What is typed stays in this browser until it is saved as one version.
const root = document.querySelector('#boardedit');
if (root) {
  const data = JSON.parse(root.dataset.board);
  const { there, text: t } = data;
  const form = document.querySelector('#boardsave');
  const USUAL = { breaker: [1, false, 1], breaker3: [3, false, 3], rcd: [3, true, 4], main_switch: [3, false, 3], free: [0, false, 1] };
  const RATINGS = [6, 10, 13, 16, 20, 25, 32, 35, 40, 50, 63];
  const el = (tag, attrs = {}, ...children) => {
    const node = document.createElement(tag);
    for (const [k, v] of Object.entries(attrs)) {
      if (k.startsWith('on')) node.addEventListener(k.slice(2), v);
      else if (v !== false && v !== null && v !== undefined) node.setAttribute(k, v === true ? '' : v);
    }
    node.append(...children.filter((c) => c !== null && c !== undefined && c !== false));
    return node;
  };
  const choose = (options, value, onchange, label) => el('label', {}, label, el('select', { onchange: (e) => onchange(e.target.value) },
    ...options.map(([v, name]) => el('option', { value: v, selected: v === value }, name))));

  let draft = null; // { head, box: node or '', name, room, wall, rows, modules, devices, removed, selected, row }
  let old = null; // a draft made on an older version of the building
  const key = (box) => `nosquare.board.${data.account}.${data.building}.${box || 'new'}`;
  // left over from a save that was refused; only the save of this page may drop a draft
  try { sessionStorage.removeItem('nosquare.board.sent'); } catch { /* storage is off */ }
  const store = {
    get: (k) => { try { return JSON.parse(localStorage.getItem(k)); } catch { return null; } },
    set: (k, v) => { try { localStorage.setItem(k, JSON.stringify(v)); } catch { /* no room: the page still works */ } },
    drop: (k) => { try { localStorage.removeItem(k); } catch { /* nothing to do */ } },
  };
  const fresh = (node) => {
    const have = there.boxes.find((b) => b.node === node);
    return { head: data.head, box: have?.node ?? '', name: have?.name ?? t.name_default, room: there.rooms[0]?.id ?? '', wall: 0,
      rows: have?.rows || 0, modules: have?.modules || 12, sized: [], removed: [], selected: null, row: 1, dirty: false,
      devices: (have?.devices ?? []).map((d) => ({ ...d })) };
  };
  // what has been touched is all that is sent for a device that was there, so that what others have written stays
  const touch = (d, field) => { d.edited = true; d.touched = [...new Set([...(d.touched ?? []), field])]; };
  // A draft made on an older version, laid over the box as it is now: new devices stay new, of the others only what was
  // touched here, and what somebody else has taken out stays out.
  const rebased = (kept) => {
    draft = { ...fresh(kept.box), name: kept.name, room: kept.room, wall: kept.wall, row: kept.row, sized: kept.sized ?? [], dirty: true };
    for (const field of draft.sized) draft[field] = kept[field];
    draft.removed = kept.removed.filter((id) => draft.devices.some((d) => d.id === id));
    draft.devices = draft.devices.filter((d) => !draft.removed.includes(d.id));
    for (const mine of kept.devices) {
      const there = mine.id && draft.devices.find((d) => d.id === mine.id);
      if (there) {
        for (const field of mine.touched ?? []) { there[field] = mine[field]; touch(there, field); }
      } else if (mine.added) {
        const d = { ...mine };
        // its place may be taken meanwhile
        if (inRow(d.row).some((o) => d.slot < o.slot + widthOf(o) && o.slot < d.slot + widthOf(d))) place(d);
        draft.devices.push(d);
      }
    }
    draft.rows = Math.max(draft.rows, ...draft.devices.map((d) => d.row));
  };
  // behind the last one of the row, or in the next row with room
  const place = (d) => {
    while (endOf(d.row) + widthOf(d) > draft.modules + 1 && endOf(d.row) > 1 && d.row < 20) d.row++;
    d.slot = endOf(d.row);
  };
  const open = (node) => {
    draft = fresh(node);
    old = null;
    const kept = store.get(key(draft.box));
    if (kept?.devices && kept.head === data.head) draft = kept;
    else if (kept?.dirty) old = kept;
    draw();
  };
  const changed = () => { draft.dirty = true; store.set(key(draft.box), draft); draw(); };

  const widthOf = (d) => d.width || 1;
  const inRow = (row) => draft.devices.filter((d) => d.row === row).sort((a, b) => a.slot - b.slot);
  const endOf = (row) => inRow(row).reduce((end, d) => Math.max(end, d.slot + widthOf(d)), 1);
  const nextLabel = (prefix) => {
    const used = new Set(draft.devices.map((d) => (d.label ?? '').toUpperCase()));
    let n = 1;
    while (used.has(prefix + n)) n++;
    return prefix + n;
  };
  // rating and characteristic of the last device of the kind: a row of breakers is mostly alike
  const last = (kind, field) => [...draft.devices].reverse().find((d) => d.kind === kind && d[field])?.[field];

  const add = (usual, other) => {
    const [poles, neutral, width] = USUAL[usual] ?? [1, false, 1];
    const kind = usual === 'breaker3' ? 'breaker' : usual === 'other' ? other : usual;
    const d = { kind, row: draft.row, slot: 1, width, label: '', text: '', state: 'assumed', added: true, edited: true, n: Date.now() + Math.random() };
    place(d);
    draft.rows = Math.max(draft.rows, d.row);
    if (poles) Object.assign(d, { poles, neutral });
    if (kind === 'breaker' || kind === 'rcbo') Object.assign(d, { label: nextLabel('F'), rating: last(kind, 'rating') ?? 16, characteristic: last(kind, 'characteristic') ?? 'B' });
    if (kind === 'rcd') Object.assign(d, { label: nextLabel('Q'), rating: last(kind, 'rating') ?? 40, residual_ma: last(kind, 'residual_ma') ?? 30 });
    if (kind === 'main_switch') Object.assign(d, { label: nextLabel('Q'), rating: last(kind, 'rating') ?? 63 });
    draft.devices.push(d);
    draft.row = d.row;
    draft.selected = ident(d);
    changed();
  };
  const ident = (d) => d.id ?? String(d.n);
  const edit = (d, field, value) => { d[field] = value; touch(d, field); changed(); };
  // without drawing the page anew: the keyboard stays, and a tap on a button that ends the typing is not lost
  const typed = (d, field, value) => {
    d[field] = value;
    touch(d, field);
    draft.dirty = true;
    store.set(key(draft.box), draft);
    root.querySelector('.cabinet')?.replaceWith(box());
    const warning = root.querySelector('.twice');
    if (warning) warning.hidden = !twice(d);
  };

  const nameOfKind = (d) => t[d.kind === 'breaker' && d.poles === 3 ? 'breaker3' : d.kind] ?? data.kinds.find(([k]) => k === d.kind)?.[1] ?? d.kind;
  const purposeless = (d) => (d.kind === 'breaker' || d.kind === 'rcbo') && !d.text?.trim() && !d.circuits?.length && !d.channels?.length;
  const twice = (d) => d.label && draft.devices.some((o) => o !== d && (o.label ?? '').toUpperCase() === d.label.toUpperCase());

  const box = () => {
    const rows = Math.max(draft.rows, 1, ...draft.devices.map((d) => d.row));
    const modules = Math.max(draft.modules, ...draft.devices.map((d) => d.slot + widthOf(d) - 1));
    return el('div', { class: 'cabinet' }, el('div', { class: 'cabinet-rows' }, ...Array.from({ length: rows }, (_, i) => {
      const rail = el('div', { class: 'cabinet-row' + (draft.row === i + 1 ? ' here' : ''), 'aria-label': `${t.row} ${i + 1}`,
        onclick: () => { draft.row = i + 1; draft.selected = null; draw(); } });
      rail.style.minWidth = `${modules * 24}px`;
      for (const d of inRow(i + 1)) {
        const part = el('button', { type: 'button', class: `part kind-${d.kind}` + (ident(d) === draft.selected ? ' chosen' : '') + (purposeless(d) || twice(d) ? ' open' : ''),
          'aria-label': [d.label, nameOfKind(d), d.text].filter(Boolean).join(' '),
          onclick: (e) => { e.stopPropagation(); draft.row = d.row; draft.selected = ident(d); draw(); } },
          el('b', {}, d.label || (d.kind === 'free' ? '' : '·')),
          el('small', {}, d.rating ? `${d.characteristic ?? ''}${d.rating}` : ''));
        part.style.left = `${((d.slot - 1) / modules) * 100}%`;
        part.style.width = `${(widthOf(d) / modules) * 100}%`;
        rail.append(part);
      }
      return rail;
    })));
  };

  const chips = (values, current, pick, shown = String) => el('div', { class: 'chips' }, ...values.map((v) =>
    el('button', { type: 'button', class: 'chip', 'aria-pressed': String(v === current), onclick: () => pick(v) }, shown(v))));

  const detail = (d) => {
    const protects = ['breaker', 'rcbo', 'rcd', 'main_switch'].includes(d.kind);
    const words = () => (d.text ?? '').split(', ').filter(Boolean);
    return el('section', { class: 'card detail' },
      el('h2', {}, [d.label, nameOfKind(d)].filter(Boolean).join(' · ')),
      d.kind !== 'free' && d.kind !== 'blank' && el('label', {}, t.label, el('input', { value: d.label ?? '', maxlength: 20, autocapitalize: 'characters',
        oninput: (e) => typed(d, 'label', e.target.value.trim()) })),
      el('p', { class: 'notice bad twice', role: 'alert', hidden: !twice(d) }, t.twice),
      (d.kind === 'breaker' || d.kind === 'rcbo') && el('div', {}, el('p', {}, t.characteristic), chips(['B', 'C', 'D', 'K'], d.characteristic, (v) => edit(d, 'characteristic', v))),
      protects && el('div', {}, el('p', {}, t.rating), chips(RATINGS, d.rating, (v) => edit(d, 'rating', v), (v) => `${v} A`)),
      (d.kind === 'rcd' || d.kind === 'rcbo') && el('div', {}, el('p', {}, t.residual), chips([10, 30, 100, 300], d.residual_ma, (v) => edit(d, 'residual_ma', v), (v) => `${v} mA`)),
      d.kind !== 'free' && d.kind !== 'blank' && el('div', {},
        el('label', {}, t.what, el('input', { value: d.text ?? '', maxlength: 200, placeholder: t.what_hint, oninput: (e) => typed(d, 'text', e.target.value) })),
        there.rooms.length > 0 && el('details', {}, el('summary', {}, t.rooms), chips(there.rooms.map((r) => r.name), undefined,
          (name) => edit(d, 'text', (words().includes(name) ? words().filter((w) => w !== name) : [...words(), name]).join(', ').slice(0, 200)))),
        there.circuits.length > 0 && el('details', { open: Boolean(d.circuits?.length) }, el('summary', {}, t.circuits), ...there.circuits.map((c) =>
          el('label', { class: 'tick' }, el('input', { type: 'checkbox', checked: d.circuits?.includes(c.id),
            onchange: (e) => edit(d, 'circuits', e.target.checked ? [...(d.circuits ?? []), c.id] : d.circuits.filter((x) => x !== c.id)) }), c.name))),
        (d.kind === 'breaker' || d.kind === 'rcbo') && el('p', { class: 'small muted' }, t.no_purpose)),
      el('label', { class: 'tick' }, el('input', { type: 'checkbox', checked: d.state === 'known', onchange: (e) => edit(d, 'state', e.target.checked ? 'known' : 'assumed') }), t.sure),
      choose([...new Set([1, 2, 3, 4, 6, 8, widthOf(d)])].sort((a, b) => a - b).map((w) => [String(w), String(w)]), String(widthOf(d)), (v) => {
        // what follows in the row moves along
        const by = Number(v) - widthOf(d);
        for (const o of inRow(d.row)) if (o !== d && o.slot > d.slot) { o.slot = Math.max(d.slot + Number(v), o.slot + by); touch(o, 'slot'); }
        edit(d, 'width', Number(v));
      }, t.width),
      el('div', { class: 'pair' },
        el('button', { type: 'button', class: 'btn', onclick: () => { draft.selected = null; draw(); } }, t.done),
        el('button', { type: 'button', class: 'btn danger', onclick: () => {
          if (d.id) draft.removed.push(d.id);
          draft.devices = draft.devices.filter((o) => o !== d);
          draft.selected = null;
          changed();
        } }, t.remove)));
  };

  const setup = () => el('section', { class: 'card' },
    choose([['', t.new_box], ...there.boxes.map((b) => [b.node, b.name])].filter(([v]) => v || there.rooms.length), draft.box, open, t.box),
    !draft.box && el('label', {}, t.name, el('input', { value: draft.name, maxlength: 80, oninput: (e) => { draft.name = e.target.value; store.set(key(''), draft); } })),
    !draft.box && choose(there.rooms.map((r) => [r.id, r.name]), draft.room, (v) => { draft.room = v; draft.wall = 0; changed(); }, t.room),
    !draft.box && choose((there.rooms.find((r) => r.id === draft.room)?.walls ?? []).map((w, i) => [String(i), w.label]), String(draft.wall), (v) => { draft.wall = Number(v); changed(); }, t.wall));

  const sizes = () => el('section', { class: 'card sizes' },
    choose(Array.from({ length: 8 }, (_, i) => [String(i + 1), String(i + 1)]).concat(draft.rows > 8 ? [[String(draft.rows), String(draft.rows)]] : []), String(draft.rows || 2),
      (v) => { draft.rows = Math.max(Number(v), ...draft.devices.map((d) => d.row)); draft.row = Math.min(draft.row, draft.rows); draft.sized = [...new Set([...draft.sized, 'rows'])]; changed(); }, t.rows),
    choose([...new Set([8, 12, 13, 14, 18, 24, draft.modules])].sort((a, b) => a - b).map((m) => [String(m), String(m)]), String(draft.modules), (v) => { draft.modules = Number(v); draft.sized = [...new Set([...draft.sized, 'modules'])]; changed(); }, t.modules));

  function draw() {
    const started = draft.rows > 0;
    const chosen = draft.devices.find((d) => ident(d) === draft.selected);
    const parts = [
      old && el('div', { class: 'notice' }, el('p', {}, t.draft_old),
        el('div', { class: 'pair' },
          el('button', { type: 'button', class: 'btn', onclick: () => { rebased(old); old = null; changed(); } }, t.draft_use),
          el('button', { type: 'button', class: 'btn', onclick: () => { store.drop(key(draft.box)); old = null; draw(); } }, t.discard))),
      setup(), sizes(),
      !started && el('button', { type: 'button', class: 'btn primary', onclick: () => { draft.rows = 2; draft.sized = ['rows']; changed(); } }, t.start),
      started && box(),
      started && !chosen && el('section', { class: 'card' },
        el('h2', {}, `${t.add} · ${t.row} ${draft.row}`),
        el('div', { class: 'keys' }, ...Object.keys(USUAL).map((u) => el('button', { type: 'button', class: 'btn', onclick: () => add(u) }, t[u]))),
        el('select', { 'aria-label': t.other, onchange: (e) => e.target.value && add('other', e.target.value) },
          ...[['', t.other], ...data.kinds].map(([v, name]) => el('option', { value: v }, name)))),
      chosen && detail(chosen),
      started && draft.dirty && el('p', { class: 'small muted' }, t.draft_kept),
      draft.dirty && el('button', { type: 'button', class: 'link', onclick: () => {
        if (!confirm(t.discard_confirm)) return;
        store.drop(key(draft.box));
        open(draft.box);
      } }, t.discard),
    ];
    const at = scrollY;
    root.replaceChildren(...(old ? parts.slice(0, 1) : parts).filter(Boolean));
    scrollTo(0, at);
    form.hidden = !started || Boolean(old);
  }

  form.addEventListener('submit', (event) => {
    const bad = draft.devices.find((d) => d.added && twice(d)) ?? draft.devices.find(twice); // the one typed here
    if (bad) {
      event.preventDefault();
      event.stopImmediatePropagation();
      draft.selected = ident(bad);
      draw();
      return;
    }
    const send = { board: draft.box || draft.name.trim() || t.name_default, remove: draft.removed,
      devices: draft.devices.filter((d) => d.edited).map((d) => {
        const out = {};
        const fields = d.added ? ['kind', 'label', 'text', 'row', 'slot', 'width', 'poles', 'neutral', 'rating', 'characteristic', 'residual_ma', 'circuits', 'state'] : ['id', ...d.touched];
        for (const f of fields) {
          if (d[f] !== undefined) out[f] = d[f];
        }
        return out;
      }) };
    // of the size only what was chosen here, or what the devices need
    const needed = Math.max(1, ...draft.devices.map((d) => d.row));
    if (!draft.box || draft.sized.includes('rows') || needed > (there.boxes.find((b) => b.node === draft.box)?.rows ?? 0)) send.rows = Math.max(draft.rows, needed);
    if (!draft.box || draft.sized.includes('modules')) send.modules = draft.modules;
    if (!draft.box) {
      const room = there.rooms.find((r) => r.id === draft.room);
      send.new = { room: draft.room, edge: room?.walls[draft.wall]?.edge };
    }
    form.elements.board.value = JSON.stringify(send);
    form.elements.name.value = draft.box ? draft.name : send.board;
    // the draft goes when the page after saving says that it has worked
    try { sessionStorage.setItem('nosquare.board.sent', key(draft.box)); } catch { /* the draft then stays, and says it is older */ }
  });

  const wanted = there.boxes.find((b) => b.node === data.wanted) ?? (data.wanted === 'new' ? null : there.boxes[0]);
  open(wanted?.node ?? '');
}
