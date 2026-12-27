// Takes the pictures of the site from the example buildings: src/assets/shots/<name>-<light|dark>.webp.
// Run after a change of the viewer or the examples: npm run content && npm run shots
import { mkdirSync, readFileSync } from 'node:fs';
import { createServer } from 'node:http';
import { join } from 'node:path';
import { chromium } from '@playwright/test';
import sharp from 'sharp';

const OUT = 'src/assets/shots';
const WIDE = { width: 1400, height: 880 };
/** The picture on top of the README: house and garden from the south-east. */
const WIDE_FLAT = { width: 1400, height: 800 };
const GARDEN = 'cam=28500,-16500,14000,7000,1500,1200';
const CARD = { width: 720, height: 450 };
/** `ui`: with the controls of the full viewer. `zoom`: the part of the view to keep, as x, y, width and height from 0 to 1. */
const SHOTS = [
  { name: 'hero', building: 'detached-house', view: `ground=clear&mode=xray&group=water,rain,irrigation,power,control&${GARDEN}`, size: WIDE_FLAT },
  { name: 'detached-house-whole', building: 'detached-house', view: '', size: WIDE },
  { name: 'terraced-house-whole', building: 'terraced-house', view: '', size: WIDE },
  { name: 'office-whole', building: 'office', view: '', size: WIDE },
  { name: 'detached-house-card', building: 'detached-house', view: 'layers=plumb:cold_water,plumb:hot_water,plumb:waste_water&mode=xray', size: CARD, zoom: [0.14, 0.1, 0.72, 0.72] },
  { name: 'terraced-house-card', building: 'terraced-house', view: 'cutv=y,5400', size: CARD, zoom: [0.22, 0.1, 0.52, 0.52] },
  { name: 'office-card', building: 'office', view: 'scope=house&cutv=y,11500', size: { width: 720, height: 640 }, zoom: [0, 0.01, 1, 0.703] },
  { name: 'viewer', building: 'detached-house', view: 'scope=house&group=water&sel=n-basin-bath', size: { width: 1280, height: 800 }, ui: true },
  { name: 'provenance', building: 'terraced-house', view: 'color=provenance&cover=0&storey=s-ground', size: { width: 1280, height: 720 }, ui: true },
];

const server = createServer((req, res) => {
  const path = new URL(req.url, 'http://x').pathname;
  try {
    const file = readFileSync(join('public/viewer', path === '/' ? 'index.html' : path));
    res.setHeader('content-type', path.endsWith('.js') ? 'text/javascript' : path.endsWith('.css') ? 'text/css' : path.endsWith('.json') ? 'application/json' : 'text/html');
    res.end(file);
  } catch {
    res.writeHead(404).end();
  }
}).listen(0, '127.0.0.1');
await new Promise((r) => server.once('listening', r));
const origin = `http://127.0.0.1:${server.address().port}`;

mkdirSync(OUT, { recursive: true });
const only = process.argv.slice(2);
const browser = await chromium.launch({ args: ['--use-angle=swiftshader', '--enable-unsafe-swiftshader', '--ignore-gpu-blocklist'] });
try {
  for (const shot of SHOTS.filter((s) => !only.length || only.includes(s.name))) {
    for (const theme of ['light', 'dark']) {
      const page = await browser.newPage({ viewport: shot.size, deviceScaleFactor: shot.zoom ? 2 : 1, reducedMotion: 'reduce' });
      await page.addInitScript(() => localStorage.setItem('nosquare.tools', '9'));
      await page.goto(`${origin}/?building=${shot.building}&lang=en&theme=${theme}${shot.ui ? '' : '&embed'}#${shot.view}`);
      await page.waitForFunction(() => (document.querySelector('nosquare-viewer')?.stats?.frames ?? 0) > 0);
      if (!shot.ui)
        await page.evaluate(() => {
          const style = document.createElement('style');
          style.textContent = '.root > :not(.stage), .stage > :not(canvas) { visibility: hidden !important; }';
          document.querySelector('nosquare-viewer').shadowRoot.append(style);
        });
      await page.waitForTimeout(600);
      const [x, y, w, h] = shot.zoom ?? [0, 0, 1, 1];
      const { width, height } = shot.size;
      const png = await page.screenshot({ clip: { x: x * width, y: y * height, width: w * width, height: h * height } });
      const file = join(OUT, `${shot.name}-${theme}.webp`);
      const { size } = await sharp(png).webp({ quality: 88 }).toFile(file);
      console.log(`${file} ${(size / 1024).toFixed(0)} KiB`);
      await page.close();
    }
  }
} finally {
  await browser.close();
  server.close();
}
