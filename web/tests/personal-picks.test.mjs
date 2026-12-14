import test from "node:test";
import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
import {personalizedPicks,preferenceScores,preferenceEvents,encodePreference,applyActivity,savedIDs} from "../src/lib/personalPicks.ts";
const source=p=>readFileSync(new URL("../"+p,import.meta.url),"utf8");
test("genre weights personalize and cap recommendations at 25",()=>{
 const items=Array.from({length:45},(_,i)=>({anime_id:"anime-"+i,genres:i<30?["Romance","Comedy"]:["Action"],rating:i}));
 const scores=preferenceScores("romance:5,comedy:3,action:1|abc~s~romance.comedy");
 assert.deepEqual(scores,{romance:5,comedy:3,action:1});
 const picks=personalizedPicks(items,scores,[],[]);
 assert.equal(picks.length,25);
 assert.ok(picks.every(x=>x.genres.includes("Romance")));
 assert.equal(picks[0].anime_id,"anime-29");
});
test("new users receive top rated fallback with maximum 25 items",()=>{
 const items=Array.from({length:35},(_,i)=>({anime_id:"id"+i,rating:i}));
 const picks=personalizedPicks(items,{},[],["id1"]);
 assert.equal(picks.length,25);
 assert.equal(picks[0].anime_id,"id1");
});

test("drawer and loader do not rely on artificial catalogue delays",()=>{
 const src=source("src/app/app/MiniAppClient.tsx");
 assert.match(src,/<DrawerOverlay className="lx-drawer-shade"/);
 assert.match(src,/finally\{.*setLoading\(false\)/);
 assert.ok(!src.includes("setTimeout(()=>setLoading(false)"));
 assert.match(src,/verifyHome\(base,fetch,controller.signal\)/);
 assert.doesNotMatch(src,/limit=100&total=0/);
});
test("one root worker caches public repository posters with a separate limit",()=>{
 const script=source("public/sw.js");
 assert.ok(script.includes("Search-Bot-Lexi-anime/Posters/main/posters/"));
 assert.ok(script.includes("POSTER_LIMIT=180"));
 assert.ok(script.includes("const hit=await cache.match"));
 assert.ok(script.includes("if(hit)return hit"));
 assert.ok(source("src/app/TelegramBridge.tsx").includes('serviceWorker.register("/sw.js"'));
 assert.doesNotMatch(source("src/app/app/MiniAppClient.tsx"),/serviceWorker.register/);
 assert.match(source("public/poster-sw.js"),/importScripts\("\/sw.js"\)/);
});
test("compact single string counts unique genres, evicts oldest and preserves watched on unsave",()=>{
 let raw="|";
 for(let n=0;n<10;n++)raw=applyActivity(raw,"id"+n,"save",["Action","Action","Romance"]);
 raw=applyActivity(raw,"id0","watch",["Action","Romance"]);
 assert.equal(savedIDs(raw).length,10);
 assert.deepEqual(preferenceScores(raw),{action:10,romance:10});
 assert.equal(preferenceEvents(raw)[0].id,"id0");
 assert.equal(preferenceEvents(raw)[0].watched,true);
 raw=applyActivity(raw,"new","watch",["Comedy"]);
 assert.equal(preferenceEvents(raw).length,10);
 assert.equal(preferenceEvents(raw).some(e=>e.id==="id1"),false);
 assert.deepEqual(preferenceScores(raw),{action:9,romance:9,comedy:1});
 assert.equal(raw.split("action").length,2);
 assert.equal(raw.split("romance").length,2);
 raw=applyActivity(raw,"id0","unsave",[]);
 assert.equal(savedIDs(raw).includes("id0"),false);
 assert.equal(preferenceEvents(raw).some(e=>e.id==="id0"&&e.watched),true);
 assert.deepEqual(preferenceScores(raw),{action:9,romance:9,comedy:1});
});
test("legacy and Go compact PR decode to the same records",()=>{
 const old="action:2,romance:1|a~s~action.romance;b~w~action";
 const compact="action:2,romance:1|#a~s~0.1;b~w~0";
 assert.equal(encodePreference(preferenceEvents(old)),compact);
 assert.deepEqual(preferenceEvents(compact),preferenceEvents(old));
 assert.equal(applyActivity(compact,"a","watch",["Action","Romance"]),"action:2,romance:1|#a~b~0.1;b~w~0");
});
test("different preferences return different matching recommendations, with no unrelated filler or duplicates",()=>{
 const items=[
  {anime_id:"romance",rating:6,genres:["Romance"]},
  {anime_id:"action",rating:10,genres:["Action"]},
  {anime_id:"romance",rating:6,genres:["Romance"]},
  {anime_id:"hub",rating:99,genres:["Romance"],is_hub:true},
  {anime_id:"unrelated",rating:99,genres:["Comedy"]}
 ];
 assert.deepEqual(personalizedPicks(items,{romance:5},[],[]).map(x=>x.anime_id),["romance"]);
 assert.deepEqual(personalizedPicks(items,{action:5},[],[]).map(x=>x.anime_id),["action"]);
});
test("direct detail and home share device-only preferences; watch link reports anime ID",()=>{
 const home=source("src/app/app/MiniAppClient.tsx"),detail=source("src/app/anime/[anime_id]/AnimeActions.tsx"),hook=source("src/lib/useUserPreferences.ts");
 for(const page of [home,detail])assert.match(page,/useUserPreferences\(\)/);
 assert.match(hook,/createDevicePreferenceCache/);
 assert.match(hook,/fetch\("\/api\/saved"/);
 assert.doesNotMatch(hook,/method:\s*"(POST|PUT)"|\/api\/activity/);
 assert.doesNotMatch(hook,/getItem\("lexi-anime:saved"\)/);
 assert.match(source("src/components/WatchLinkModal.tsx"),/onReady\?\.\(target.animeId\)/);
});
