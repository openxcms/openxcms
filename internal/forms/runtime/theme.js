// OPEN x CMS court forms: apply the user's theme before the page draws.
// The choice is the workspace's (localStorage openxcms.theme, set from its
// View menu or its rail, or this page's toggle); without one, the page keeps the
// workspace's first theme from <html data-theme>. Loaded synchronously in
// <head> so the page never flashes the other theme.
(() => {
  'use strict';
  const KEY = 'openxcms.theme'; // brand.ThemeKey
  const root = document.documentElement;
  const apply = t => {
    if (t !== 'dark' && t !== 'light') return;
    root.dataset.theme = t;
    document.dispatchEvent(new CustomEvent('natcms:theme', { detail: t }));
  };
  try { apply(localStorage.getItem(KEY)); } catch { /* storage blocked: the page's theme */ }
  // A change in the workspace (another tab) applies here at once.
  window.addEventListener('storage', e => { if (e.key === KEY) apply(e.newValue); });
  window.natcmsTheme = {
    get: () => root.dataset.theme,
    set: t => {
      apply(t);
      try { localStorage.setItem(KEY, t); } catch { /* this page only */ }
    },
  };
})();
