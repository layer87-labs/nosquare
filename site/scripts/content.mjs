// Prepares everything that has its single source elsewhere in the repository:
//   the built viewer and the example buildings  -> public/viewer
//   docs/*.md and viewer/README.md              -> src/content/docs/reference (generated, not in git)
//   output of the program (scripts/generate.mjs) -> src/generated, public
import { createHash } from 'node:crypto';
import { cpSync, existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { basename, dirname, join, normalize, relative } from 'node:path';
import { fileURLToPath } from 'node:url';
import { generate } from './generate.mjs';

const site = join(dirname(fileURLToPath(import.meta.url)), '..');
const root = join(site, '..');
const REPO = 'https://github.com/layer87-labs/nosquare/blob/main';
const fail = (text) => {
  console.error(`content: ${text}`);
  process.exit(1);
};

/** Source file in the repository -> page. The order in the sidebar is in astro.config.mjs. */
const PAGES = {
  'docs/why.md': { slug: 'why', description: 'Your own AI instead of a chat, text files instead of a closed format, and what we say no to.' },
  'docs/self-hosting.md': { slug: 'self-hosting', description: 'Which way for whom, what a server needs, what to watch, and a checklist before you open it to everybody.' },
  'docs/data-model.md': { slug: 'data-model', description: 'Observations, model and derived geometry: what is stored, and why.' },
  'docs/geometry-format.md': { slug: 'geometry-format', title: 'Geometry format', description: 'geometry.json, the contract between the core and every view.' },
  'docs/from-drawings.md': { slug: 'from-drawings', title: 'From construction drawings', description: 'New buildings: rooms, walls and openings from the dimension chains of a drawing, and what check says about them.' },
  'docs/survey-workflow.md': { slug: 'survey-method', title: 'Survey method', description: 'The measuring method in full: instruments, measurements per room, checks and limits.' },
  'docs/operations.md': { slug: 'operations', title: 'Running a server', description: 'An instance of your own on Kubernetes or with Docker Compose: database, settings, backup.' },
  'docs/reports/phase-0.md': { slug: 'accuracy-study', title: 'Accuracy study', description: 'The experiment behind the accuracy figures, with setup, results and limits.' },
  'viewer/README.md': { slug: 'viewer', title: 'Viewer component', description: 'The web component, its attributes and events, and the URL parameters of a view.' },
};

function viewer() {
  const dist = join(root, 'viewer', 'dist');
  if (!existsSync(join(dist, 'app', 'index.html')) || !existsSync(join(dist, 'lib', 'nosquare-viewer.js')))
    fail('the viewer is not built. Run: cd ../viewer && npm ci && npm run build');
  const target = join(site, 'public', 'viewer');
  rmSync(target, { recursive: true, force: true });
  cpSync(join(dist, 'app'), target, { recursive: true });
  cpSync(join(dist, 'lib', 'nosquare-viewer.js'), join(target, 'nosquare-viewer.js'));
}

// the server is developed on its own branch; without it there is no page about it
for (const source of Object.keys(PAGES)) if (source === 'docs/operations.md' && !existsSync(join(root, source))) delete PAGES[source];

/** Links between the documents become links between pages, links into the repository point to GitHub. */
function link(source, target, dir) {
  if (/^(https?:|#|mailto:)/.test(target)) return target;
  const [path, hash] = target.split('#');
  const file = normalize(join(dirname(source), path));
  const page = PAGES[file];
  if (page) return `../${page.slug}/${hash ? `#${hash}` : ''}`;
  if (!existsSync(join(root, file))) return null;
  if (/\.(png|webp|svg)$/.test(file)) {
    mkdirSync(join(dir, 'images'), { recursive: true });
    const name = `${basename(dirname(file))}-${basename(file)}`;
    cpSync(join(root, file), join(dir, 'images', name));
    return `./images/${name}`;
  }
  return `${REPO}/${file}${hash ? `#${hash}` : ''}`;
}

function diagram(code, source) {
  const id = createHash('sha256').update(code.trim()).digest('hex').slice(0, 10);
  const file = join(site, 'src', 'diagrams', `${id}.svg`);
  if (!existsSync(file)) fail(`${source}: a diagram has changed. Run: node scripts/diagrams.mjs`);
  return `<figure class="diagram">${readFileSync(file, 'utf8').trim()}</figure>`;
}

function pages() {
  const dir = join(site, 'src', 'content', 'docs', 'reference');
  rmSync(join(dir, 'images'), { recursive: true, force: true });
  for (const [source, page] of Object.entries(PAGES)) {
    let text = readFileSync(join(root, source), 'utf8');
    const title = page.title ?? /^# (.+)$/m.exec(text)[1];
    text = text.replace(/^# .+\n+/, '');
    text = text.replace(/```mermaid\n([\s\S]*?)```/g, (_, code) => diagram(code, source));
    // Code blocks and inline code stay as they are.
    text = text
      .split(/(```[\s\S]*?```|`[^`\n]*`)/)
      .map((part, i) =>
        i % 2
          ? part
          : part.replace(/(!?)\[([^\]]*)\]\(([^)\s]+)\)/g, (_, image, label, target) => {
              const to = link(source, target, dir);
              if (to) return `${image}[${label}](${to})`;
              console.warn(`content: ${source}: ${target} does not exist, ${image ? 'picture left out' : 'link removed'}`);
              return image ? '' : label;
            }),
      )
      .join('');
    // Links whose label is code: the split above takes them apart.
    text = text.replace(/\[(`[^`\n]+`)\]\(([^)\s]+)\)/g, (_, label, target) => {
      const to = target.startsWith('../') && /^\.\.\/[a-z-]+\/(#|$)/.test(target) ? target : link(source, target, dir);
      return to ? `[${label}](${to})` : label;
    });
    const front = { title, description: page.description, editUrl: `https://github.com/layer87-labs/nosquare/edit/main/${source}` };
    const head = Object.entries(front).map(([k, v]) => `${k}: ${JSON.stringify(v)}`);
    writeFileSync(join(dir, `${page.slug}.md`), `---\n${head.join('\n')}\n---\n\n${text}`);
  }
}

function program() {
  const out = join(site, 'src', 'generated');
  rmSync(out, { recursive: true, force: true });
  try {
    generate(out);
  } catch (error) {
    fail(error.message);
  }
  cpSync(join(out, 'cli.md'), join(site, 'src', 'content', 'docs', 'reference', 'cli.md'));
  rmSync(join(out, 'cli.md'));
  const sheets = join(site, 'public', 'sheets');
  rmSync(sheets, { recursive: true, force: true });
  cpSync(join(out, 'sheets'), sheets, { recursive: true });
  cpSync(join(out, 'measuring-sheet.pdf'), join(site, 'public', 'measuring-sheet.pdf'));
}

viewer();
pages();
program();
console.log(`content: viewer, ${Object.keys(PAGES).length} documents and the program output are ready in ${relative(process.cwd(), site) || '.'}`);
