// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

import { mount } from 'svelte';
import './app.css';
import App from './App.svelte';

const target = document.getElementById('app');
if (target) {
  mount(App, { target });
}

if ('serviceWorker' in navigator) {
  window.addEventListener('load', () => {
    void navigator.serviceWorker.register('/sw.js').catch(() => {});
  });
}

// iOS standalone PWA: mark root and re-anchor fixed bottom bars after virtual keyboard dismissal.
const isStandalonePWA =
  window.matchMedia?.('(display-mode: standalone)').matches ||
  (navigator as Navigator & { standalone?: boolean }).standalone === true;
if (isStandalonePWA) {
  document.documentElement.classList.add('pwa-standalone');
  document.addEventListener('focusout', (e) => {
    const el = e.target as HTMLElement | null;
    if (!el || !/^(INPUT|TEXTAREA|SELECT)$/.test(el.tagName)) return;
    window.setTimeout(() => {
      const active = document.activeElement as HTMLElement | null;
      if (active && /^(INPUT|TEXTAREA|SELECT)$/.test(active.tagName)) return;
      window.scrollTo(window.scrollX, window.scrollY);
    }, 60);
  });
}
