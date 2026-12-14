// Gitorgasm service worker: offline shell, last-viewed API data, and Web Push.
const SHELL = 'gitorgasm-shell-v1';
const DATA = 'gitorgasm-data-v1';
// Rendered pages hold user data, so they share DATA's lifetime, not SHELL's.
const PAGES = 'gitorgasm-pages-v1';
const OFFLINE_URL = '/offline';
const DATA_TIMEOUT_MS = 4000;
const CACHED_AT = 'x-gitorgasm-cached-at';

self.addEventListener('install', event => {
  event.waitUntil(
    caches
      .open(SHELL)
      .then(cache => cache.addAll([OFFLINE_URL]))
      .then(() => self.skipWaiting())
  );
});

self.addEventListener('activate', event => {
  event.waitUntil(
    caches
      .keys()
      .then(names =>
        Promise.all(names.filter(n => ![SHELL, DATA, PAGES].includes(n)).map(n => caches.delete(n)))
      )
      .then(() => self.clients.claim())
  );
});

function clearUserData() {
  return Promise.all([caches.delete(DATA), caches.delete(PAGES)]);
}

function withTimeout(promise, ms) {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error('timeout')), ms);
    promise.then(
      value => {
        clearTimeout(timer);
        resolve(value);
      },
      error => {
        clearTimeout(timer);
        reject(error);
      }
    );
  });
}

async function stamp(response) {
  const headers = new Headers(response.headers);
  headers.set(CACHED_AT, new Date().toISOString());
  const body = await response.clone().blob();
  return new Response(body, { status: response.status, statusText: response.statusText, headers });
}

async function apiData(request) {
  const url = new URL(request.url);
  try {
    const response = await withTimeout(fetch(request), DATA_TIMEOUT_MS);
    if (response.status === 200) {
      const cache = await caches.open(DATA);
      await cache.put(request, await stamp(response));
    } else if (response.status === 401 && url.pathname === '/api/v1/me') {
      // A signed-out device keeps nothing of the last person's data.
      await clearUserData();
    }
    return response;
  } catch (error) {
    const cached = await caches.match(request, { cacheName: DATA });
    if (cached) return cached;
    throw error;
  }
}

async function navigation(request) {
  try {
    const response = await fetch(request);
    if (response.ok) {
      const cache = await caches.open(PAGES);
      await cache.put(request, response.clone());
    }
    return response;
  } catch {
    // Pages rewrite their query (a default period, a page number); the same path beats the offline screen.
    const cached =
      (await caches.match(request, { cacheName: PAGES })) ??
      (await caches.match(request, { cacheName: PAGES, ignoreSearch: true }));
    return cached ?? (await caches.match(OFFLINE_URL, { cacheName: SHELL }));
  }
}

async function cacheFirst(request) {
  const cached = await caches.match(request, { cacheName: SHELL });
  if (cached) return cached;
  const response = await fetch(request);
  if (response.ok) {
    const cache = await caches.open(SHELL);
    await cache.put(request, response.clone());
  }
  return response;
}

self.addEventListener('fetch', event => {
  const { request } = event;
  if (request.method !== 'GET') return;
  const url = new URL(request.url);
  if (url.origin !== self.location.origin) return;
  if (request.mode === 'navigate') {
    event.respondWith(navigation(request));
  } else if (
    url.pathname.startsWith('/_next/static/') ||
    url.pathname.startsWith('/icons/') ||
    url.pathname === '/favicon.ico'
  ) {
    event.respondWith(cacheFirst(request));
  } else if (url.pathname.startsWith('/api/v1/')) {
    event.respondWith(apiData(request));
  }
});

self.addEventListener('message', event => {
  const type = event.data && event.data.type;
  if (type === 'clear-data') {
    event.waitUntil(clearUserData());
  } else if (type === 'skip-waiting') {
    self.skipWaiting();
  }
});

self.addEventListener('push', event => {
  let payload = {};
  try {
    payload = event.data ? event.data.json() : {};
  } catch {
    payload = {};
  }
  const title = payload.title || 'Gitorgasm';
  event.waitUntil(
    self.registration.showNotification(title, {
      body: payload.body || '',
      tag: payload.tag || undefined,
      icon: '/icons/192',
      badge: '/icons/192',
      data: { url: payload.url || '/' },
    })
  );
});

self.addEventListener('notificationclick', event => {
  event.notification.close();
  const target = new URL(
    (event.notification.data && event.notification.data.url) || '/',
    self.location.origin
  );
  event.waitUntil(
    (async () => {
      const windows = await self.clients.matchAll({ type: 'window', includeUncontrolled: true });
      if (target.origin === self.location.origin) {
        const open = windows.find(client => new URL(client.url).origin === self.location.origin);
        if (open) {
          await open.focus();
          return open.navigate(target.href);
        }
      }
      return self.clients.openWindow(target.href);
    })()
  );
});
