import { cpSync, existsSync, mkdirSync, readdirSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { defineConfig, type Plugin } from 'vite';

const here = dirname(fileURLToPath(import.meta.url));
const examples = join(here, '..', 'examples');

interface Entry {
  id: string;
  name: string;
  names?: Record<string, string>;
}
function buildings(): Entry[] {
  return readdirSync(examples)
    .filter((id) => existsSync(join(examples, id, 'derived', 'geometry.json')))
    .map((id) => {
      const { name, names } = JSON.parse(readFileSync(join(examples, id, 'derived', 'geometry.json'), 'utf8')).building;
      return { id, name, names };
    });
}

/** Serves examples/<id>/derived/geometry.json as buildings/<id>.json, in development and in the built app. */
function exampleBuildings(): Plugin {
  let out = '';
  return {
    name: 'example-buildings',
    configResolved(config) {
      out = join(config.root, config.build.outDir);
    },
    configureServer(server) {
      server.middlewares.use((req, res, next) => {
        const match = /\/buildings\/([a-z0-9-]+)\.json$/.exec((req.url ?? '').split('?')[0]);
        if (!match) return next();
        res.setHeader('content-type', 'application/json');
        const file = join(examples, match[1], 'derived', 'geometry.json');
        if (match[1] === 'index') res.end(JSON.stringify(buildings()));
        else if (existsSync(file)) res.end(readFileSync(file));
        else {
          res.statusCode = 404;
          res.end('{}');
        }
      });
    },
    closeBundle() {
      const dir = join(out, 'buildings');
      mkdirSync(dir, { recursive: true });
      for (const { id } of buildings()) cpSync(join(examples, id, 'derived', 'geometry.json'), join(dir, `${id}.json`));
      writeFileSync(join(dir, 'index.json'), JSON.stringify(buildings()));
    },
  };
}

/** The licences of the libraries stay with every copy of the viewer, also inside an exported page. */
const licences = `/*!\n${readdirSync(join(here, 'licenses')).sort().map((name) => readFileSync(join(here, 'licenses', name), 'utf8').trim()).join('\n\n')}\n*/`;

export default defineConfig(({ mode }) =>
  mode === 'lib'
    ? {
        publicDir: false,
        build: {
          outDir: 'dist/lib',
          target: 'es2022',
          lib: { entry: join(here, 'src/element.ts'), formats: ['es'], fileName: 'nosquare-viewer' },
          rollupOptions: { output: { banner: licences } },
        },
      }
    : {
        base: './',
        build: { outDir: 'dist/app', target: 'es2022', rollupOptions: { input: { index: join(here, 'index.html'), component: join(here, 'component.html') }, output: { banner: licences } } },
        plugins: [exampleBuildings()],
        test: { include: ['tests/**/*.test.ts'], testTimeout: 60_000 },
      },
);
