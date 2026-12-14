import test from "node:test";
import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
import vm from "node:vm";
const prefix="https://raw.githubusercontent.com/Search-Bot-Lexi-anime/Posters/main/posters/";
function fixture(){
 const listeners={},stores=new Map(),network=[];
 const getStore=name=>{
  if(!stores.has(name))stores.set(name,new Map());
  return stores.get(name);
 };
 vm.runInNewContext(readFileSync(new URL("../public/sw.js",import.meta.url),"utf8"),{
  self:{addEventListener:(name,cb)=>listeners[name]=cb},
  URL,Request:class {constructor(request,opts){Object.assign(this,request,opts)}},
  caches:{open:async name=>{
   const store=getStore(name);
   return {match:async r=>store.get(r.url),put:async (r,res)=>store.set(r.url,res),keys:async()=>[...store.keys()].map(url=>({url})),delete:async r=>store.delete(r.url)};
  }},
  fetch:async request=>{network.push(request);return {ok:true,type:"cors",clone(){return this}}}
 });
 const load=async request=>{
  let response;const work=[];
  listeners.fetch({request,respondWith:r=>response=r,waitUntil:r=>work.push(r)});
  if(!response)return false;
  await response;await Promise.all(work);return true;
 };
 return {load,stores,network};
}
const req=(url,overrides={})=>({url,method:"GET",destination:"image",credentials:"include",...overrides});
test("public poster with normal image credentials is downloaded once and cached across requests",async()=>{
 const f=fixture(),poster=req(prefix+"Example.webp");
 assert.equal(await f.load(poster),true);
 assert.equal(await f.load(poster),true);
 assert.equal(f.network.length,1);
 assert.equal(f.network[0].credentials,"omit");
 assert.equal(f.stores.get("lexi-posters-v1").size,1);
});
test("API, signed URLs and credentialed non-poster images are never intercepted",async()=>{
 const f=fixture();
 assert.equal(await f.load(req("https://example.test/api/saved",{credentials:"same-origin",destination:""})),false);
 assert.equal(await f.load(req(prefix+"Example.webp?token=private")),false);
 assert.equal(await f.load(req("https://example.test/user.jpg")),false);
 assert.equal(f.network.length,0);
});
test("poster cache remains independently bounded",async()=>{
 const f=fixture();
 for(let i=0;i<182;i++)await f.load(req(prefix+i+".webp"));
 assert.equal(f.stores.get("lexi-posters-v1").size,180);
 assert.equal(f.stores.get("lexi-posters-v1").has(prefix+"0.webp"),false);
 await f.load(req(prefix+"181.webp"));
 assert.equal(f.network.length,182);
});
test("changed poster and banner revisions replace prior entries while unchanged images reuse cache",async()=>{
 const f=fixture(),v1="?v="+"a".repeat(40),v2="?v="+"b".repeat(40);
 const poster=prefix+"Example.webp",banner="https://raw.githubusercontent.com/Search-Bot-Lexi-anime/Banners/main/banners/Example.webp";
 await f.load(req(poster+v1));await f.load(req(banner+v1));await f.load(req(poster+v1));
 assert.equal(f.network.length,2);
 await f.load(req(poster+v2));await f.load(req(banner+v2));await f.load(req(poster+v2));
 assert.equal(f.network.length,4);
 assert.equal(f.stores.get("lexi-posters-v1").has(poster+v1),false);
 assert.equal(f.stores.get("lexi-anime-images-v1").has(banner+v1),false);
 assert.equal(f.stores.get("lexi-posters-v1").has(poster+v2),true);
 assert.equal(await f.load(req(poster+"?v=invalid",{credentials:"omit"})),false);
});
