// Cache-first only for real poster files in the dedicated Posters repository.
const CACHE="lexi-posters-v1";
const PREFIX="https://raw.githubusercontent.com/Search-Bot-Lexi-anime/Posters/main/posters/";
const LIMIT=180;
self.addEventListener("install",event=>{event.waitUntil(self.skipWaiting())});
self.addEventListener("activate",event=>{event.waitUntil((async()=>{for(const key of await caches.keys()){if(key.startsWith("lexi-posters-")&&key!==CACHE)await caches.delete(key)}await self.clients.claim()})())});
self.addEventListener("fetch",event=>{
 const url=event.request.url;
 if(event.request.method!=="GET"||!url.startsWith(PREFIX)||!url.toLowerCase().endsWith(".webp")&&!url.toLowerCase().endsWith(".png")&&!url.toLowerCase().endsWith(".jpg"))return;
 event.respondWith((async()=>{
  const cache=await caches.open(CACHE);
  const hit=await cache.match(event.request);if(hit)return hit;
  const response=await fetch(event.request);
  if(response.ok||response.type==="opaque"){
   await cache.put(event.request,response.clone());
   const keys=await cache.keys();
   if(keys.length>LIMIT)for(const key of keys.slice(0,keys.length-LIMIT))await cache.delete(key);
  }
  return response;
 })());
});
