/* One image-only worker for both the website and Telegram Mini App. */
const IMAGE_CACHE="lexi-anime-images-v1";
const MAX_IMAGES=160;
const POSTER_CACHE="lexi-posters-v1";
const POSTER_LIMIT=180;
const BANNER_PREFIX="https://raw.githubusercontent.com/Search-Bot-Lexi-anime/Banners/main/banners/";
const POSTER_PREFIX="https://raw.githubusercontent.com/Search-Bot-Lexi-anime/Posters/main/posters/";
const sensitive=/^(?:token|access_token|auth|authorization|signature|sig|key|secret|expires|exp)$/i;
self.addEventListener("install",event=>event.waitUntil(self.skipWaiting()));
self.addEventListener("activate",event=>{
 event.waitUntil((async()=>{
  const names=await caches.keys();
  await Promise.all(names.filter(name=>(name.startsWith("lexi-anime-images-")&&name!==IMAGE_CACHE)||(name.startsWith("lexi-posters-")&&name!==POSTER_CACHE)).map(name=>caches.delete(name)));
  await self.clients.claim();
 })());
});
function repositoryImage(request,prefix){
 if(request.method!=="GET"||request.destination!=="image"||!request.url.startsWith(prefix))return false;
 const url=new URL(request.url);
 return /\.(?:webp|png|jpe?g)$/i.test(url.pathname)&&(!url.search||/^\?v=[0-9a-f]{40}$/.test(url.search));
}
function repositoryPoster(request){return repositoryImage(request,POSTER_PREFIX)}
function repositoryBanner(request){return repositoryImage(request,BANNER_PREFIX)}
function cacheable(request){
 if(request.method!=="GET"||request.destination!=="image"||request.credentials==="include")return false;
 let url;try{url=new URL(request.url)}catch{return false}
 if(url.protocol!=="https:"&&url.protocol!=="http:")return false;
 if(url.pathname.startsWith("/api/"))return false;
 if([...url.searchParams.keys()].some(key=>sensitive.test(key)))return false;
 return true;
}
async function cachedImage(request,poster,banner,event){
 let cache;
 try{
  cache=await caches.open(poster?POSTER_CACHE:IMAGE_CACHE);
  const hit=await cache.match(request);
  if(hit)return hit;
 }catch{/* Device storage may be disabled; still render from network. */}
 // Public poster files never require cookies. Normal <img> requests can use
 // credentials=include, so keep the explicit safe repository exception.
 const network=await fetch(poster||banner?new Request(request,{credentials:"omit"}):request);
 if(cache&&(network.ok||network.type==="opaque")){
  event.waitUntil((async()=>{
   try{
    await cache.put(request,network.clone());
    if((poster||banner)&&new URL(request.url).searchParams.has("v")){
     const url=new URL(request.url);
     const previous=(await cache.keys()).filter(key=>{const old=new URL(key.url);return old.origin===url.origin&&old.pathname===url.pathname&&old.href!==url.href});
     await Promise.all(previous.map(key=>cache.delete(key)));
    }
    const keys=await cache.keys(),limit=poster?POSTER_LIMIT:MAX_IMAGES;
    if(keys.length>limit)await Promise.all(keys.slice(0,keys.length-limit).map(key=>cache.delete(key)));
   }catch{/* Quota errors must not cause a second download or broken image. */}
  })());
 }
 return network;
}
self.addEventListener("fetch",event=>{
 const request=event.request,poster=repositoryPoster(request),banner=repositoryBanner(request);
 if(!poster&&!banner&&(request.url.startsWith(POSTER_PREFIX)||request.url.startsWith(BANNER_PREFIX)||!cacheable(request)))return;
 event.respondWith(cachedImage(request,poster,banner,event));
});
