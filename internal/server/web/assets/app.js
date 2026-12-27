// Runs before the page is drawn, so that a chosen theme does not flicker. Everything works without this file too.
(() => {
  const root = document.documentElement;
  const read = () => { try { return localStorage.getItem('nosquare.theme'); } catch { return null; } };
  const dark = matchMedia('(prefers-color-scheme: dark)');
  const apply = () => { const t = read(); root.dataset.theme = t === 'light' || t === 'dark' ? t : dark.matches ? 'dark' : 'light';
    for (const viewer of document.querySelectorAll('nosquare-viewer')) viewer.setAttribute('theme', root.dataset.theme);
  };
  apply();
  // a board that has been saved needs no draft any more
  if (location.search.includes('saved=')) {
    try {
      const sent = sessionStorage.getItem('nosquare.board.sent');
      if (sent) localStorage.removeItem(sent);
      sessionStorage.removeItem('nosquare.board.sent');
    } catch { /* storage is off */ }
  }
  dark.addEventListener('change', apply);

  document.addEventListener('DOMContentLoaded', () => {
    const toggle = document.querySelector('[data-theme-toggle]');
    toggle.hidden = false;
    toggle.addEventListener('click', () => {
      try { localStorage.setItem('nosquare.theme', root.dataset.theme === 'dark' ? 'light' : 'dark'); } catch { return; }
      apply();
    });
    apply();
    // on a large screen the 3D view gets a tab of its own; on a phone it takes the place of the page
    if (matchMedia('(min-width: 760px)').matches) {
      for (const link of document.querySelectorAll('[data-tab]')) link.target = '_blank';
      for (const hint of document.querySelectorAll('[data-tab-hint]')) hint.hidden = false;
    }
    // the viewer over the whole window: what it shows stands behind the "#", so every view is a link
    if (document.body.matches('.page-view, .page-example')) {
      const viewer = document.querySelector('nosquare-viewer');
      if (viewer) {
        if (location.hash.includes('=')) viewer.setAttribute('view', location.hash.slice(1));
        addEventListener('nosquare-view', ({ detail: { view } }) => history.replaceState(null, '', location.pathname + location.search + (view && '#' + view)));
        addEventListener('hashchange', () => { if (!location.hash || location.hash.includes('=')) viewer.view = location.hash.slice(1); }); // #main is the skip link
        addEventListener('keydown', (event) => { if (event.target === document.body) viewer.handleKey?.(event); });
      }
    }
    // the viewer has its own switch for the theme; the page follows it
    addEventListener('nosquare-settings', (event) => {
      if (event.detail.theme === root.dataset.theme) return;
      try { localStorage.setItem('nosquare.theme', event.detail.theme); } catch { return; }
      apply();
    });
    document.addEventListener('click', (event) => {
      for (const menu of document.querySelectorAll('details.menu[open]')) if (!menu.contains(event.target)) menu.open = false;
    });
    // a link whose secret stands behind the "#", where no server and no log on the way sees it
    const unwrap = document.querySelector('form[data-unwrap]');
    if (unwrap && location.hash.length > 1) {
      unwrap.elements.token.value = location.hash.slice(1);
      history.replaceState(null, '', location.pathname);
      unwrap.submit();
    }
    // tells that a person has this page before them: whatever fetches pages out of mails moves no hand
    const seen = document.querySelector('[data-opened]');
    if (seen) {
      const signs = ['pointermove', 'pointerdown', 'touchstart', 'keydown', 'wheel'];
      const tell = (event) => {
        if (!event.isTrusted) return;
        for (const sign of signs) removeEventListener(sign, tell);
        fetch(seen.dataset.opened, { method: 'POST', keepalive: true }).catch(() => {});
      };
      for (const sign of signs) addEventListener(sign, tell, { passive: true });
    }
    for (const input of document.querySelectorAll('[data-here]')) input.value = location.pathname + location.search;
    for (const button of navigator.clipboard ? document.querySelectorAll('[data-copy]') : []) {
      button.hidden = false;
      button.addEventListener('click', async () => {
        await navigator.clipboard.writeText(button.parentElement.querySelector('input').value);
        button.textContent = button.dataset.copy;
      });
    }
    for (const button of document.querySelectorAll('[data-print]')) {
      button.hidden = false;
      button.addEventListener('click', () => print());
    }
    const format = new Intl.DateTimeFormat(root.lang, { dateStyle: 'medium', timeStyle: 'short' });
    const day = new Intl.DateTimeFormat(root.lang, { dateStyle: 'medium' });
    for (const time of document.querySelectorAll('time[datetime]')) time.textContent = ('day' in time.dataset ? day : format).format(new Date(time.dateTime));
  });

  // signing out takes the drafts of boards and plans with it: the next person at this computer must not read them
  document.addEventListener('submit', (event) => {
    if (event.target.getAttribute('action') !== '/sign-out') return;
    try {
      for (const k of Object.keys(localStorage)) if (k.startsWith('nosquare.board.')) localStorage.removeItem(k);
      for (const k of Object.keys(sessionStorage)) if (k.startsWith('nosquare.plan.')) sessionStorage.removeItem(k);
    } catch { /* storage is off */ }
  });
  // a measure whose field has gone with another choice is not sent
  document.addEventListener('formdata', (event) => {
    for (const input of event.target.querySelectorAll('.shutter .m input:not([type=checkbox])')) if (!input.getClientRects().length) event.formData.delete(input.name);
  });
  document.addEventListener('submit', (event) => {
    const question = event.submitter?.dataset.confirm;
    if (question && !confirm(question)) return event.preventDefault();
    const busy = event.target.dataset.busy;
    if (busy) {
      const button = event.submitter;
      button.textContent = busy;
      setTimeout(() => { button.disabled = true; }); // a disabled button would not send its name and value
    }
  });
  // A line of the bill of quantities marks its objects in the 3D view; pressing it again, or Escape there, ends that.
  const lines = () => document.querySelectorAll('[data-mark]');
  document.addEventListener('click', (event) => {
    const line = event.target.closest('[data-mark]');
    const viewer = document.querySelector('nosquare-viewer');
    if (!line || !viewer) return;
    const ids = line.getAttribute('aria-pressed') === 'true' ? [] : line.dataset.mark.split(' ');
    for (const other of lines()) other.setAttribute('aria-pressed', String(other === line && ids.length > 0));
    if (viewer.stats) viewer.mark(ids);
    else viewer.setAttribute('view', 'mark=' + ids.join(',')); // still loading: it begins with this view
  });
  addEventListener('nosquare-view', (event) => {
    if (!/(^|&)mark=/.test(event.detail.view)) for (const line of lines()) line.setAttribute('aria-pressed', 'false');
  });
  // The page of a building shows its plan instead of a 3D view that cannot be computed, and says so.
  addEventListener('nosquare-error', (event) => {
    const note = document.querySelector('[data-unreadable]');
    const { problems = [], trace } = event.detail;
    if (!note || !problems.length) return;
    note.querySelector('[data-reason]').textContent = problems.slice(0, 3).map((p) => (p.place ? `${p.place}: ${p.message}` : p.message)).join(' · ');
    const report = note.querySelector('[data-report]');
    report.hidden = !trace;
    report.querySelector('code').textContent = trace ?? '';
    note.hidden = false;
  });
  // On the to-do list, what is selected in the 3D view becomes the place of the entry that is being written.
  addEventListener('nosquare-select', (event) => {
    const place = document.querySelector('[data-place]');
    const { id } = event.detail;
    if (!place || !id) return;
    const known = [...place.options].find((option) => option.value === id);
    if (known) known.selected = true;
    else {
      const name = event.target.listElements().find((element) => element.id === id)?.name ?? id;
      place.prepend(new Option(name, id, true, true));
    }
  });
  // Before digging, a tap on the plot in the 3D view chooses the place.
  addEventListener('nosquare-place', (event) => {
    const form = document.querySelector('[data-tapped]');
    if (!form) return;
    const { x, y, sigma } = event.detail;
    form.elements.at.value = [x, y, sigma].join(',');
    form.querySelector('button').disabled = false;
    document.querySelector('#answer')?.setAttribute('hidden', ''); // it is about another place
  });
  // coming back with the back button must not show a disabled button
  addEventListener('pageshow', (event) => { if (event.persisted) location.reload(); });
})();
