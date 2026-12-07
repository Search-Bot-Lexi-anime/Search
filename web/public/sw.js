/* Image-only persistent cache for Lexi Anime (never caches APIs, auth or invite links). */
const IMAGE_CACHE="lexi-anime-images-v1";
const MAX_IMAGES=160;
const sensitive=/^(?:token|access_token|auth|authorization|signature|sig|key|secret|expires|exp)$/i;
self.addEventListener("install",event=>event.waitUntil(self.skipWaiting()));
self.addEventListener("activate",event=>{
 event.waitUntil((async()=>{
  const names=await caches.keys();
  await Promise.all(names.filter(name=>name.startsWith("lexi-anime-images-")&&name!==IMAGE_CACHE).map(name=>caches.delete(name)));
  await self.clients.claim();
 })());
});
function cacheable(request){
 if(request.method!=="GET"||request.destination!=="image"||request.credentials==="include")return false;
 let url;try{url=new URL(request.url)}catch{return false}
 if(url.protocol!=="https:"&&url.protocol!=="http:")return false;
 if(url.pathname.startsWith("/api/"))return false;
 if([...url.searchParams.keys()].some(key=>sensitive.test(key)))return false;
 return true;
}
self.addEventListener("fetch",event=>{
 const request=event.request;
 if(!cacheable(request))return;
 event.respondWith((async()=>{
  const cache=await caches.open(IMAGE_CACHE);
  const hit=await cache.match(request);
  if(hit)return hit;
  const network=await fetch(request);
  if(network.ok||network.type==="opaque"){
   event.waitUntil((async()=>{
    try{
     await cache.put(request,network.clone());
     const keys=await cache.keys();
     if(keys.length>MAX_IMAGES)await Promise.all(keys.slice(0,keys.length-MAX_IMAGES).map(key=>cache.delete(key)));
    }catch{/* Quota or storage restrictions must not break image rendering. */}
   })());
  }
  return network;
 })().catch(()=>fetch(request)));
});
