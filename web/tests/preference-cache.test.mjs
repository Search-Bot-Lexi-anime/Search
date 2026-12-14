import test from "node:test";
import assert from "node:assert/strict";
import {registerHooks} from "node:module";
import {preferenceEvents,preferenceScores,savedIDs} from "../src/lib/personalPicks.ts";

registerHooks({resolve(specifier,context,next){
 if(specifier==="./personalPicks"&&context.parentURL?.endsWith("/preferenceCache.ts"))return next("./personalPicks.ts",context);
 return next(specifier,context);
}});
const {createDevicePreferenceCache,preferenceCacheIdentity}=await import("../src/lib/preferenceCache.ts");
const store=()=>{const values=new Map();return {getItem:k=>values.get(k)??null,setItem:(k,v)=>values.set(k,v),removeItem:k=>values.delete(k)}};
const anime=(anime_id,genres=["Action"])=>({anime_id,genres});
const identity=id=>preferenceCacheIdentity("user="+encodeURIComponent(JSON.stringify({id})));
const open=(s,id,changed=()=>{})=>{const {key,legacyKey}=identity(id);return createDevicePreferenceCache(s,key,legacyKey,changed)};
test("PR uses a single scalar string per Telegram account and never shares guest data",async()=>{
 const s=store(),a=open(s,11),b=open(s,22);
 await a.initialize();await b.initialize();
 a.record(anime("one"),"save");b.record(anime("two",["Romance"]),"watch");
 assert.equal(typeof s.getItem(identity(11).key),"string");
 assert.deepEqual(savedIDs(open(s,11).raw),["one"]);
 assert.deepEqual(preferenceScores(open(s,22).raw),{romance:1});
 assert.equal(preferenceCacheIdentity("").key,"lexi-anime:guest-pr");
 assert.equal(s.getItem(preferenceCacheIdentity("").key),null);
 assert.equal(preferenceCacheIdentity("",11).uid,"");
});
test("legacy PR imports once; reopening and subsequent activity do not call the server",async()=>{
 const s=store();let calls=0;
 const load=async()=>{calls++;return "action:1|a~s~action"};
 const a=open(s,11);
 await a.initialize(load);a.record(anime("a"),"watch");a.record(anime("b",["Romance"]),"save");
 const reopened=open(s,11);
 await reopened.initialize(load);reopened.toggle(anime("b",["Romance"]));
 assert.equal(calls,1);
 assert.equal(reopened.raw,"action:1|#a~b~0");
});
test("recent ten unique titles keep genre counts correct across cache reloads",async()=>{
 const s=store(),a=open(s,11);
 await a.initialize();
 for(let i=0;i<10;i++)a.record(anime("id"+i,["Action","Action","Romance"]),"save");
 a.record(anime("id0",["Action","Romance"]),"watch");
 a.record(anime("new",["Comedy"]),"watch");
 const b=open(s,11);await b.initialize();
 assert.equal(preferenceEvents(b.raw).length,10);
 assert.equal(preferenceEvents(b.raw).some(e=>e.id==="id1"),false);
 assert.deepEqual(preferenceScores(b.raw),{action:9,romance:9,comedy:1});
 b.toggle(anime("id0",["Action","Romance"]));
 assert.equal(preferenceEvents(b.raw).find(e=>e.id==="id0").watched,true);
 assert.equal(savedIDs(b.raw).includes("id0"),false);
});
test("local actions made during import are replayed without duplicate genres",async()=>{
 const s=store(),a=open(s,11);let resolve;
 const ready=a.initialize(()=>new Promise(r=>resolve=r));
 a.record(anime("local",["Romance"]),"watch");
 a.record(anime("a"),"watch");
 resolve("action:1|a~s~action");await ready;
 assert.deepEqual(preferenceScores(a.raw),{action:1,romance:1});
 assert.equal(preferenceEvents(a.raw).find(e=>e.id==="a").saved,true);
 assert.equal(preferenceEvents(a.raw).length,2);
});
test("other tabs and cache clear are respected",async()=>{
 const s=store(),a=open(s,11),b=open(s,11);
 await a.initialize();await b.initialize();
 a.record(anime("a"),"watch");b.record(anime("b"),"save");a.sync();
 assert.equal(preferenceEvents(a.raw).length,2);
 s.removeItem(identity(11).key);a.sync();
 assert.equal(a.raw,"|");
});
test("unavailable storage keeps local in-memory activity instead of dropping it",async()=>{
 const s={getItem:()=> "action:1|#a~w~0",setItem:()=>{throw new Error("quota")}};
 const notices=[],a=open(s,11,(raw,ok)=>notices.push(ok));
 await a.initialize();
 a.record(anime("b"),"watch");a.record(anime("c"),"save");
 assert.equal(preferenceEvents(a.raw).length,3);
 assert.deepEqual(notices,[false,false]);
});
test("legacy local saves stay account-specific and hydrate from catalogue",async()=>{
 const s=store();s.setItem(identity(11).legacyKey,JSON.stringify(["a","b","a"]));s.setItem("lexi-anime:saved",'["wrong"]');
 const a=open(s,11);await a.initialize(async()=>"");
 a.hydrate([anime("a"),anime("b",["Romance"])]);
 assert.deepEqual(savedIDs(a.raw),["a","b"]);
 assert.deepEqual(preferenceScores(a.raw),{action:1,romance:1});
 assert.equal(open(s,22).raw,"|");
});
