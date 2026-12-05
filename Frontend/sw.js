'use strict';

const CACHE_NAME = 'lexi-image-cache-v1';
const MAX_IMAGE_ENTRIES = 2000;

self.addEventListener('install', event => {
  event.waitUntil(self.skipWaiting());
});

self.addEventListener('activate', event => {
  event.waitUntil((async () => {
    const names = await caches.keys();
    await Promise.all(names.filter(name => name.startsWith('lexi-image-cache-') && name !== CACHE_NAME).map(name => caches.delete(name)));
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
    if (cached) return cached;

    try {
      const response = await fetch(request);
      if (response && (response.ok || response.type === 'opaque')) {
        try {
          await cache.put(request, response.clone());
          const keys = await cache.keys();
          if (keys.length > MAX_IMAGE_ENTRIES) {
            await cache.delete(keys[0]);
          }
        } catch (cacheError) {
          // Quota or opaque-response cache failures must not block image display.
        }
      }
      return response;
    } catch (networkError) {
      const fallback = await cache.match(request, { ignoreVary: true });
      if (fallback) return fallback;
      throw networkError;
    }
  })());
});
