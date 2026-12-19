(() => {
  'use strict';

  let theme = null;
  try {
    const saved = window.localStorage.getItem('siteinspect-theme');
    if (saved === 'dark' || saved === 'light') {
      theme = saved;
    }
  } catch (_) {
    // Storage may be unavailable in restricted contexts.
  }

  if (!theme) {
    theme =
      window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches
        ? 'dark'
        : 'light';
  }

  document.documentElement.dataset.theme = theme;
})();
