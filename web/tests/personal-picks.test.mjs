import test from "node:test";
import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
import {personalizedPicks,preferenceScores} from "../src/lib/personalPicks.ts";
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
test("drawer shield prevents click-through and loader has no artificial wait",()=>{
 const src=source("src/app/app/MiniAppClient.tsx");
 assert.ok(src.includes("lx-drawer-guard"));
 assert.ok(src.includes("dismissDrawer()"));
 assert.ok(src.includes('if(!drawer&&!drawerGuard)return'));
 assert.ok(src.includes("finally{setLoading(false)}"));
 assert.ok(!src.includes("setTimeout(()=>setLoading(false)"));
 const css=source("src/app/app/mini.css");
 assert.ok(css.includes("touch-action:none;overscroll-behavior:none;pointer-events:auto"));
});
test("poster service worker exclusively caches repository posters with a limit",()=>{
 const script=source("public/poster-sw.js");
 assert.ok(script.includes("Search-Bot-Lexi-anime/Posters/main/posters/"));
 assert.ok(script.includes("const LIMIT=180"));
 assert.ok(script.includes("const hit=await cache.match"));
 assert.ok(script.includes("if(hit)return hit"));
 assert.ok(source("src/app/app/MiniAppClient.tsx").includes('serviceWorker.register("/poster-sw.js")'));
});
