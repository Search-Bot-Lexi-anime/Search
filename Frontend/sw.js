'use strict';

// Cache Storage is an offline/retention layer, not a replacement for HTTP caching.
// Cross-origin opaque image responses are deliberately left to the browser HTTP cache,
// which understands their real Cache-Control / Expires headers.
const CACHE_NAME = 'lexi-image-cache-v2';
const CACHE_PREFIX = 'lexi-image-cache-';
const MAX_IMAGE_ENTRIES = 250;

function freshness(response) {
  if (!response || response.type === 'opaque' || !response.ok) return 0;
  const control = (response.headers.get('Cache-Control') || '').toLowerCase();
  if (/(^|,)\s*(no-store|no-cache|private)\b/.test(control)) return 0;
  if (response.headers.get('Vary') === '*') return 0;

  const maxAge = control.match(/(?:^|,)\s*max-age\s*=\s*"?([0-9]+)"?/);
  if (maxAge) return Number(maxAge[1]) * 1000;

  const expires = Date.parse(response.headers.get('Expires') || '');
  const date = Date.parse(response.headers.get('Date') || '');
  return Number.isFinite(expires) && Number.isFinite(date) && expires > date
    ? expires - date
    : 0;
}

function isFresh(response) {
  const cachedAt = Number(response && response.headers.get('X-Lexi-Cached-At'));
  const maxAge = Number(response && response.headers.get('X-Lexi-Max-Age'));
  if (!Number.isFinite(cachedAt) || !Number.isFinite(maxAge) || maxAge <= 0) return false;
  const ageHeader = Number(response.headers.get('Age') || 0) * 1000;
  return Date.now() - cachedAt + (Number.isFinite(ageHeader) ? ageHeader : 0) < maxAge;
}

async function touch(cache, request, response) {
  await cache.delete(request);
  await cache.put(request, response);
  const keys = await cache.keys();
  while (keys.length > MAX_IMAGE_ENTRIES) {
    await cache.delete(keys.shift());
  }
}

self.addEventListener('install', event => {
  event.waitUntil(self.skipWaiting());
});

self.addEventListener('activate', event => {
  event.waitUntil((async () => {
    const names = await caches.keys();
    await Promise.all(names
      .filter(name => name.startsWith(CACHE_PREFIX) && name !== CACHE_NAME)
      .map(name => caches.delete(name)));
    await self.clients.claim();
  })());
});

self.addEventListener('fetch', event => {
  const request = event.request;
  if (request.method !== 'GET' || request.destination !== 'image') return;
  const url = new URL(request.url);
  if (!['http:', 'https:'].includes(url.protocol)) return;

  event.respondWith((async () => {
    const cache = await caches.open(CACHE_NAME);
    const cached = await cache.match(request, { ignoreVary: true });

    if (cached && isFresh(cached)) {
      // Refresh LRU order without changing the original response payload.
      touch(cache, request, cached.clone()).catch(() => {});
      return cached;
    }

    try {
      const response = await fetch(request);
      const ttl = freshness(response);
      // Do not cache opaque, non-success, no-cache/no-store/private, or un-fresh responses.
      // The browser's native HTTP cache remains responsible for cross-origin opaque images.
      if (ttl > 0) {
        try {
          const copy = response.clone();
          const headers = new Headers(copy.headers);
          headers.set('X-Lexi-Cached-At', String(Date.now()));
          headers.set('X-Lexi-Max-Age', String(ttl));
          const stored = new Response(copy.body, {
            status: copy.status,
            statusText: copy.statusText,
            headers
          });
          await touch(cache, request, stored);
        } catch (cacheError) {
          // Quota/storage failures must never prevent an image from rendering.
        }
      } else if (cached) {
        await cache.delete(request);
      }
      return response;
    } catch (networkError) {
      // Expired entries are an offline-only fallback; online requests always revalidate.
      if (cached) return cached;
      throw networkError;
    }
  })());
});
