import { readdirSync, existsSync, readFileSync } from 'node:fs';
import { expect, type Page, test } from '@playwright/test';
import type { Geometry, P3 } from '../src/contract.ts';
import { sliceSolid } from '../src/geometry/slice.ts';

const root = new URL('../../examples/', import.meta.url);
const examples = readdirSync(root).filter((id) => existsSync(new URL(`${id}/derived/geometry.json`, root)));
const shot = (name: string) => `test-results/shots/${name}.png`;

/** Opens a view; fails on any console error, page error or request to another host. */
async function open(page: Page, url: string) {
  const problems: string[] = [];
  page.on('console', (m) => m.type() === 'error' && problems.push(m.text()));
  page.on('pageerror', (e) => problems.push(e.message));
  page.on('request', (r) => !/^(http:\/\/127\.0\.0\.1:4198|data:|blob:)/.test(r.url()) && problems.push(`external request ${r.url()}`));
  await page.goto(url);
  await page.waitForFunction(() => (document.querySelector('nosquare-viewer')?.stats?.frames ?? 0) > 0);
  return problems;
}
/** Waits until the camera has arrived: the viewer draws only while something moves. */
async function still(page: Page) {
  const frames = () => page.evaluate(() => new Promise<number>((done) => requestAnimationFrame(() => requestAnimationFrame(() => done(document.querySelector('nosquare-viewer')!.stats!.frames)))));
  let before = -1;
  for (let same = 0; same < 3; ) {
    const now = await frames();
    same = now === before ? same + 1 : 0;
    before = now;
  }
}
const view = (page: Page) => page.evaluate(() => document.querySelector('nosquare-viewer')!.view);

for (const id of examples) {
  const geo = JSON.parse(readFileSync(new URL(`${id}/derived/geometry.json`, root), 'utf8')) as Geometry;
  test(`${id}: whole building, storey, room, systems, section, walk`, async ({ page }) => {
    const problems = await open(page, `/?building=${id}&lang=en&theme=light`);
    await page.screenshot({ path: shot(`${id}-whole`) });
    const biggest = [...geo.rooms].sort((a, b) => (b.area.value ?? 0) - (a.area.value ?? 0))[0];
    const views = {
      storey: `storey=${biggest.storey}`,
      room: `room=${biggest.id}&dims=1`,
      systems: `mode=xray&layers=${[...new Set(geo.systems.map((s) => s.type))].join(',')}`,
      section: 'cutv=y,5000',
      explode: 'explode=1',
      structure: 'structure=only',
      top: `storey=${biggest.storey}&view=top`,
      walk: `storey=${biggest.storey}&view=walk`,
    };
    for (const [name, hash] of Object.entries(views)) {
      const frames = await page.evaluate((v) => {
        const el = document.querySelector('nosquare-viewer')!;
        const before = el.stats!.frames;
        el.view = v;
        return before;
      }, hash);
      await page.waitForFunction((n) => document.querySelector('nosquare-viewer')!.stats!.frames > n, frames);
      await still(page);
      await page.screenshot({ path: shot(`${id}-${name}`) });
    }
    const stats = await page.evaluate(() => document.querySelector('nosquare-viewer')!.stats!);
    test.info().annotations.push({ type: 'stats', description: JSON.stringify(stats) });
    expect(stats.calls).toBeLessThan(40);
    expect(problems).toEqual([]);
  });
}

test('search, focus, details, Escape and the link', async ({ page }) => {
  const problems = await open(page, '/?building=detached-house&lang=en');
  await page.keyboard.press('Control+k');
  await page.getByRole('dialog').getByRole('combobox').fill('kitchen');
  await expect(page.getByRole('dialog').getByRole('option').first()).toContainText('Kitchen');
  await page.keyboard.press('Enter');
  expect(await view(page)).toBe('storey=s-ground&room=r-kitchen&sel=r-kitchen');
  expect(new URL(page.url()).hash).toBe('#storey=s-ground&room=r-kitchen&sel=r-kitchen');
  const detail = page.getByRole('complementary', { name: 'Details' });
  await expect(detail).toContainText('12.88 m²');
  await expect(detail).toContainText('2.500 m');
  await page.keyboard.press('Escape');
  expect(await view(page)).toBe('storey=s-ground');
  await page.reload();
  await page.waitForFunction(() => (document.querySelector('nosquare-viewer')?.stats?.frames ?? 0) > 0);
  expect(await view(page)).toBe('storey=s-ground');
  expect(problems).toEqual([]);
});

test('a click in the 3D view focuses a room, a click on a run traces it', async ({ page }) => {
  await open(page, '/?building=detached-house&lang=de#storey=s-ground&view=top&labels=0');
  await page.mouse.click(400, 480);
  expect(await view(page)).toContain('room=r-');
  await page.evaluate(() => (document.querySelector('nosquare-viewer')!.view = 'mode=xray&layers=elec:circuit&sel=g-circuit-cooker-1'));
  const detail = page.getByRole('complementary', { name: 'Details' });
  await expect(detail).toContainText('Zusammenhängender Strang');
  await expect(detail).toContainText('3 Teile');
  await expect(detail).toContainText('11,495 m');
});

test('the card gives no length of a line that leads to where nobody knows the height', async ({ page }) => {
  await page.route('**/buildings/detached-house.json', async (route) => {
    const response = await route.fetch();
    const g = await response.json();
    const upper = g.storeys.find((s: { id: string }) => s.id === 's-upper');
    upper.elevation = { value: null, sigma: null, provenance: 'assumed', determined: false };
    await route.fulfill({ response, json: g });
  });
  const detail = page.getByRole('complementary', { name: 'Details' });
  for (const [lang, name, length, total] of [['en', 'Length', 'not known', 'at least'], ['de', 'Länge', 'nicht bekannt', 'mindestens']]) {
    await page.goto('about:blank');
    await open(page, `/?building=detached-house&lang=${lang}#sel=g-cold-water-6`);
    await expect(detail.locator('.row', { hasText: name })).toHaveText(`${name}${length}`);
    await expect(detail).toContainText(`· ${total} `);
  }
});

test('the card says that the box of a shutter is an estimate', async ({ page }) => {
  await page.route('**/buildings/detached-house.json', async (route) => {
    const response = await route.fetch();
    const g = await response.json();
    const size = (value: number, provenance: string) => ({ value, sigma: 3, provenance, determined: true });
    g.openings.find((o: { id: string }) => o.id === 'op-kitchen-south').shutter = { kind: 'roller', state: 'existing',
      measures: { shutter_box_height: size(200, 'assumed'), shutter_box_depth: size(180, 'survey'), outside_height_left: size(1204, 'survey') } };
    await route.fulfill({ response, json: g });
  });
  await open(page, '/?building=detached-house&lang=en#sel=op-kitchen-south');
  const detail = page.getByRole('complementary', { name: 'Details' });
  await expect(detail.locator('.row', { hasText: 'Box height' })).toContainText('assumed or only told');
  await expect(detail.locator('.row', { hasText: 'Box depth' })).not.toContainText('assumed');
  await expect(detail.locator('.row', { hasText: 'Height left, from outside' })).toBeVisible();
});

test('the card asks for no measurement of furniture, and says where its place and its size come from', async ({ page }) => {
  let provenance = 'assumed';
  await page.route('**/buildings/detached-house.json', async (route) => {
    const geo = (await (await route.fetch()).json()) as Geometry;
    for (const x of [...geo.elements, ...geo.systems.flatMap((s) => s.nodes)]) Object.assign(x, { state: 'planned', determined: false, provenance, sigma: 500 });
    await route.fulfill({ json: geo });
  });
  const badges = page.getByRole('complementary', { name: 'Details' }).locator('.badge');
  const missing = page.getByText('A measurement is missing.');
  await open(page, '/?building=detached-house&lang=en#states=existing,planned&sel=e-sofa-1');
  await expect(badges).toHaveText(['Position: assumed', '± 0.500 m', 'Planned']);
  await expect(missing).toHaveCount(0);
  await expect(page.getByRole('complementary', { name: 'Details' }).locator('.row', { hasText: '2.100 × 0.900 × 0.800 m' })).toContainText('at least one measure assumed or only told');
  // fixed things still say it
  await page.evaluate(() => (document.querySelector('nosquare-viewer')!.view = 'states=existing,planned&sel=n-basin-shower'));
  await expect(badges.first()).toHaveText('Not determined');
  await expect(missing).toBeVisible();
  // its distance from a wall was measured, but the wall has no place yet: nobody measured where the sofa is
  provenance = 'survey';
  await page.goto('about:blank');
  await open(page, '/?building=detached-house&lang=en#states=existing,planned&sel=e-sofa-1');
  await expect(badges).toHaveText(['± 0.500 m', 'Planned']);
});

test('the card says when nobody measured a size, and what its first label is about', async ({ page }) => {
  await open(page, '/?building=detached-house&lang=en#sel=e-sofa-1');
  const detail = page.getByRole('complementary', { name: 'Details' });
  await expect(detail.locator('.badge').first()).toHaveText('Position: read off a plan');
  await expect(detail.locator('.row', { hasText: '2.100 × 0.900 × 0.800 m' })).toContainText('at least one measure assumed or only told');
  await expect(detail.locator('.row .dot').first()).toHaveAttribute('title', 'Assumed');
  // measured ones stay as short as they were
  await page.evaluate(() => (document.querySelector('nosquare-viewer')!.view = 'sel=e-apple'));
  await expect(detail.locator('.badge').first()).toHaveText('Position: measured on site');
  await expect(detail.locator('.row', { hasText: 'Crown × Trunk × Height' })).toContainText('4.000 × ');
  await expect(detail).not.toContainText('assumed');
  // a source stands only beside the numbers that it covers
  await page.evaluate(() => (document.querySelector('nosquare-viewer')!.view = 'sel=e-window-child-1'));
  await expect(detail.locator('.row', { hasText: 'Width × Length' })).toContainText('0.660 × 1.180 m');
  await expect(detail).not.toContainText('0.100');
  await page.evaluate(() => (document.querySelector('nosquare-viewer')!.view = 'sel=e-rafters-south'));
  await expect(detail.locator('.row', { hasText: 'Width × Height' }).locator('.dot')).toHaveAttribute('title', 'Read off a plan');
  await expect(detail.locator('.row', { hasText: /^Length/ }).locator('.dot')).toHaveCount(0);
  await page.evaluate(() => (document.querySelector('nosquare-viewer')!.view = 'sel=n-wc-shower'));
  await expect(detail.locator('.badge').first()).toHaveText('Position: read off a plan');
  await open(page, '/?building=detached-house&lang=de#sel=e-bed-1&cover=0');
  await expect(detail.locator('.badge').first()).toHaveText('Lage: aus dem Plan');
  await expect(detail).toContainText('mindestens ein Maß angenommen oder nur gesagt');
});

test('measuring between two room corners gives the length of the wall', async ({ page }) => {
  await open(page, '/?building=detached-house&lang=en#storey=s-ground&view=top&labels=0');
  await page.keyboard.press('l');
  const corners = await page.evaluate(() => {
    const engine = (document.querySelector('nosquare-viewer') as unknown as { engine: import('../src/scene/engine.ts').Engine }).engine;
    return [engine.toScreen(engine.toWorld([360, 4155, 0])), engine.toScreen(engine.toWorld([6760, 4155, 0]))];
  });
  await page.mouse.click(corners[0].x + 4, corners[0].y + 4);
  await page.mouse.click(corners[1].x - 4, corners[1].y + 4);
  await expect(page.getByText('6.400 m', { exact: true })).toBeVisible();
  await page.screenshot({ path: shot('measure') });
});

test('the north sign turns with the camera', async ({ page }) => {
  await open(page, '/?building=detached-house&lang=en');
  const sign = () => page.locator('.north').evaluate((n) => Math.round((parseFloat(n.style.rotate) * 180) / Math.PI));
  // From above +x is on the right; north lies 65° counter-clockwise of it, so 25° right of up.
  await page.locator('.dock button', { hasText: 'Top' }).click();
  await expect.poll(sign).toBe(25);
  await page.locator('.dock button', { hasText: 'Orbit' }).click();
  await still(page);
  const before = await sign();
  await page.mouse.move(700, 500);
  await page.mouse.down();
  await page.mouse.move(900, 500, { steps: 5 });
  await page.mouse.up();
  await expect.poll(async () => Math.abs((await sign()) - before)).toBeGreaterThan(20);
});

test('long storey names are cut only where there is no room, the bar stays inside the window', async ({ page }) => {
  await page.route('**/buildings/detached-house.json', async (route) => {
    const geo = await (await route.fetch()).json();
    geo.storeys.forEach((s: { name: string }) => (s.name = `${s.name} with extension and roof terrace`));
    await route.fulfill({ json: geo });
  });
  for (const width of [390, 820, 1280]) {
    await page.setViewportSize({ width, height: 760 });
    await open(page, '/?building=detached-house&lang=en');
    const boxes = await page.locator('.top > *').evaluateAll((all) => all.map((x) => x.getBoundingClientRect()).map((r) => [r.left, r.right, r.top]));
    for (const [left, right] of boxes) {
      expect(left).toBeGreaterThanOrEqual(0);
      expect(right).toBeLessThanOrEqual(width);
    }
    for (const [i, a] of boxes.entries()) for (const b of boxes.slice(i + 1)) expect(a[2] !== b[2] || a[1] <= b[0] || b[1] <= a[0]).toBe(true);
    const name = page.getByRole('radio', { name: 'Ground floor with extension and roof terrace' });
    expect(await name.evaluate((n) => n.scrollWidth > n.clientWidth), `cut at ${width}`).toBe(width < 1280);
    await page.screenshot({ path: shot(`long-names-${width}`) });
  }
});

test('one click shows everything with water, a second one adds the data lines', async ({ page }) => {
  const problems = await open(page, '/?building=detached-house&lang=en');
  await page.getByRole('button', { name: 'Water', exact: true }).click();
  expect(await view(page)).toBe('group=water');
  const side = page.getByRole('complementary', { name: 'Building and layers' });
  await expect(side).toContainText('Main water valve');
  await side.locator('.room-lines summary', { hasText: 'Kitchen' }).click();
  await expect(side).toContainText('Cold water → Kitchen sink');
  await page.screenshot({ path: shot('lines-water') });
  await page.getByRole('button', { name: 'Data', exact: true }).click();
  expect(await view(page)).toBe('group=water,control');
  await page.getByRole('button', { name: 'Water', exact: true }).click();
  expect(await view(page)).toBe('group=control');
  await still(page);
  await page.screenshot({ path: shot('lines-control') });
  await page.getByRole('button', { name: 'Data', exact: true }).click();
  expect(await view(page)).toBe('');
  expect(problems).toEqual([]);
});

test('a wall tells what is in it, a water pipe which valve shuts it off', async ({ page }) => {
  await open(page, '/?building=detached-house&lang=en#storey=s-ground&sel=w-kitchen-out-2');
  const detail = page.getByRole('complementary', { name: 'Details' });
  await expect(detail).toContainText('In or on this wall (9)');
  await detail.getByRole('button', { name: 'Show in the building' }).click();
  await still(page);
  await page.screenshot({ path: shot('wall-contents') });
  await page.evaluate(() => (document.querySelector('nosquare-viewer')!.view = 'group=water&sel=n-cold-riser'));
  await expect(detail).toContainText('Shut off withValve cold water, attic storey');
  await page.evaluate(() => (document.querySelector('nosquare-viewer')!.view = 'group=water&sel=n-sewer'));
  await expect(detail).toContainText('Unknown: no shut-off valve is recorded');
});

test('toolbar tells its shortcuts', async ({ page }) => {
  await open(page, '/?building=detached-house&lang=en');
  await page.getByRole('button', { name: 'Section' }).hover();
  await expect(page.locator('.tip')).toHaveText('SectionV');
});

test('state from outside: lamp on, events', async ({ page }) => {
  await open(page, '/component.html');
  const result = await page.evaluate(() => {
    const el = document.querySelector('nosquare-viewer')!;
    const seen: unknown[] = [];
    el.addEventListener('nosquare-select', (e) => seen.push((e as CustomEvent).detail));
    const lamp = el.listElements('node').find((n) => n.type === 'elec:luminaire')!;
    const before = el.snapshot();
    const ok = el.setElementState(lamp.id, { on: true });
    const after = el.snapshot();
    el.select(lamp.id);
    return { ok, changed: before !== after, unknown: el.setElementState('n-none', { on: true }), seen, id: lamp.id };
  });
  expect(result).toEqual({ ok: true, changed: true, unknown: false, seen: [{ id: result.id, kind: 'node' }], id: result.id });
});

test('marks: set from outside, Escape ends them', async ({ page }) => {
  await open(page, '/component.html');
  const result = await page.evaluate(() => {
    const el = document.querySelector('nosquare-viewer')!;
    const windows = el.listElements('opening').filter((o) => o.type === 'core:window').map((o) => o.id);
    const before = el.snapshot();
    const count = el.mark([...windows, 'op-none']);
    return { wanted: windows.length, count, changed: before !== el.snapshot(), view: el.view };
  });
  expect(result.count).toBe(result.wanted);
  expect(result.changed).toBe(true);
  expect(result.view).toContain('mark=');
  await page.locator('nosquare-viewer canvas').first().press('Escape');
  expect(await page.evaluate(() => document.querySelector('nosquare-viewer')!.view)).not.toContain('mark=');
});

test('phone', async ({ browser }) => {
  const context = await browser.newContext({ viewport: { width: 390, height: 780 }, deviceScaleFactor: 2, hasTouch: true, isMobile: true, reducedMotion: 'reduce' });
  const page = await context.newPage();
  await open(page, 'http://127.0.0.1:4198/?building=detached-house&lang=de#room=r-kitchen&sel=r-kitchen');
  await page.screenshot({ path: shot('phone-room') });
  const wide = await page.evaluate(() => document.documentElement.scrollWidth);
  expect(wide).toBe(390);
  await context.close();
});

test('a building with one room opens with a look into it, one tap makes the walls in front solid', async ({ browser }) => {
  const context = await browser.newContext({ viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true, reducedMotion: 'reduce' });
  const page = await context.newPage();
  await page.route('**/buildings/detached-house.json', async (route) => {
    const geo = (await (await route.fetch()).json()) as Geometry;
    geo.rooms = geo.rooms.filter((r) => r.id === 'r-kitchen');
    geo.storeys = geo.storeys.filter((x) => x.id === 's-ground');
    await route.fulfill({ json: geo });
  });
  const problems = await open(page, '/?building=detached-house&lang=en&theme=light');
  const front = page.getByRole('button', { name: 'Walls in front' });
  await expect(front).toBeInViewport({ ratio: 1 });
  await expect(front).toHaveAttribute('aria-pressed', 'false');
  expect(await view(page)).toBe('');
  await front.tap();
  await expect(front).toHaveAttribute('aria-pressed', 'true');
  expect(await view(page)).toContain('front=solid');
  await front.tap();
  expect(await view(page)).toBe('');

  // The see-through view has no walls to bring back.
  const xray = async () => {
    await page.getByRole('button', { name: /^More/ }).tap();
    await page.getByRole('button', { name: 'X-ray: Transparent' }).tap();
  };
  await xray();
  await expect(front).toBeHidden();
  await xray();
  await expect(front).toBeVisible();

  // Closing the room leads out to the plot, and so does the choice of what to see.
  const crumb = page.getByRole('button', { name: /Kitchen/ }).first();
  const scope = (name: string) => page.getByRole('radio', { name, exact: true });
  await crumb.tap();
  await expect(front).toBeHidden();
  await expect(scope('With plot')).toBeChecked();
  expect(await view(page)).toBe('room=none');
  for (const [name, hash] of [['House', 'scope=house'], ['With plot', 'room=none'], ['Plot only', 'scope=plot']]) {
    await page.evaluate(() => (document.querySelector('nosquare-viewer')!.view = ''));
    await expect(crumb).toBeVisible();
    await scope(name).tap();
    await expect(crumb).toBeHidden();
    await expect(scope(name)).toBeChecked();
    expect(await view(page)).toBe(hash);
  }
  // Lines and marks lead out of the room too, not to a storey without roof and plot.
  await page.evaluate(() => {
    const viewer = document.querySelector('nosquare-viewer')!;
    viewer.view = '';
    viewer.mark([]);
  });
  expect(await view(page)).toBe('room=none');
  expect(problems).toEqual([]);
  await context.close();
});

test('on an upright tablet the card leaves the buttons of the room free, and a long name its cross', async ({ page }) => {
  await page.route('**/buildings/detached-house.json', async (route) => {
    const geo = (await (await route.fetch()).json()) as Geometry;
    const room = geo.rooms.find((r) => r.id === 'r-kitchen')!;
    room.name = 'Large combined kitchen, dining and living room with a view of the garden';
    delete room.names;
    await route.fulfill({ json: geo });
  });
  for (const width of [390, 768, 1000]) {
    await page.setViewportSize({ width, height: 1024 });
    await open(page, `/?building=detached-house&lang=en#room=r-kitchen${width > 390 ? '&sel=e-table-1' : ''}`);
    await page.getByRole('button', { name: 'Walls in front' }).click({ trial: true, timeout: 30_000 }); // fails when something covers it
    const crumb = page.getByRole('button', { name: /Large combined kitchen/ }).first();
    expect((await crumb.locator('svg').boundingBox())!.width).toBe(14);
  }
});

test('the ring around the 3D view comes with the keyboard, not with a tap', async ({ browser }) => {
  const context = await browser.newContext({ viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true, reducedMotion: 'reduce' });
  const page = await context.newPage();
  await open(page, '/?building=detached-house&lang=en');
  const ring = () => page.evaluate(() => {
    const canvas = document.querySelector('nosquare-viewer')!.shadowRoot!.querySelector('canvas')!;
    return { focused: canvas.matches(':focus'), style: getComputedStyle(canvas).outlineStyle };
  });
  await page.evaluate(() => document.querySelector('nosquare-viewer')!.focus()); // as after closing a card
  expect(await ring()).toEqual({ focused: true, style: 'none' });
  await page.touchscreen.tap(195, 420);
  expect((await ring()).style).toBe('none');
  await page.evaluate(() => document.querySelector('nosquare-viewer')!.focus());
  await page.keyboard.press('ArrowLeft');
  expect(await ring()).toEqual({ focused: true, style: 'solid' });
  await page.touchscreen.tap(195, 420);
  expect((await ring()).style).toBe('none');
  await context.close();
});

test('a colour mode shows its key and is easy to leave', async ({ page }) => {
  const problems = await open(page, `/?building=${examples[0]}&lang=en#color=provenance`);
  const key = page.locator('.colors');
  await expect(key).toContainText('Colour by: Source');
  await expect(key).toContainText('Assumed');
  await key.getByRole('button', { name: 'Back to normal colours' }).click();
  await expect(key).toBeHidden();
  await page.evaluate(() => (document.querySelector('nosquare-viewer')!.view = 'color=uncertainty'));
  await expect(key).toBeVisible();
  await page.locator('canvas').press('Escape');
  await expect(key).toBeHidden();
  expect(problems).toEqual([]);
});

test('objects by a property, and furniture on and off', async ({ page }) => {
  const problems = await open(page, '/?building=detached-house&lang=en&theme=light#storey=s-ground&sel=op-kitchen-south');
  await expect(page.locator('.detail')).toContainText('GlazingTriple');
  await page.locator('.detail').getByRole('button', { name: 'Glazing' }).click();
  await page.locator('.legend').getByRole('button', { name: /^Triple/ }).click();
  expect(await view(page)).toContain('color=core.glazing&value=triple');
  await page.screenshot({ path: shot('property') });
  await page.keyboard.press('Escape');
  expect(await view(page)).not.toContain('value');
  await page.keyboard.press('Control+k');
  await page.getByRole('dialog').getByRole('combobox').fill('furniture');
  await page.keyboard.press('Enter');
  expect(await view(page)).toContain('off=furniture');
  expect(problems).toEqual([]);
});

test('house, plot or both, and what lies in the ground where somebody clicks', async ({ page }) => {
  const problems = await open(page, '/?building=detached-house&lang=en&theme=light');
  await page.getByRole('radio', { name: 'Plot only' }).click();
  expect(await view(page)).toBe('scope=plot');
  await page.screenshot({ path: shot('plot-only') });
  await page.getByRole('radio', { name: 'With plot' }).click();
  await page.keyboard.press('g');
  expect(await view(page)).toBe('ground=clear');
  await page.keyboard.press('2');
  await page.mouse.click(640, 600);
  const detail = page.getByRole('complementary', { name: 'Details' });
  await expect(detail).toContainText('In the ground around this spot');
  await page.screenshot({ path: shot('plot-ground') });
  await page.evaluate(() => (document.querySelector('nosquare-viewer')!.view = 'ground=clear&sel=g-power-garage'));
  await expect(detail).toContainText('0.750 m, unknown in places');
  await page.screenshot({ path: shot('plot-line') });
  // The storey at ground level can have its garden, another one is left for it.
  const scope = (name: string) => page.getByRole('radio', { name, exact: true });
  await page.evaluate(() => (document.querySelector('nosquare-viewer')!.view = ''));
  await scope('Ground floor').click();
  await expect(scope('House')).toBeChecked();
  expect(await view(page)).toBe('storey=s-ground');
  await scope('With plot').click();
  await expect(scope('With plot')).toBeChecked();
  expect(await view(page)).toBe('storey=s-ground&garden=1');
  await page.screenshot({ path: shot('ground-floor-garden') });
  await scope('House').click();
  expect(await view(page)).toBe('storey=s-ground');
  await scope('Attic storey').click();
  await scope('With plot').click();
  expect(await view(page)).toBe('');
  expect(problems).toEqual([]);
});

test('a click on a found line in the list of the ground selects it', async ({ page }) => {
  // a cable somebody saw at two places of the lawn, and one a few metres on
  await page.route('**/buildings/detached-house.json', async (route) => {
    const response = await route.fetch();
    const geo = (await response.json()) as Geometry;
    const seen = (n: number, x: number) => {
      const spots = [[x, -5000, -200], [x + 1500, -5000, -200]] as [number, number, number][];
      const ground = spots.map(() => ({ point: 'p-lawn-1', terrain: -200, depth: null, sigma: 30 }));
      geo.site!.found = [...(geo.site!.found ?? []), { id: `found-${n}`, kind: 'cable', spots, ground }];
      geo.found = [...(geo.found ?? []), { id: `found-${n}`, number: n, kind: 'cable', live: 'unknown', open_start: true, open_end: true, points: spots.map((p) => ({ p, height_known: false, floor: p[2], top: p[2] })) }];
    };
    seen(8, 5000);
    seen(9, 9500);
    await route.fulfill({ response, json: geo });
  });
  const problems = await open(page, '/?building=detached-house&lang=en&theme=light');
  const detail = page.getByRole('complementary', { name: 'Details' });
  const ask = async () => {
    await page.evaluate(() => (document.querySelector('nosquare-viewer')!.view = 'scope=plot&view=top'));
    await still(page);
    await page.mouse.click(700, 560);
    await expect(detail).toContainText('In the ground around this spot');
  };
  await ask();
  await detail.getByRole('button', { name: 'Found line 8' }).click();
  expect(await view(page)).toContain('sel=found-8');
  expect(await view(page)).toContain('scope=plot');
  expect(await view(page)).toContain('ground=clear');
  await expect(detail).toContainText('goes on, nobody knows where');
  await still(page);
  await page.screenshot({ path: shot('found-in-ground') });
  await ask();
  await detail.getByRole('button', { name: 'Found line 9' }).click();
  expect(await view(page)).toContain('sel=found-9');
  expect(problems).toEqual([]);
});

test('a building without a plot offers no choice of it', async ({ page }) => {
  await open(page, '/?building=terraced-house&lang=en');
  await expect(page.getByRole('radio', { name: 'Plot only' })).toHaveCount(0);
});

test('a still picture leaves no graphics running, and shows what is inside when there is none', async ({ page }) => {
  const problems = await open(page, '/?building=detached-house&lang=en&theme=light');
  const states = await page.evaluate(async () => {
    const show = async (src: string) => {
      const viewer = document.createElement('nosquare-viewer');
      viewer.style.height = '300px';
      viewer.setAttribute('still', '');
      viewer.setAttribute('src', src);
      viewer.append('Floor plan');
      const done = new Promise((r) => { for (const name of ['nosquare-ready', 'nosquare-error']) viewer.addEventListener(name, r, { once: true }); });
      document.body.append(viewer);
      await done;
      const root = viewer.shadowRoot!;
      return { drawn: (root.querySelector('img')?.src.length ?? 0) > 10_000, instead: !!root.querySelector('slot'), rest: root.querySelectorAll('canvas, button').length };
    };
    return [await show('./buildings/detached-house.json'), await show('./buildings/none.json')];
  });
  expect(states).toEqual([{ drawn: true, instead: false, rest: 0 }, { drawn: false, instead: true, rest: 0 }]);
  expect(problems.filter((p) => !p.includes('404'))).toEqual([]);
});

test('the link to the full view carries what is shown', async ({ page }) => {
  await open(page, '/?building=detached-house&lang=en&embed');
  await page.evaluate(() => document.querySelector('nosquare-viewer')!.mark(['n-light-kitchen']));
  await expect(page.locator('nosquare-viewer .open-full')).toHaveAttribute('href', /building=detached-house[^#]*#(.*&)?mark=n-light-kitchen/);
});

test('a tap chooses a place on the plot, not in the house', async ({ page }) => {
  const problems = await open(page, '/?building=detached-house&lang=en&theme=light#scope=plot&ground=clear&view=top');
  await page.evaluate(() => {
    document.querySelector('nosquare-viewer')!.setAttribute('embed', '');
    document.querySelector('nosquare-viewer')!.setAttribute('place', '');
    addEventListener('nosquare-place', (e) => ((window as unknown as { chosen: unknown }).chosen = (e as CustomEvent).detail));
  });
  await still(page);
  const chosen = () => page.evaluate(() => (window as unknown as { chosen?: { x: number; y: number; sigma: number } }).chosen);
  const box = (await page.locator('nosquare-viewer').boundingBox())!;
  const at = (x: number, y: number) => page.mouse.click(box.x + box.width * x, box.y + box.height * y);
  await at(0.02, 0.5);
  expect(await chosen()).toBeUndefined();
  await expect(page.locator('nosquare-viewer .toast')).toBeVisible();
  await at(0.5, 0.75);
  const place = (await chosen())!;
  expect(place.y).toBeLessThan(0); // the garden is south of the house
  expect(place.sigma).toBeGreaterThan(0);
  expect(await page.locator('nosquare-viewer').getAttribute('place')).toBe(`${place.x},${place.y}`);
  await expect(page.locator('nosquare-viewer .label-place')).toBeVisible();
  await page.screenshot({ path: shot('place') });
  expect(problems).toEqual([]);
});

test('the card of a roof lists its layers and leads to their page', async ({ page }) => {
  await open(page, '/?building=terraced-house&lang=en#sel=e-roof');
  const detail = page.getByRole('complementary', { name: 'Details' });
  const link = detail.getByRole('link', { name: 'Layers and thickness' });
  const rows = detail.locator('.strata li');
  await expect(rows).toHaveCount(7); // both sides have the same, so once
  await expect(rows.first()).toContainText('Covering');
  await expect(rows.first()).toContainText('Stated');
  await expect(rows.nth(4)).toContainText(/Rafters.*, between them .*140 mm/);
  await expect(rows.nth(5)).toContainText('not known');
  await expect(rows.last()).toContainText('Boards');
  await expect(detail).toContainText('250 mm ± 5 mm');
  await expect(link).toHaveCount(0); // only where there is such a page
  await page.evaluate(() => {
    const v = document.querySelector('nosquare-viewer')!;
    v.setAttribute('roof-href', '/layers?roof=');
    v.view = 'sel=r-kitchen';
    v.view = 'sel=e-roof';
  });
  await expect(link).toHaveAttribute('href', '/layers?roof=e-roof');
});

test('a flat roof whose fall nobody knows has no degrees, nor have the panels on it', async ({ page }) => {
  let unknown = true;
  await page.route('**/buildings/detached-house.json', async (route) => {
    const geo = (await (await route.fetch()).json()) as Geometry;
    const roof = geo.roofs.find((r) => r.id === geo.solar![0].roof)!;
    for (const p of [...roof.planes, ...geo.solar!]) p.pitch_deg = 0;
    if (unknown) roof.fall_unknown = true;
    await route.fulfill({ json: geo });
  });
  const detail = page.getByRole('complementary', { name: 'Details' });
  for (const [lang, pitch, text] of [['en', 'Pitch', 'fall not known'], ['de', 'Neigung', 'Gefälle nicht bekannt'], ['en', 'Pitch', '0.0°']]) {
    unknown = text !== '0.0°';
    for (const id of ['e-roof', 'e-solar-1']) {
      await page.goto('about:blank');
      await open(page, `/?building=detached-house&lang=${lang}#states=existing,planned&sel=${id}`);
      const row = detail.locator('.row', { hasText: pitch }).first();
      await expect(row).toContainText(text);
      if (unknown) await expect(row).not.toContainText('°');
      if (process.env.SHOTS) await detail.screenshot({ path: `${process.env.SHOTS}/card-${id}-${lang}-${unknown}.png` });
    }
  }
});

test('the card of a roof names a side whose layers nobody has entered, and what is not known between rafters', async ({ page }) => {
  await page.route('**/buildings/terraced-house.json', async (route) => {
    const geo = await (await route.fetch()).json();
    const [street, yard] = geo.roofs[0].planes;
    delete yard.layers;
    delete street.layers.find((l: { function: string }) => l.function === 'rafters').between;
    await route.fulfill({ json: geo });
  });
  await open(page, '/?building=terraced-house&lang=en#sel=e-roof');
  const detail = page.getByRole('complementary', { name: 'Details' });
  await expect(detail.locator('.strata')).toHaveCount(1);
  await expect(detail.locator('.strata li').nth(4)).toContainText('between them not known');
  const side = detail.locator('section').filter({ hasText: 'Layers · yard' });
  await expect(side).toContainText('layers not entered');
  await expect(side).toContainText('250 mm');
});

test('the card of a room leads to the drawing of its walls', async ({ page }) => {
  await open(page, '/?building=detached-house&lang=en#sel=r-kitchen');
  const link = page.getByRole('complementary', { name: 'Details' }).getByRole('link', { name: 'Walls as a drawing (PDF)' });
  await expect(page.getByRole('complementary', { name: 'Details' })).toContainText('Kitchen');
  await expect(link).toHaveCount(0); // only where there is something that draws it
  await page.evaluate(() => {
    const v = document.querySelector('nosquare-viewer')!;
    v.setAttribute('walls-href', '/drawing?type=room&room=');
    v.view = 'sel=r-utility';
  });
  await expect(link).toHaveAttribute('href', '/drawing?type=room&room=r-utility');
  await page.evaluate(() => { document.querySelector('nosquare-viewer')!.view = 'sel=op-kitchen-south'; });
  await expect(link).toHaveCount(0);
});

test('the card of solar panels leads to their drawing where there is something that draws it', async ({ page }) => {
  await open(page, '/?building=detached-house&lang=de#states=existing,planned&sel=e-solar-1');
  const card = page.getByRole('complementary', { name: 'Details' });
  const link = card.getByRole('link', { name: 'Modulplan als PDF' });
  await expect(card).toContainText('Module');
  await expect(link).toHaveCount(0);
  await page.evaluate(() => {
    const v = document.querySelector('nosquare-viewer')!;
    v.setAttribute('panels-href', '/drawing?type=panels&field=');
    v.view = 'states=existing,planned';
    v.view = 'states=existing,planned&sel=e-solar-1';
  });
  await expect(link).toHaveAttribute('href', '/drawing?type=panels&field=e-solar-1');
  await page.evaluate(() => { document.querySelector('nosquare-viewer')!.view = 'states=existing,planned&battens=battens&sel=e-solar-1'; });
  await expect(link).toHaveAttribute('href', '/drawing?type=panels&field=e-solar-1&battens=on'); // the drawing has what is shown
});

test('planned solar panels say what shade takes', async ({ page }) => {
  const answers: Record<string, object> = {
    found: { fields: [{ id: 'e-solar-1', lost: 0.12, good: 24, shaded: [{ row: 2, column: 1, lost: 0.26 }] }], note: '' },
    rough: { north_assumed: true, fields: [{ id: 'e-solar-1', lost: 0.12, good: 24, shaded: [{ row: 2, column: 1, lost: 0.26 }] }], note: '' },
    less: { left_out: ['Reeds $& more'], fields: [{ id: 'e-solar-1', lost: 0.004, good: 24, shaded: [{ row: 2, column: 1, lost: 0.26 }] }], note: '' },
    none: { fields: [{ id: 'e-solar-1', lost: 0.01, good: 25, shaded: [] }], note: '' },
    unknown: { missing: ['north'], fields: [], note: '' },
  };
  await page.route('**/suns/*.json', (route) => {
    const answer = answers[/suns\/(\w+)/.exec(route.request().url())![1]];
    return route.fulfill(answer ? { json: answer } : { status: 200, body: 'no JSON' });
  });
  await open(page, '/?building=detached-house&lang=en#states=existing,planned');
  const detail = page.getByRole('complementary', { name: 'Details' });
  const hint = page.getByText('Panels with a cross lose 20 % or more');
  const ask = async (name: string) => {
    await page.evaluate((x) => { const v = document.querySelector('nosquare-viewer')!; v.view = 'states=existing,planned'; v.setAttribute('sun', `./suns/${x}.json`); }, name);
  };
  const select = () => page.evaluate(() => { document.querySelector('nosquare-viewer')!.view = 'states=existing,planned&sel=e-solar-1'; });
  await select();
  await expect(detail).toContainText('The shade is not worked out in this view.');
  await ask('found');
  await expect(hint).toBeVisible();
  await expect(hint).not.toContainText('estimate');
  await select();
  await expect(detail).toContainText('1 of 25 lose 20 % or more of the direct sun to shade.');
  await expect(detail).toContainText('Row 2, column 1: −26 %');
  await expect(detail).not.toContainText('An estimate');
  await ask('rough');
  await expect(hint).toContainText('An estimate: the direction of north is only roughly known.');
  await select();
  await expect(detail).toContainText('An estimate: the direction of north is only roughly known.');
  await ask('less');
  await expect(hint).toContainText('Not all shade is counted: select the panels to see what is missing.');
  await select();
  await expect(detail).toContainText('No shade is counted from Reeds $& more: with it there is too much to compute.');
  await expect(detail).toContainText('shade takes less than 1 % of the direct sun');
  await ask('none');
  await select();
  await expect(detail).toContainText('All panels lose less than 20 %');
  await ask('unknown');
  await select();
  await expect(detail).toContainText('Nothing can be said about the shade yet: the direction of north is missing.');
  await expect(detail).not.toContainText('%');
  await expect(hint).toBeHidden();
  await ask('broken');
  await select();
  await expect(detail).toContainText('The shade could not be worked out just now.');
});

/** Colours of the picture at places of the building, 0..255. */
const colours = (page: Page, points: P3[]) => page.evaluate(async (points) => {
  const { engine } = document.querySelector('nosquare-viewer') as unknown as { engine: import('../src/scene/engine.ts').Engine };
  const picture = new Image();
  picture.src = engine.snapshot();
  await picture.decode();
  const canvas = Object.assign(document.createElement('canvas'), { width: picture.width, height: picture.height });
  const context = canvas.getContext('2d')!;
  context.drawImage(picture, 0, 0);
  return points.map((p) => {
    const { x, y } = engine.toScreen(engine.toWorld(p));
    return [...context.getImageData(Math.round((x * picture.width) / engine.viewport.x), Math.round((y * picture.height) / engine.viewport.y), 1, 1).data.slice(0, 3)];
  });
}, points);

test('a storey alone has closed walls where they go on into the next one', async ({ page }) => {
  const loft = 5450;
  let inside: P3[] = [];
  await page.route('**/buildings/detached-house.json', async (route) => {
    const geo = await (await route.fetch()).json() as Geometry;
    const upper = geo.storeys.find((s) => s.id === 's-upper')!;
    geo.storeys.push({ ...upper, id: 's-loft', elevation: { ...upper.elevation, value: loft } });
    const rings = geo.walls.filter((w) => w.storey === 's-upper').flatMap((w) => w.solids).flatMap((s) => sliceSolid(s, { normal: [0, 0, 1], d: loft + 4 }));
    inside = rings.map((r) => [0, 1, 2].map((k) => r.reduce((n, p) => n + p[k], 0) / r.length) as P3);
    await route.fulfill({ json: geo });
  });
  const problems = await open(page, '/?building=detached-house&lang=en&theme=light#storey=s-upper&labels=0');
  expect(inside.length).toBeGreaterThan(0);
  for (const rgb of await colours(page, inside)) expect(Math.max(...rgb)).toBeLessThan(175); // as dark as every wall top; the skins and the rooms are far lighter
  expect(problems).toEqual([]);
});

test('a beam in a wall does not flicker in a section', async ({ page }) => {
  const geo = JSON.parse(readFileSync(new URL('detached-house/derived/geometry.json', root), 'utf8')) as Geometry;
  const [beam] = geo.elements.find((e) => e.id === 'e-ring-beam')!.solids;
  const [x0, x1] = [Math.min(...beam.bottom.map((p) => p[0])), Math.max(...beam.bottom.map((p) => p[0]))];
  const y = Math.round(Math.min(...beam.bottom.map((p) => p[1]))) + 25; // it runs around the house: along its front leg
  const z = (beam.bottom[0][2] + beam.top[0][2]) / 2;
  const problems = await open(page, `/?building=detached-house&lang=en&theme=light#scope=house&labels=0&cutv=y,${y}&cam=${x1 + 1500},${y - 9000},6000,${(x0 + x1) / 2},${y},2600`);
  const along = Array.from({ length: 60 }, (_, i): P3 => [x0 + 300 + ((x1 - x0 - 600) * i) / 59, y, z]);
  const seen = new Set((await colours(page, along)).map(String));
  expect([...seen]).toEqual(['161,161,170']); // nobody recorded what it is made of
  expect(problems).toEqual([]);
});

test('a beam in a section shows what it is made of', async ({ page }) => {
  const geo = JSON.parse(readFileSync(new URL('terraced-house/derived/geometry.json', root), 'utf8')) as Geometry;
  for (const [id, y] of [['e-kitchen-joists', 8500], ['e-parlour-beam', 2600]] as const) {
    const problems = await open(page, `/?building=terraced-house&lang=en&theme=light#scope=house&labels=0&cutv=x,2500&cam=-1500,${y + 1000},2300,2500,${y},2300`);
    const [ring] = geo.elements.find((e) => e.id === id)!.solids.flatMap((s) => sliceSolid(s, { normal: [1, 0, 0], d: 2500 }));
    const [[r, , b]] = await colours(page, [[0, 1, 2].map((k) => ring.reduce((n, p) => n + p[k], 0) / ring.length) as P3]);
    expect(r - b, id).toBeGreaterThan(30); // wood, not grey
    expect(problems).toEqual([]);
  }
});

test('moving the mouse over a storey alone or a section makes no face and no program anew', async ({ page }) => {
  await page.addInitScript(() => {
    const link = WebGL2RenderingContext.prototype.linkProgram;
    Object.assign(window, { links: 0 });
    WebGL2RenderingContext.prototype.linkProgram = function (program) {
      (window as unknown as { links: number }).links++;
      link.call(this, program);
    };
  });
  const problems = await open(page, '/?building=office&lang=en&theme=light#storey=s-level-1&labels=0');
  for (const hash of ['storey=s-level-1&labels=0', 'scope=house&labels=0&cutv=y,5000']) {
    const seen = await page.evaluate(async (hash) => {
      const el = document.querySelector('nosquare-viewer')!;
      const { engine } = el as unknown as { engine: import('../src/scene/engine.ts').Engine };
      const frame = () => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done)));
      const links = () => (window as unknown as { links: number }).links;
      const faces = () => (engine as unknown as { caps: { children: { geometry: object; material: object }[] } }).caps.children;
      el.view = hash;
      for (let i = 0; i < 5; i++) await frame();
      const [before, drawn, shapes] = [links(), el.stats!.frames, faces().map((c) => c.geometry)];
      const ids = new Set<string>();
      for (let i = 0; i < 40; i++) {
        const hit = engine.pick(200 + i * 22, 300 + (i % 5) * 60);
        if (hit) ids.add(hit.entity.id);
        engine.setHover(hit?.entity.id ?? null);
        await frame();
      }
      const same = faces().length === shapes.length && faces().every((c, i) => c.geometry === shapes[i]);
      const hovered = links() - before;
      engine.restyle();
      await frame();
      return { ids: ids.size, frames: el.stats!.frames - drawn, faces: shapes.length, same, hovered, restyled: links() - before };
    }, hash);
    expect(seen.ids).toBeGreaterThan(3);
    expect(seen.frames).toBeGreaterThan(3);
    expect(seen.faces).toBeGreaterThan(0);
    expect(seen).toMatchObject({ same: true, hovered: 0, restyled: 0 });
  }
  expect(problems).toEqual([]);
});

test('a click on a cut wall takes the wall', async ({ page }) => {
  const loft = 5450;
  let walls: { id: string; at: P3 }[] = [];
  await page.route('**/buildings/detached-house.json', async (route) => {
    const geo = await (await route.fetch()).json() as Geometry;
    const upper = geo.storeys.find((s) => s.id === 's-upper')!;
    geo.storeys.push({ ...upper, id: 's-loft', elevation: { ...upper.elevation, value: loft } });
    walls = geo.walls.filter((w) => w.storey === 's-upper').flatMap((w) => w.solids.flatMap((s) => sliceSolid(s, { normal: [0, 0, 1], d: loft + 4 }))
      .map((r) => ({ id: w.id, at: [0, 1, 2].map((k) => r.reduce((n, p) => n + p[k], 0) / r.length) as P3 })));
    await route.fulfill({ json: geo });
  });
  const problems = await open(page, '/?building=detached-house&lang=en&theme=light#storey=s-upper&labels=0');
  expect(walls.length).toBeGreaterThan(0);
  const picked = await page.evaluate((points) => {
    const { engine } = document.querySelector('nosquare-viewer') as unknown as { engine: import('../src/scene/engine.ts').Engine };
    return points.map((p) => {
      const { x, y } = engine.toScreen(engine.toWorld(p));
      const hit = engine.pick(x, y);
      return { id: hit?.entity.id, z: hit && Math.round(engine.toModel(hit.world)[2]) };
    });
  }, walls.map((w) => w.at));
  expect(picked).toEqual(walls.map((w) => ({ id: w.id, z: loft + 4 })));
  expect(problems).toEqual([]);
});

test('a storey alone shows the floor of a room 60 cm below the others', async ({ page }) => {
  let floor: P3[] = [];
  await page.route('**/buildings/detached-house.json', async (route) => {
    const geo = await (await route.fetch()).json() as Geometry;
    const room = geo.rooms.find((r) => r.id === 'r-bath')!;
    const down = (p: P3): P3 => [p[0], p[1], p[2] - 600];
    room.floor.facets = room.floor.facets.map((f) => f.map(down));
    for (const s of geo.slabs) if (s.room === room.id) for (const x of s.solids) [x.bottom, x.top] = [x.bottom.map(down), x.top.map(down)];
    floor = room.floor.facets[0];
    await route.fulfill({ json: geo });
  });
  const problems = await open(page, '/?building=detached-house&lang=en&theme=light#storey=s-upper&view=top&labels=0');
  const inside = [0.2, 0.35, 0.5].map((k) => [0, 1, 2].map((i) => floor[0][i] + (floor.reduce((n, p) => n + p[i], 0) / floor.length - floor[0][i]) * 2 * k) as P3);
  const hits = await page.evaluate((points) => {
    const { engine } = document.querySelector('nosquare-viewer') as unknown as { engine: import('../src/scene/engine.ts').Engine };
    return points.map((p) => {
      const { x, y } = engine.toScreen(engine.toWorld(p));
      return engine.pick(x, y, 0, (part) => part.role === 'floor')?.entity.id;
    });
  }, inside);
  expect(hits).toEqual(inside.map(() => 'r-bath'));
  expect(problems).toEqual([]);
});

const bar = (page: Page) => page.locator('.dock button:visible');
const pressed = async (page: Page, name: string) => (await page.locator('.dock').getByRole('button', { name, exact: true }).getAttribute('aria-pressed')) === 'true';

test('the roof button says whether the roof is seen, and always does something', async ({ page }) => {
  const problems = await open(page, '/?building=detached-house&lang=en&theme=light');
  const roof = page.locator('.dock').getByRole('button', { name: 'Roof', exact: true });
  const set = (v: string) => page.evaluate((x) => (document.querySelector('nosquare-viewer')!.view = x), v);
  expect(await pressed(page, 'Roof')).toBe(true);
  await roof.click();
  expect(await view(page)).toBe('cover=0');
  expect(await pressed(page, 'Roof')).toBe(false);
  // Whatever hides it: one press brings it back.
  for (const hash of ['cover=0', 'hide=roofs', 'storey=s-upper', 'storey=s-upper&cover=0', 'room=r-living', 'view=top', 'scope=plot', 'structure=none&hide=roofs']) {
    await set(hash);
    expect(await pressed(page, 'Roof'), hash).toBe(false);
    await roof.click();
    expect(await pressed(page, 'Roof'), hash).toBe(true);
    expect(await view(page), hash).toBe('');
  }
  const id = await page.evaluate(() => document.querySelector('nosquare-viewer')!.listElements('roof')[0].id);
  await set(`sel=${id}`);
  await page.getByRole('complementary', { name: 'Details' }).getByRole('button', { name: 'Hide' }).click();
  expect(await pressed(page, 'Roof')).toBe(false);
  await page.keyboard.press('c');
  expect(await pressed(page, 'Roof')).toBe(true);
  // While walking the roof is above, and stays there.
  await set('view=walk');
  expect(await pressed(page, 'Roof')).toBe(true);
  expect(problems).toEqual([]);
});

test('Show: a card for what is there and what is not', async ({ page }) => {
  const problems = await open(page, '/?building=detached-house&lang=en&theme=light');
  const show = page.locator('.dock').getByRole('button', { name: /^Show/ });
  const card = page.getByRole('group', { name: 'Show', exact: true });
  await page.locator('nosquare-viewer canvas').focus();
  await page.keyboard.press('s');
  await expect(card).toBeVisible();
  await expect(show).toHaveAttribute('aria-expanded', 'true');
  await expect(card.getByRole('switch', { name: 'Roof' })).toBeFocused();
  await card.getByRole('switch', { name: 'Furniture' }).click();
  await card.getByRole('switch', { name: 'Names' }).click();
  expect(await view(page)).toBe('off=furniture&labels=0');
  await expect(show).toHaveAccessibleName('Show: something is hidden');
  await card.getByRole('button', { name: 'Show everything again' }).click();
  expect(await view(page)).toBe('');
  await expect(show).toHaveAccessibleName('Show');

  // With the roof on, no ceiling can be looked at; the card says how to get there.
  const choice = (group: string, name: string) => card.getByRole('radiogroup', { name: group }).getByRole('radio', { name, exact: true });
  await expect(choice('Ceiling', 'Whole')).toBeDisabled();
  await expect(card).toContainText('Choose a storey first');
  await page.getByRole('radio', { name: 'Attic storey' }).click();
  await choice('Ceiling', 'Off').focus();
  await page.keyboard.press('ArrowRight');
  await expect(choice('Ceiling', 'Beams')).toBeFocused();
  expect(await view(page)).toBe('storey=s-upper&ceiling=beams');
  await page.keyboard.press('k');
  expect(await view(page)).toBe('storey=s-upper&ceiling=whole');
  await page.screenshot({ path: shot('show-ceiling') });
  // No beam is recorded in the ceiling of the ground floor.
  await page.getByRole('radio', { name: 'Ground floor' }).click();
  await expect(choice('Ceiling', 'Beams')).toBeHidden();
  await page.keyboard.press('k');
  expect(await view(page)).toBe('storey=s-ground');

  await expect(choice('Next door', 'Off')).toBeChecked();
  await page.keyboard.press('u');
  await expect(choice('Next door', 'Faint')).toBeChecked();
  await choice('Next door', 'Solid').click();
  expect(await view(page)).toBe('storey=s-ground&around=solid');
  // Around an upper storey there is nothing next door: who asks for it leaves the storey.
  await page.getByRole('radio', { name: 'Attic storey' }).click();
  await expect(choice('Next door', 'Off')).toBeChecked();
  await choice('Next door', 'Faint').click();
  expect(await view(page)).toBe('around=faint');

  await card.getByRole('button', { name: 'All layers' }).click();
  await expect(page.getByRole('tab', { name: 'Layers' })).toBeFocused();
  // One step back closes the card and nothing else, and the focus returns.
  await show.focus();
  await page.keyboard.press('Escape');
  await expect(card).toBeHidden();
  expect(await view(page)).toBe('around=faint');
  await page.locator('nosquare-viewer canvas').focus();
  await page.keyboard.press('s');
  await page.keyboard.press('Escape');
  await expect(page.locator('nosquare-viewer canvas')).toBeFocused();
  expect(problems).toEqual([]);
});

test('Show on a phone held sideways stands beside the house, with rows for a finger', async ({ browser }) => {
  for (const [width, height] of [[844, 390], [740, 360], [667, 375]]) {
    const context = await browser.newContext({ viewport: { width, height }, hasTouch: true, isMobile: true, reducedMotion: 'reduce' });
    const page = await context.newPage();
    await open(page, 'http://127.0.0.1:4198/?building=detached-house&lang=de&theme=light');
    await page.locator('.dock').getByRole('button', { name: 'Zeigen' }).tap();
    const [card, dock] = [(await page.locator('.pop:visible').boundingBox())!, (await page.locator('.dock').boundingBox())!];
    expect(card.x).toBeGreaterThan(width * 0.45);
    expect(card.y).toBeGreaterThanOrEqual(48);
    expect(card.y + card.height).toBeLessThanOrEqual(dock.y);
    expect(await page.locator('.pop:visible button').evaluateAll((all) => all.filter((b) => (b as HTMLElement).offsetWidth && b.getBoundingClientRect().height < 44).map((b) => b.textContent))).toEqual([]);
    await page.screenshot({ path: shot(`phone-sideways-${width}`) });
    await context.close();
  }
  // A mouse keeps the small rows.
  const desktop = await browser.newPage({ viewport: { width: 844, height: 700 } });
  await open(desktop, 'http://127.0.0.1:4198/?building=detached-house&lang=de&theme=light');
  await desktop.locator('.dock').getByRole('button', { name: 'Zeigen' }).click();
  expect((await desktop.locator('.show-row').first().boundingBox())!.height).toBeLessThan(44);
  await desktop.close();
  // The choices stay inside, where a low window puts the card at the side.
  const low = await browser.newPage({ viewport: { width: 1280, height: 480 } });
  for (const lang of ['en', 'de']) {
    await open(low, `http://127.0.0.1:4198/?building=detached-house&lang=${lang}&theme=light`);
    await low.locator('.dock').getByRole('button', { name: lang === 'en' ? 'Show' : 'Zeigen' }).click();
    const over = await low.locator('.pop:visible .segmented:visible').evaluateAll((all) => {
      const pop = all[0].closest('.pop') as HTMLElement;
      const row = all[0].parentElement!.getBoundingClientRect().right;
      return [pop.scrollWidth - pop.clientWidth, ...all.map((x) => Math.max(0, Math.round(x.getBoundingClientRect().right - row)))];
    });
    expect(over.filter(Boolean), lang).toEqual([]);
    await low.goto('about:blank');
  }
  await low.close();
});

test('Show fits into 320 px, also in German', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 568 });
  await open(page, '/?building=detached-house&lang=de&theme=light');
  await bar(page).nth(3).click();
  expect(await page.locator('.pop:visible').evaluate((x) => x.scrollWidth - x.clientWidth)).toBe(0);
  const out = await page.locator('.pop:visible [role=radio]:visible').evaluateAll((all) => {
    const right = all[0].closest('.pop')!.getBoundingClientRect().right - 8;
    return all.filter((b) => b.getBoundingClientRect().right > right || b.scrollWidth > b.clientWidth).map((b) => b.textContent);
  });
  expect(out).toEqual([]);
  await page.screenshot({ path: shot('phone-320') });
});

test('Show offers only what can be seen, and says why not', async ({ page }) => {
  const card = page.getByRole('group', { name: 'Show', exact: true });
  const furniture = card.getByRole('switch', { name: 'Furniture' });
  const button = page.locator('.dock').getByRole('button', { name: 'Furniture' });
  const whole = card.getByRole('radio', { name: 'Whole' });
  const at = async (hash: string) => {
    await page.goto('about:blank');
    await open(page, `/?building=detached-house&lang=en&theme=light#${hash}`);
    await page.locator('.dock').getByRole('button', { name: /^Show/ }).click();
  };
  await at('storey=s-ground');
  await expect(furniture).toBeEnabled();
  await expect(button).toHaveAttribute('aria-pressed', 'true');
  await furniture.click();
  await expect(button).toHaveAttribute('aria-pressed', 'false');
  await furniture.click();
  expect(await view(page)).toBe('storey=s-ground');

  await at('scope=plot&view=top&ceiling=whole');
  await expect(furniture).toBeDisabled();
  await expect(furniture).toHaveAttribute('aria-checked', 'false');
  await expect(button).toHaveAttribute('aria-pressed', 'false');
  await expect(whole).toBeDisabled();
  await expect(card).toContainText('There is none here.');
  await button.click();
  await expect(page.locator('.toast')).toHaveText('There is none here.');
  expect(await view(page)).toContain('scope=plot');

  // With the members alone the slab above is a ceiling. Under the roof there is no slab, only beams.
  await at('storey=s-ground&structure=only&ceiling=whole');
  await expect(whole).toBeChecked();
  await furniture.click();
  expect(await view(page)).toBe('storey=s-ground&ceiling=whole');
  await at('storey=s-upper&structure=only&ceiling=whole');
  await expect(card.getByRole('radio', { name: 'Beams' })).toBeChecked();
  await expect(whole).toBeHidden();
});

test('a roof that is only planned says what it needs', async ({ page }) => {
  await page.route('**/detached-house.json', async (route) => {
    const response = await route.fetch();
    const geo = await response.json();
    for (const r of geo.roofs) r.state = 'planned';
    await route.fulfill({ response, json: geo });
  });
  await open(page, '/?building=detached-house&lang=en&theme=light');
  await page.locator('.dock').getByRole('button', { name: /^Show/ }).click();
  const card = page.getByRole('group', { name: 'Show', exact: true });
  const roof = card.getByRole('switch', { name: 'Roof' });
  await expect(roof).toBeDisabled();
  await expect(card).toContainText('Not there with “Today”.');
  await page.keyboard.press('c');
  await expect(page.locator('.toast')).toHaveText('Not there with “Today”.');
  expect(await view(page)).toBe('');
  await card.getByRole('radio', { name: 'With plan' }).click();
  await expect(roof).toHaveAttribute('aria-checked', 'true');
  await expect(roof).toBeEnabled();
});

test('the dot on "More" follows the width of the window', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await open(page, '/?building=detached-house&lang=en&theme=light#mode=xray');
  const more = page.locator('.dock').getByRole('button', { name: /^More/ });
  await expect(more).toHaveAccessibleName('More');
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(more).toHaveAccessibleName(/^More: ./);
  await page.setViewportSize({ width: 1280, height: 800 });
  await expect(more).toHaveAccessibleName('More');
});

test('the plan makes walls see-through only for lines and devices in them, and gives them back', async ({ page }) => {
  const pick = (name: string) => page.getByRole('group', { name: 'Show', exact: true }).getByRole('radio', { name, exact: true }).click();
  await open(page, '/?building=detached-house&lang=en&theme=light'); // only solar panels are planned
  await page.locator('.dock').getByRole('button', { name: 'Show' }).click();
  await pick('With plan');
  expect(await view(page)).toBe('states=existing,under_construction,planned');
  await expect(page.getByRole('radiogroup', { name: 'Next door' }).getByRole('radio', { name: 'Faint' })).toBeChecked(); // it shades the panels
  await open(page, '/?building=terraced-house&lang=en&theme=light');
  await page.locator('.dock').getByRole('button', { name: 'Show' }).click();
  await pick('With plan');
  expect(await view(page)).toContain('mode=xray');
  await pick('Today');
  expect(await view(page)).toBe('');
  // Who has chosen a display since keeps it.
  await pick('With plan');
  await page.getByRole('radio', { name: 'Solid', exact: true }).first().click();
  await page.getByRole('radio', { name: 'Transparent' }).click();
  await pick('Today');
  expect(await view(page)).toBe('mode=xray');
});

test('on a phone six buttons are in sight, and the others in two cards', async ({ browser }) => {
  for (const [lang, words] of [['en', ['Orbit', 'Top', 'Walk', 'Show', 'Section', 'More']], ['de', ['3D', 'Oben', 'Begehen', 'Zeigen', 'Schnitt', 'Mehr']]] as const) {
    const context = await browser.newContext({ viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true, reducedMotion: 'reduce' });
    const page = await context.newPage();
    const problems = await open(page, `http://127.0.0.1:4198/?building=detached-house&lang=${lang}&theme=light`);
    await expect(bar(page)).toHaveText([...words]);
    const small = (selector: string) => page.locator(`${selector}:visible`).evaluateAll((all) => all.map((b) => [b.textContent, b.getBoundingClientRect(), b.scrollWidth - b.clientWidth] as const).filter(([, r, over]) => r.height < 44 || r.width < 44 || r.left < 0 || r.right > 390 || over > 0).map(([t]) => t));
    expect(await small('.dock button')).toEqual([]);
    await bar(page).nth(3).tap();
    expect(await small('.pop button')).toEqual([]);
    const top = (await page.locator('.pop:visible').boundingBox())!.y;
    expect(top).toBeGreaterThanOrEqual(422); // the upper half stays free
    await page.screenshot({ path: shot(`phone-show-${lang}`) });
    await bar(page).nth(5).tap();
    await expect(page.locator('.pop:visible')).toHaveCount(1);
    expect(await small('.pop button')).toEqual([]);
    await expect(page.locator('.pop:visible button')).toHaveCount(7); // this house has no shutters
    await page.screenshot({ path: shot(`phone-more-${lang}`) });
    await page.locator('.pop:visible button').nth(3).tap();
    expect(await view(page)).toBe('mode=wire');
    await expect(page.locator('.pop:visible')).toHaveCount(0);
    await expect(bar(page).nth(5)).toHaveAccessibleName(lang === 'en' ? 'More: Wire' : 'Mehr: Gitter');
    expect(problems).toEqual([]);
    await context.close();
  }
});

test('a storey with its garden cuts the house off, not what stands beside it', async ({ page }) => {
  await page.route('**/buildings/detached-house.json', async (route) => {
    const geo = (await (await route.fetch()).json()) as Geometry;
    const shed = geo.site!.objects.find((o) => o.id === 'e-shed')!;
    for (const s of shed.solids) for (const p of s.top) p[2] = 5000; // higher than the floor above
    await route.fulfill({ json: geo });
  });
  const geo = JSON.parse(readFileSync(new URL('detached-house/derived/geometry.json', root), 'utf8')) as Geometry;
  const ring = geo.site!.objects.find((o) => o.id === 'e-shed')!.solids[0].bottom;
  const [x, y] = [0, 1].map((k) => ring.reduce((n, p) => n + p[k], 0) / ring.length);
  const problems = await open(page, '/?building=detached-house&lang=en&theme=light#storey=s-ground&garden=1&view=top&labels=0');
  const hit = await page.evaluate(([x, y]) => {
    const { engine } = document.querySelector('nosquare-viewer') as unknown as { engine: import('../src/scene/engine.ts').Engine };
    const at = engine.toScreen(engine.toWorld([x, y, 5000]));
    const h = engine.pick(at.x, at.y, 0);
    return h && { id: h.entity.id, z: Math.round(h.point[2]) };
  }, [x, y]);
  expect(hit).toEqual({ id: 'e-shed', z: 5000 });
  // and it is drawn there: somebody gives it a colour that nothing else has
  await page.evaluate(() => document.querySelector('nosquare-viewer')!.setElementState('e-shed', { color: '#ff00ff' }));
  await page.waitForTimeout(300);
  const [[r, g, b]] = await colours(page, [[x, y, 5000]]);
  expect(Math.min(r, b) - g).toBeGreaterThan(80);
  expect(problems).toEqual([]);
});

test('the card and the details of an object never lie on each other', async ({ page }) => {
  await open(page, '/?building=detached-house&lang=en');
  for (const width of [390, 760, 761, 1000]) {
    await page.setViewportSize({ width, height: 800 });
    await page.evaluate(() => (document.querySelector('nosquare-viewer')!.view = 'sel=r-kitchen'));
    await page.locator('nosquare-viewer canvas').focus();
    await page.keyboard.press('s');
    await page.waitForTimeout(300);
    const card = (await page.locator('.pop:visible').boundingBox())!;
    const detail = page.locator('.detail');
    if (await detail.isVisible()) {
      const d = (await detail.boundingBox())!;
      expect(card.x + card.width <= d.x || d.y >= card.y + card.height, `at ${width}`).toBe(true);
    }
    await page.keyboard.press('Escape');
  }
});

test('the mouse over a wall adds no cut surface to the wireframe of a storey', async ({ page }) => {
  await page.route('**/buildings/detached-house.json', async (route) => {
    const geo = (await (await route.fetch()).json()) as Geometry;
    // a wall that runs on into the next storey
    for (const x of geo.walls.find((w) => w.id === 'w-kitchen-out-2')!.solids) for (const p of x.top) if (p[2] > 2400) p[2] = 3500;
    await route.fulfill({ json: geo });
  });
  await open(page, '/?building=detached-house&lang=en#storey=s-ground&mode=wire');
  const surfaces = await page.evaluate(() => {
    const { engine } = document.querySelector('nosquare-viewer') as unknown as { engine: { setHover(id: string | null): void; applyStyles(): void; caps: { children: unknown[] } } };
    const count = () => (engine.applyStyles(), engine.caps.children.length);
    const before = count();
    engine.setHover('w-kitchen-out-2');
    return [before, count()];
  });
  expect(surfaces[1]).toBe(surfaces[0]);
});

test('a selected field of solar panels shows the recorded rafters below it, with the source of their distances', async ({ page }) => {
  const geo = JSON.parse(readFileSync(new URL('detached-house/derived/geometry.json', root), 'utf8')) as Geometry;
  const rafter = geo.elements.find((e) => e.id === 'e-rafters-south')!.solids[3];
  const middle = [0, 1, 2].map((k) => [...rafter.top].reduce((n, p) => n + p[k], 0) / rafter.top.length) as P3;
  const view = (more = '') => `states=existing,planned&labels=0&cam=1500,-4500,7500,1300,600,4800${more}`;
  const yellow = async () => {
    const [c] = await colours(page, [middle]);
    return c[0] - c[2];
  };
  const problems = await open(page, `/?building=detached-house&lang=en#${view()}`);
  await page.waitForTimeout(500);
  expect(await yellow()).toBeLessThan(0);
  await page.evaluate((v) => { document.querySelector('nosquare-viewer')!.view = v; }, view('&sel=e-solar-1'));
  await page.waitForTimeout(500);
  expect(await yellow()).toBeGreaterThan(60);
  const card = page.getByRole('complementary', { name: 'Details' });
  await expect(card).toContainText('0.750 m, read off a plan');
  await expect(card).toContainText('0.790 m, read off a plan');
  expect(problems).toEqual([]);

  geo.elements = geo.elements.filter((e) => e.type !== 'core:rafter');
  await page.route('**/detached-house*.json', (route) => route.fulfill({ json: geo }));
  await page.goto('about:blank');
  await open(page, `/?building=detached-house&lang=de#${view('&sel=e-solar-1')}`);
  await expect(card).toContainText('Nicht eingegeben. So misst man sie');
  await page.waitForTimeout(500);
  expect(await yellow()).toBeLessThan(0);
});

test('battens below solar panels are there when somebody asks for them, and the link keeps them', async ({ page }) => {
  const cases = JSON.parse(readFileSync(new URL('../../geometry/testdata/battens-below-panels.json', import.meta.url), 'utf8')) as { field: string; geometry: Partial<Geometry> }[];
  const geo = JSON.parse(readFileSync(new URL('detached-house/derived/geometry.json', root), 'utf8')) as Geometry;
  let now = cases.find((c) => c.field === 'e-solar-1')!;
  await page.route('**/detached-house*.json', (route) => route.fulfill({ json: { ...geo, ...now.geometry } }));
  const card = page.getByRole('complementary', { name: 'Details' });
  const shown = () => page.evaluate(() => {
    const { engine } = document.querySelector('nosquare-viewer') as unknown as { engine: { batch: { parts: { below?: string; style: { visible: boolean } }[] } } };
    return engine.batch.parts.filter((p) => p.below && p.style.visible).map((p) => p.below);
  });
  const problems = await open(page, '/?building=detached-house&lang=en#states=existing,planned&sel=e-solar-1');
  await expect(card).toContainText('340 mm from one to the next (measured on site)');
  await expect.poll(shown).toEqual(['rafters']); // drawn in the next frame
  await card.getByRole('button', { name: 'Battens', exact: true }).click();
  await expect(card.getByRole('button', { name: 'Battens', exact: true })).toHaveAttribute('aria-pressed', 'true');
  await expect(card.getByRole('button', { name: 'Battens', exact: true })).toBeFocused();
  await expect.poll(shown).toEqual(['rafters', 'battens']);
  await card.getByRole('button', { name: 'Counter battens' }).click();
  await expect.poll(shown).toEqual(['rafters', 'counter', 'battens']);
  expect(await page.evaluate(() => (document.querySelector('nosquare-viewer') as unknown as { view: string }).view)).toContain('battens=counter,battens');
  await card.getByRole('button', { name: 'Rafters', exact: true }).click();
  await expect.poll(shown).toEqual(['counter', 'battens']);
  expect(await page.evaluate(() => (document.querySelector('nosquare-viewer') as unknown as { view: string }).view)).toContain('rafters=0');
  expect(problems).toEqual([]);

  now = cases.find((c) => c.field === 'e-solar-wing-east')!;
  await page.goto('about:blank');
  await open(page, '/?building=detached-house&lang=en#states=existing,planned&sel=e-solar-wing-east&battens=battens');
  await expect(card).toContainText('spacing not entered');
  for (const name of ['Rafters', 'Counter battens', 'Battens']) await expect(card.getByRole('button', { name, exact: true })).toBeDisabled();
  expect(await shown()).toEqual([]);
});

test('all solar panels by the sides of the roofs: one side is shown alone, and once more shows all', async ({ page }) => {
  const cases = JSON.parse(readFileSync(new URL('../../planning/testdata/panels-overview.json', import.meta.url), 'utf8')) as { name: string; sun: object; geometry: Partial<Geometry> }[];
  const geo = JSON.parse(readFileSync(new URL('detached-house/derived/geometry.json', root), 'utf8')) as Geometry;
  const { geometry, sun } = cases.find((c) => c.name.startsWith('two fields'))!;
  await page.route('**/detached-house*.json', (route) => route.fulfill({ json: { ...geo, roofs: geometry.roofs, solar: geometry.solar } }));
  await page.route('**/suns/*.json', (route) => route.fulfill({ json: sun }));
  const card = page.getByRole('complementary', { name: 'Details' });
  const strong = () => page.evaluate(() => {
    const { engine } = document.querySelector('nosquare-viewer') as unknown as { engine: { batch: { parts: { entity: { id: string; kind: string }; color: string; style: { visible: boolean; alpha: number } }[] } } };
    return [...new Set(engine.batch.parts.filter((p) => p.entity.kind === 'solar' && p.color === 'solar' && p.style.visible && p.style.alpha > 0.5).map((p) => p.entity.id))].sort();
  });
  const problems = await open(page, '/?building=detached-house&lang=en#states=existing,planned&sel=e-solar-main-south');
  await page.evaluate(() => document.querySelector('nosquare-viewer')!.setAttribute('sun', './suns/some.json'));
  await expect(card).toContainText('5 of them are there already.');
  const everything = await strong();
  expect(everything).toHaveLength(8);
  const south = card.getByRole('button', { name: /main house, faces south-east/ });
  await expect(south).toContainText('15 panels');
  await expect(south).toContainText('kWh for 10 of 15');
  await south.click();
  await expect(south).toHaveAttribute('aria-pressed', 'true');
  await expect.poll(strong).toEqual(['e-solar-main-south', 'e-solar-second']); // drawn in the next frame
  await expect(card.getByRole('button', { name: /^\D*5 panels/ })).toBeVisible(); // its fields, one by one
  await south.click();
  await expect(south).toHaveAttribute('aria-pressed', 'false');
  await expect.poll(strong).toEqual(everything);
  await card.getByRole('button', { name: /side wing/ }).first().click();
  await expect.poll(strong).toHaveLength(1);
  await page.evaluate(() => { document.querySelector('nosquare-viewer')!.shadowRoot!.querySelector<HTMLElement>('.detail [aria-label="Close"]')?.click(); });
  await expect(card).toBeHidden();
  await expect.poll(strong).toEqual(everything);
  expect(problems).toEqual([]);
});

test('a click is not lost when the shade arrives while the button is held', async ({ page }) => {
  let answer = () => {};
  const wait = new Promise<void>((done) => { answer = done; });
  await page.route('**/suns/*.json', async (route) => { await wait; await route.fulfill({ json: { fields: [] } }); });
  const card = page.getByRole('complementary', { name: 'Details' });
  const problems = await open(page, '/?building=detached-house&lang=en#states=existing,planned&sel=e-solar-1');
  await page.evaluate(() => document.querySelector('nosquare-viewer')!.setAttribute('sun', './suns/some.json'));
  const rafters = card.getByRole('button', { name: 'Rafters', exact: true });
  await expect(rafters).toHaveAttribute('aria-pressed', 'true');
  await rafters.hover();
  await page.mouse.down();
  answer();
  await expect.poll(() => page.evaluate(() => typeof (document.querySelector('nosquare-viewer') as unknown as { sunshine: unknown }).sunshine)).toBe('object');
  await page.mouse.up();
  await expect(rafters).toHaveAttribute('aria-pressed', 'false');
  expect(problems).toEqual([]);
});

test('the card of a roof says that the depth of its boards is assumed while its rafters are only planned', async ({ page }) => {
  const geo = JSON.parse(readFileSync(new URL('detached-house/derived/geometry.json', root), 'utf8')) as Geometry;
  for (const e of geo.elements) if (e.type === 'core:rafter') e.state = 'planned';
  await page.route('**/detached-house*.json', (route) => route.fulfill({ json: geo }));
  const card = page.getByRole('complementary', { name: 'Details' });
  const assumed = 'how deep the rafters reach at the eaves is not known';
  await open(page, '/?building=detached-house&lang=en#sel=e-roof');
  await expect(card).toContainText(assumed);
  await page.goto('about:blank');
  await open(page, '/?building=detached-house&lang=en#states=existing,planned&sel=e-roof');
  await expect(card).toContainText('not entered, drawn as usual');
  await expect(card).not.toContainText(assumed);
});

test('the card of solar panels says when rafters are planned, turned or in rows of their own', async ({ page }) => {
  const cases = JSON.parse(readFileSync(new URL('../../geometry/testdata/rafters-below-panels.json', import.meta.url), 'utf8')) as { name: string; geometry: Partial<Geometry> }[];
  const geo = JSON.parse(readFileSync(new URL('detached-house/derived/geometry.json', root), 'utf8')) as Geometry;
  let now = {};
  await page.route('**/detached-house*.json', (route) => route.fulfill({ json: { ...geo, ...now } }));
  const card = page.getByRole('complementary', { name: 'Details' });
  for (const [name, wanted] of Object.entries({
    'a row turned by 4.7 degrees': 'all of them run at an angle',
    'a row turned by 2.4 degrees': 'from one end to the other up to 0.203 m',
    'straight ones and one at an angle': 'More of them below the panels run at an angle',
    'two rows one above the other': 'They lie in 2 rows one above the other',
    'a planned one among them': '15, 1 of them only planned',
  })) {
    now = cases.find((c) => c.name === name)!.geometry;
    await page.goto('about:blank');
    const problems = await open(page, '/?building=detached-house&lang=en#states=existing,planned&sel=e-solar-1');
    await expect(card, name).toContainText(wanted);
    expect(problems, name).toEqual([]);
  }
});

test('solar panels: dark glass in a frame, crosses on those in the shade, and a card that says what is only drawn', async ({ page }) => {
  await page.route('**/suns/*.json', (route) => route.fulfill({ json: { fields: [{ id: 'e-solar-1', lost: 0.12, good: 24, shaded: [{ row: 1, column: 2, lost: 0.26 }] }], note: '' } }));
  const geo = JSON.parse(readFileSync(new URL('detached-house/derived/geometry.json', root), 'utf8')) as Geometry;
  const at = (column: number, u: number, v: number): P3 => {
    const [a, b, , d] = geo.solar![0].panels.find((p) => p.row === 1 && p.column === column)!.solid.top;
    return [0, 1, 2].map((k) => a[k] + (b[k] - a[k]) * u + (d[k] - a[k]) * v) as P3;
  };
  const light = (c: number[]) => c.reduce((n, x) => n + x, 0) / 3;
  for (const theme of ['light', 'dark']) {
    const problems = await open(page, `/?building=detached-house&lang=en&theme=${theme}#states=existing,planned&labels=0`);
    await page.evaluate(() => {
      const v = document.querySelector('nosquare-viewer')!;
      v.view = 'states=existing,planned&labels=0&cam=1500,-4500,7500,1300,600,4800';
      v.setAttribute('sun', './suns/some.json');
    });
    await page.waitForTimeout(800);
    // glass, its frame, glass in the shade, and the middle of its cross
    const [glass, frame, shaded, cross] = await colours(page, [at(1, 0.42, 0.45), at(1, 0.5, 0.009), at(2, 0.5, 0.2), at(2, 0.5, 0.5)]);
    expect(glass[2], theme).toBeGreaterThan(glass[0] + 15); // blue
    expect(light(frame) - light(glass), theme).toBeGreaterThan(40);
    expect(shaded[0] - shaded[2], theme).toBeGreaterThan(60);
    expect(light(cross) - light(shaded), theme).toBeGreaterThan(60);
    expect(problems).toEqual([]);
  }
  for (const [lang, text] of [['en', 'not entered, drawn as 0.080 m'], ['de', 'nicht eingegeben, gezeichnet mit 0,080 m']]) {
    await page.goto('about:blank');
    await open(page, `/?building=detached-house&lang=${lang}#states=existing,planned&sel=e-solar-1`);
    await expect(page.getByRole('complementary', { name: 'Details' })).toContainText(text);
  }
  // As far off the roof as the card says, whatever is shown and whoever points at it.
  const ring = geo.roofs[0].planes.find((p) => p.id === 'south')!.ring;
  for (const state of ['', '&mode=wire', '&mode=xray', '&explode=1']) {
    await page.goto('about:blank');
    await open(page, `/?building=detached-house&lang=en#states=existing,planned${state}`);
    const gap = await page.evaluate(({ ring }) => {
      const engine = (document.querySelector('nosquare-viewer') as unknown as { engine: import('../src/scene/engine.ts').Engine }).engine;
      engine.setHover('e-solar-1');
      const lift = (p: { levels: number[] }) => p.levels[0] * (engine as unknown as { explodeTarget: number }).explodeTarget;
      const roof = engine.batch.parts.find((p) => p.entity.kind === 'roof')!;
      const [a, b, c] = ring.map((p) => engine.toWorld(p, 0).toArray()).map((p) => [p[0], p[1], p[2] + lift(roof)]);
      const [u, v] = [b, c].map((p) => p.map((x, k) => x - a[k]));
      const n = [u[1] * v[2] - u[2] * v[1], u[2] * v[0] - u[0] * v[2], u[0] * v[1] - u[1] * v[0]];
      const at = engine.batch.position;
      let least = Infinity;
      for (const p of engine.batch.parts) {
        if (p.entity.id !== 'e-solar-1' || !p.style.visible) continue;
        for (let i = p.vStart; i < p.vStart + p.vCount; i++) {
          const q = [at[i * 3], at[i * 3 + 1], at[i * 3 + 2] + lift(p)];
          least = Math.min(least, n.reduce((sum, x, k) => sum + x * (q[k] - a[k]), 0) / Math.hypot(...n));
        }
      }
      return least * 1000;
    }, { ring });
    expect(Math.abs(gap - 80), state).toBeLessThan(1);
  }
  // A measurement that ends on a panel says that its height is only drawn; one along the panels does not.
  await page.goto('about:blank');
  await open(page, '/?building=detached-house&lang=en#states=existing,planned&labels=0&cam=1500,-4500,7500,1300,600,4800');
  await page.keyboard.press('l');
  const spot = (p: P3) => page.evaluate((p) => {
    const v = document.querySelector('nosquare-viewer') as unknown as { engine: import('../src/scene/engine.ts').Engine } & HTMLElement;
    const r = v.getBoundingClientRect();
    const s = v.engine.toScreen(v.engine.toWorld(p));
    return [r.left + s.x, r.top + s.y] as const;
  }, p);
  const click = async (p: P3) => page.mouse.click(...(await spot(p)));
  const label = page.locator('.label-measure');
  await click(at(1, 0.5, 0.5));
  await click(at(2, 0.5, 0.5));
  await expect(label).toHaveCount(1);
  await expect(label).not.toContainText('only drawn');
  await click(at(1, 0.5, 0.5));
  await click([ring[0][0] + 100, ring[0][1] + 60, ring[0][2] + 60]);
  await expect(label).toHaveCount(2);
  await expect(label.last()).toContainText('panel height only drawn');
});
