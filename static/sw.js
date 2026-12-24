const CACHE_NAME = 'siteinspect-shell-v3';
const SHELL_ASSETS = [
  '/static/css/style.css',
  '/static/js/common.js',
  '/static/js/app.js',
  '/static/js/auth.js',
  '/static/js/floor_plans.js',
  '/static/js/team.js',
  '/static/js/report.js',
  '/static/img/logo.svg',
  '/static/img/icon-192.png',
  '/static/img/icon-512.png',
  '/static/offline.html',
  '/manifest.webmanifest',
];

function isStaticShellAsset(pathname) {
  if (pathname === '/manifest.webmanifest' || pathname === '/static/offline.html') {
    return true;
  }
  return (
    pathname.startsWith('/static/css/') ||
    pathname.startsWith('/static/js/') ||
    pathname.startsWith('/static/img/')
  );
}

self.addEventListener('install', (event) => {
  event.waitUntil(
    caches
      .open(CACHE_NAME)
      .then((cache) => cache.addAll(SHELL_ASSETS))
      .then(() => self.skipWaiting())
  );
});

self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((keys) =>
        Promise.all(
          keys
            .filter((key) => key.startsWith('siteinspect-shell-') && key !== CACHE_NAME)
            .map((key) => caches.delete(key))
        )
      )
      .then(() => self.clients.claim())
  );
});

self.addEventListener('fetch', (event) => {
  const request = event.request;
  if (request.method !== 'GET') {
    return;
  }

  let url;
  try {
    url = new URL(request.url);
  } catch (_) {
    return;
  }

  if (url.origin !== self.location.origin) {
    return;
  }

  // Network-only for app HTML navigations (never cache authenticated pages)
  // with offline fallback to the cached shell page.
  if (request.mode === 'navigate' && !url.pathname.startsWith('/api/') && !url.pathname.startsWith('/static/')) {
    event.respondWith(
      fetch(request).catch(() =>
        caches.match('/static/offline.html').then(
          (cached) =>
            cached ||
            new Response('You are offline.', {
              status: 503,
              statusText: 'Service Unavailable',
              headers: { 'Content-Type': 'text/plain; charset=utf-8' },
            })
        )
      )
    );
    return;
  }

  if (!isStaticShellAsset(url.pathname)) {
    return;
  }

  event.respondWith(
    fetch(request)
      .then((response) => {
        if (response && response.status === 200) {
          const clone = response.clone();
          caches.open(CACHE_NAME).then((cache) => cache.put(request, clone)).catch(() => {});
        }
        return response;
      })
      .catch(() => caches.match(request))
  );
});
