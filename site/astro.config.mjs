import starlight from '@astrojs/starlight';
import { defineConfig } from 'astro/config';
import { existsSync } from 'node:fs';

// Nothing is loaded from another host; the browser enforces it.
const policy = [
  "default-src 'self'",
  "script-src 'self' 'unsafe-inline' 'wasm-unsafe-eval'",
  "style-src 'self' 'unsafe-inline'",
  "img-src 'self' data: blob:",
  "connect-src 'self' data: blob:",
  "worker-src 'self' blob:",
].join('; ');

export default defineConfig({
  site: 'https://layer87-labs.github.io',
  base: '/nosquare',
  trailingSlash: 'always',
  integrations: [
    starlight({
      title: 'Nosquare',
      description: 'Survey a building with simple measurements and get a 3D model that knows every pipe, cable and valve.',
      logo: { src: './src/assets/logo.svg', alt: '' },
      favicon: '/favicon.svg',
      social: [{ icon: 'github', label: 'GitHub', href: 'https://github.com/layer87-labs/nosquare' }],
      editLink: { baseUrl: 'https://github.com/layer87-labs/nosquare/edit/main/site/' },
      customCss: ['./src/styles/site.css'],
      head: [{ tag: 'meta', attrs: { 'http-equiv': 'Content-Security-Policy', content: policy } }],
      expressiveCode: { defaultProps: { overridesByLang: { 'sh,text': { frame: 'none' } } }, themes: ['github-dark-default', 'github-light-default'], styleOverrides: { borderRadius: '0.5rem', borderColor: 'var(--border)', frames: { shadowColor: 'transparent' } } },
      sidebar: [
        { label: 'Demo', items: ['demo/detached-house', 'demo/terraced-house', 'demo/office'] },
        {
          label: 'Guide',
          items: ['guide/how-it-works', 'guide/first-building', 'guide/measuring', 'guide/ai-and-program', 'reference/why', 'guide/claude-code', 'guide/viewer', 'guide/drawings', 'guide/objects-and-properties', 'guide/accuracy', 'guide/limits', 'guide/installation'],
        },
        {
          label: 'Reference',
          items: ['reference/cli', 'reference/viewer', 'reference/data-model', 'reference/geometry-format', 'reference/own-types', 'reference/from-drawings', 'reference/survey-method', 'reference/self-hosting', ...(existsSync('../docs/operations.md') ? ['reference/operations'] : []), 'reference/accuracy-study'],
        },
      ],
    }),
  ],
});
