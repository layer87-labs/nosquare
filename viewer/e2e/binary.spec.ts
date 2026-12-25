import { execFileSync, spawn } from 'node:child_process';
import { mkdtempSync } from 'node:fs';
import { createServer } from 'node:http';
import type { AddressInfo } from 'node:net';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { expect, type Page, test } from '@playwright/test';

/** The built command, see .github/workflows/go.yml. */
const nosquare = process.env.NOSQUARE;
const house = fileURLToPath(new URL('../../examples/terraced-house', import.meta.url));
test.skip(!nosquare, 'NOSQUARE does not name the binary');

async function shows(page: Page, url: string, own: string) {
  const problems: string[] = [];
  page.on('console', (m) => m.type() === 'error' && problems.push(m.text()));
  page.on('pageerror', (e) => problems.push(e.message));
  page.on('request', (r) => !r.url().startsWith(own) && !/^(data|blob):/.test(r.url()) && problems.push(`external request ${r.url()}`));
  await page.goto(url);
  await page.waitForFunction(() => (document.querySelector('nosquare-viewer')?.stats?.frames ?? 0) > 0);
  const rooms = await page.evaluate(() => document.querySelector('nosquare-viewer')!.listElements('room').length);
  expect(rooms).toBeGreaterThan(5);
  expect(problems).toEqual([]);
}

test('exported file works without a server', async ({ page }) => {
  const file = join(mkdtempSync(join(tmpdir(), 'nosquare-')), 'house.html');
  execFileSync(nosquare!, ['export', 'html', house, '--output', file]);
  const url = pathToFileURL(file).href;
  await shows(page, url, url);
  await page.screenshot({ path: 'test-results/shots/exported.png' });
});

test('nosquare view serves the building on this computer only', async ({ page, request }) => {
  const server = spawn(nosquare!, ['view', house, '--no-browser'], { stdio: ['ignore', 'ignore', 'pipe'] });
  try {
    const url = await new Promise<string>((resolve, reject) => {
      server.on('exit', (code) => reject(new Error(`ended with ${code}`)));
      server.stderr.on('data', (d) => {
        const found = /http:\S+/.exec(String(d));
        if (found) resolve(found[0]);
      });
    });
    await shows(page, url, url);
    expect((await request.get(url, { headers: { host: 'example.org' } })).status()).toBe(403);
    expect((await request.get(new URL('suns/building.json', url).href, { headers: { host: 'example.org' } })).status()).toBe(403);
  } finally {
    server.kill('SIGINT');
  }
});

test('nosquare view works out the shade on planned solar panels', async ({ page }) => {
  const server = spawn(nosquare!, ['view', house.replace('terraced', 'detached'), '--no-browser'], { stdio: ['ignore', 'ignore', 'pipe'] });
  try {
    const url = await new Promise<string>((resolve) => server.stderr.on('data', (d) => /http:\S+/.test(String(d)) && resolve(/http:\S+/.exec(String(d))![0])));
    await page.goto(`${url}#states=existing,planned&sel=e-solar-1`);
    await expect(page.locator('aside.detail')).toContainText('−26 %', { timeout: 30_000 });
  } finally {
    server.kill('SIGINT');
  }
});

test('nosquare view --live shows what Home Assistant says and keeps the token', async ({ page }) => {
  const token = ['invented', 'for', 'this', 'test'].join('-');
  const states = new Map(Object.entries({ 'light.kitchen': 'on', 'light.hall': 'on', 'light.study': 'off', 'binary_sensor.kitchen_window': 'on', 'binary_sensor.living_window': 'off', 'valve.main_water': 'open' }));
  const asked: string[] = [];
  const home = createServer((request, response) => {
    asked.push(`${request.method} ${request.url}`);
    if (request.headers.authorization !== `Bearer ${token}`) return void response.writeHead(401).end();
    const list = [...states].map(([entity_id, state]) => ({ entity_id, state, attributes: {} as Record<string, unknown> }));
    list.push({ entity_id: 'climate.living', state: 'heat', attributes: { current_temperature: 21.4, temperature: 21 } });
    response.end(JSON.stringify(request.url === '/api/config' ? { unit_system: { temperature: '°C' } } : list));
  });
  await new Promise<void>((done) => home.listen(0, '127.0.0.1', done));
  const env = { ...process.env, NOSQUARE_HOME_ASSISTANT_URL: `http://127.0.0.1:${(home.address() as AddressInfo).port}`, NOSQUARE_HOME_ASSISTANT_TOKEN: token };
  const server = spawn(nosquare!, ['view', house.replace('terraced', 'detached'), '--live', '--no-browser', '--verbose'], { stdio: ['ignore', 'pipe', 'pipe'], env });
  let said = '';
  const seen: string[] = [];
  page.on('response', async (r) => seen.push(await r.text().catch(() => '')));
  try {
    server.stdout.on('data', (d) => (said += d));
    const url = await new Promise<string>((resolve, reject) => {
      server.on('exit', (code) => reject(new Error(`ended with ${code}: ${said}`)));
      server.stderr.on('data', (d) => {
        said += d;
        const found = /http:\S+/.exec(String(d));
        if (found) resolve(found[0]);
      });
    });
    await page.addInitScript(() => localStorage.setItem('nosquare.lang', 'en'));
    await shows(page, `${url}#storey=s-ground`, url);
    const chip = page.locator('.chip.live');
    await expect(chip).toHaveText(/^Live · 2 lamps on · 1 open · \d+ no answer$/);
    await expect(page.locator('.label-room', { hasText: 'Living' })).toContainText('21.4 °C');
    await page.waitForTimeout(400);
    await page.screenshot({ path: 'test-results/shots/live-ground.png' });
    await chip.click();
    await expect(chip).toHaveAttribute('aria-pressed', 'true');
    expect(page.url()).not.toContain('mark'); // what is open now is not for a link
    await page.waitForTimeout(400);
    await page.screenshot({ path: 'test-results/shots/live-busy.png' });
    await chip.click();
    await page.evaluate(() => document.querySelector('nosquare-viewer')!.select('n-light-kitchen'));
    const detail = page.getByRole('complementary', { name: 'Details' });
    await expect(detail).toContainText('Stateon');
    await expect(detail.locator('.btn[aria-pressed]')).toHaveCount(0); // nothing to switch
    states.set('light.kitchen', 'off');
    await expect(detail).toContainText('Stateoff', { timeout: 10_000 });
    await page.evaluate(() => (document.querySelector('nosquare-viewer')!.view = 'storey=s-ground&mode=xray&group=water&sel=n-main-water-valve'));
    await expect(detail).toContainText('Stateopen');
    await page.waitForTimeout(400);
    await page.screenshot({ path: 'test-results/shots/live-valve.png' });
    home.closeAllConnections();
    home.close();
    await expect(chip).toHaveText('Home Assistant does not answer', { timeout: 15_000 });
    expect(new Set(asked)).toEqual(new Set(['GET /api/config', 'GET /api/states']));
    expect(seen.length).toBeGreaterThan(4);
    for (const secret of [token, new URL(env.NOSQUARE_HOME_ASSISTANT_URL).host]) expect([said, ...seen].filter((text) => text.includes(secret))).toEqual([]);
  } finally {
    server.kill('SIGINT');
    home.close();
  }
});
