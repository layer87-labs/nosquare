import { readFileSync } from 'node:fs';
import { expect, test, vi } from 'vitest';

// The script of the server's pages. "Remove" on the page of found lines sends action=remove only with its button, and a
// browser leaves a button out that is disabled while the form is being sent.
test('a button that says it is saving is still sent with the form', () => {
  vi.useFakeTimers();
  const listeners: Record<string, ((event: object) => void)[]> = {};
  const page = {
    documentElement: { dataset: {} },
    querySelector: () => null,
    querySelectorAll: () => [],
    addEventListener: (name: string, f: (event: object) => void) => { (listeners[name] ??= []).push(f); },
  };
  const script = readFileSync(new URL('../../internal/server/web/assets/app.js', import.meta.url), 'utf8');
  new Function('document', 'matchMedia', 'location', 'localStorage', 'sessionStorage', 'addEventListener', script)(
    page, () => ({ matches: false, addEventListener: () => {} }), { search: '' }, {}, {}, () => {});

  const button = { name: 'action', value: 'remove', disabled: false, textContent: 'Remove', dataset: {} };
  const form = { dataset: { busy: 'Saving …' }, getAttribute: () => '/found' };
  for (const f of listeners.submit!) f({ target: form, submitter: button, preventDefault: () => {} });
  expect(button.textContent).toBe('Saving …');
  expect(button.disabled).toBe(false); // now the browser collects the fields
  vi.runAllTimers();
  expect(button.disabled).toBe(true); // and nobody sends it twice
  vi.useRealTimers();
});
