// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only
// Zero-Trust PWA Service Worker: caches immutable static App Shell assets only;
// /api/* and SSE streams remain strictly NetworkOnly.

const CACHE_NAME = 'amnis-shell-v9';
const ICON_ASSETS = [
  '/favicon.svg',
  '/favicon-32.png',
  '/apple-touch-icon.png',
  '/icon-192.png',
  '/icon-512.png',
  '/icon-maskable-512.png',
];

function isHtmlResponse(res) {
  const ct = (res.headers.get('content-type') || '').toLowerCase();
  return ct.includes('text/html');
}

self.addEventListener('install', (event) => {
  event.waitUntil(
    caches.open(CACHE_NAME).then((cache) => cache.addAll([...ICON_ASSETS, '/manifest.webmanifest'])),
  );
  self.skipWaiting();
});

self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((keys) => Promise.all(keys.filter((k) => k !== CACHE_NAME).map((k) => caches.delete(k)))),
  );
  self.clients.claim();
});

self.addEventListener('fetch', (event) => {
  const req = event.request;
  if (req.method !== 'GET') return;

  const url = new URL(req.url);
  if (url.origin !== self.location.origin) return;
  if (url.pathname.startsWith('/api/')) return;

  if (req.mode === 'navigate') {
    event.respondWith(
      fetch(req)
        .then((res) => {
          if (res.ok && isHtmlResponse(res)) {
            const copy = res.clone();
            caches.open(CACHE_NAME).then((c) => c.put('/index.html', copy));
          }
          return res;
        })
        .catch(() => caches.match('/index.html').then((cached) => cached || Response.error())),
    );
    return;
  }

  const isAsset = url.pathname.startsWith('/assets/');
  const isIcon = ICON_ASSETS.includes(url.pathname);
  if (isAsset || isIcon) {
    const cacheKey = isIcon ? url.pathname : req;
    event.respondWith(
      caches.match(cacheKey).then(
        (cached) =>
          cached ||
          fetch(req).then((res) => {
            if (res.ok && !isHtmlResponse(res)) {
              const copy = res.clone();
              caches.open(CACHE_NAME).then((c) => c.put(cacheKey, copy));
            }
            return res;
          }),
      ),
    );
  }
});
