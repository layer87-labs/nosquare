// The radio map: a tap says what arrives there, and makes that place the one the forms below are about. Everything
// else works without this script.
const card = document.querySelector('#radio');
const view = document.querySelector('#radioview');
if (view) {
  view.querySelector('[data-show]').hidden = true;
  view.addEventListener('change', () => { if (view.reportValidity()) view.requestSubmit(); });
}
// A power needs to say where it comes from. Said before sending, nothing that was typed is lost.
for (const form of document.querySelectorAll('form')) {
  const source = form.elements.namedItem('source');
  const values = [...form.elements].filter((x) => /^(power|gain|db)\./.test(x.name));
  if (!(source instanceof HTMLInputElement) || !values.length) continue;
  const before = new Map(values.map((x) => [x, x.value]));
  const look = () => {
    const same = form.elements.namedItem('same')?.value;
    source.required = !same && values.some((x) => x.value.trim() !== '' && (!x.name.startsWith('db.') || x.value !== before.get(x)));
  };
  form.addEventListener('input', look);
  look();
}
const svg = card?.querySelector('.radiomap');
if (svg && card.dataset.map) {
  const map = JSON.parse(card.dataset.map);
  const words = JSON.parse(card.dataset.words);
  const cells = map.cells.split(',');
  const here = document.querySelector('#radiohere');
  if (here) here.textContent = here.dataset.hint;
  const fill = (text, values) => text.replace(/\{(\w+)\}/g, (_, k) => values[k]);
  const mark = document.createElementNS('http://www.w3.org/2000/svg', 'circle');
  mark.setAttribute('class', 'tapped');
  const place = (value) => {
    for (const select of document.querySelectorAll('[data-place]')) {
      let own = select.querySelector('[data-tapped]');
      if (!own) {
        own = document.createElement('option');
        own.dataset.tapped = '';
        own.textContent = words.tapped;
        select.prepend(own);
      }
      own.value = value;
      select.value = value;
    }
  };
  const inside = (x, y) => map.rooms.findIndex((ring) => {
    if (!ring) return false;
    let is = false;
    for (let i = 0, j = ring.length - 1; i < ring.length; j = i, i += 1) {
      const [a, b] = ring[i]; const [c, d] = ring[j];
      if ((b > y) !== (d > y) && x < ((c - a) * (y - b)) / (d - b) + a) is = !is;
    }
    return is;
  });
  // A finger on a wall means the room beside it.
  const near = (x, y) => {
    for (let r = 0; r <= 400; r += 50) {
      for (let k = 0; k < 16; k += 1) {
        const at = [x + r * Math.cos(k * Math.PI / 8), y + r * Math.sin(k * Math.PI / 8)];
        if (inside(...at) >= 0) return at;
      }
    }
    return [x, y];
  };
  svg.addEventListener('click', (e) => {
    const p = new DOMPoint(e.clientX, e.clientY).matrixTransform(svg.getScreenCTM().inverse());
    const [x, y] = near(p.x + map.low[0], map.high[1] - p.y);
    p.x = x - map.low[0]; p.y = map.high[1] - y;
    const col = Math.floor((x - map.from[0]) / map.step); const row = Math.floor((y - map.from[1]) / map.step);
    // The middle of the square may lie in the wall: then the nearest one of the same room says what arrives.
    const room = inside(x, y); let cell = ''; let best = Infinity;
    for (let r = row - 2; r <= row + 2; r += 1) {
      for (let c = col - 2; c <= col + 2; c += 1) {
        const at = r >= 0 && c >= 0 && r < map.rows && c < map.cols ? cells[r * map.cols + c] : '';
        const far = (r - row) ** 2 + (c - col) ** 2;
        if (at && Number(at.split('/')[4]) === room && far < best) { best = far; cell = at; }
      }
    }
    if (!cell) { if (here) here.textContent = words.here_outside; mark.remove(); return; }
    mark.setAttribute('cx', p.x); mark.setAttribute('cy', p.y); mark.setAttribute('r', svg.viewBox.baseVal.width / 60);
    svg.append(mark);
    place(`${Math.round(x)} ${Math.round(y)}`);
    if (!here) return;
    const [signal, device, walls, kind] = cell.split('/').map(Number);
    const crossed = walls === 0 ? words.walls_0 : walls === 1 ? words.walls_1 : fill(words.walls_n, { n: walls });
    const name = map.devices[device];
    if (kind === 3 || device < 0 || name === undefined) here.textContent = kind === 4 ? words.here_open : words.here_none;
    else here.textContent = fill(kind === 4 ? words.here_unknown : words.here, { signal: String(signal).replace('-', '−'), device: name, walls: crossed });
  });
}
