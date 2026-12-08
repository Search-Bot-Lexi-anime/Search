import test from "node:test";
import assert from "node:assert/strict";
import {readFileSync,existsSync} from "node:fs";
import {collectAllPages} from "../src/lib/catalog.ts";
const src=p=>readFileSync(new URL("../"+p,import.meta.url),"utf8");
test("automatic catalogue fetch collects every page before one render",async()=>{
 const pages=[];
 const list=await collectAllPages(async page=>{
  pages.push(page);
  return page===1?{rows:[{anime_id:"one"},{anime_id:"two"}],hasMore:true}:{rows:[{anime_id:"two"},{anime_id:"three"}],hasMore:false};
 });
 assert.deepEqual(pages,[1,2]);assert.deepEqual(list.map(x=>x.anime_id),["one","two","three"]);
 const mini=src("src/app/app/MiniAppClient.tsx");
 assert.match(mini,/collectAllPages\(catalogPage\)/);
 assert.doesNotMatch(mini,/Load more anime|titles shown|setHasMore|setPage\(/);
 assert.match(mini,/anime available/);
});
test("endless empty backend continuation is reported, not displayed partially",async()=>{
 await assert.rejects(()=>collectAllPages(async page=>page===1?{rows:[{anime_id:"one"}],hasMore:true}:{rows:[],hasMore:true}),/empty continuation/);
});
test("drawer is independently scrollable, outside gestures close, and legacy icons remain",()=>{
 const mini=src("src/app/app/MiniAppClient.tsx"),css=src("src/app/app/mini.css");
 assert.match(mini,/body\.style\.position="fixed"/);
 assert.match(mini,/root\.style\.overflow="hidden"/);
 assert.ok(mini.includes("onTouchMove={e=>{if(e.target===e.currentTarget){e.preventDefault();e.stopPropagation();setDrawer(false)"),"outside touch must be consumed");
 assert.ok(mini.includes("onWheel={e=>{if(e.target===e.currentTarget){e.preventDefault();e.stopPropagation();setDrawer(false)"),"outside wheel must be consumed");
 const sideMenu=mini.slice(mini.indexOf("{drawer&&"),mini.indexOf("{searchOpen"));
 assert.doesNotMatch(sideMenu,/\["profile","Profile"\]/);
 for(const icon of ["◷","✦","♡","◇","▦"])assert.ok(mini.includes(icon));
 assert.match(css,/overscroll-behavior:contain;touch-action:pan-y/);
 assert.ok(css.includes(".lx-drawer-shade{touch-action:none;overscroll-behavior:none}"));
});
test("gallery images fit any aspect ratio without crop or hover zoom",()=>{
 for(const css of [src("src/app/app/mini.css"),src("src/app/anime/[anime_id]/anime.css")]){
  assert.match(css,/object-fit:contain/);
  assert.match(css,/transform:none!important/);
 }
});
test("loading app canvas and navbar are exactly black",()=>{
 assert.match(src("src/app/app/mini.css"),/\.lexi-classic\.lx-loading \.lx-bottom\{background:#000000!important\}/);
});
test("retired Python backend is gone and active Go bot plus web UI remain",()=>{
 assert.equal(existsSync(new URL("../../Root/main.py",import.meta.url)),false);
 const go=src("../backend-go/cmd/api/telegram_bot.go");
 assert.match(go,/processBotCallback/);
 assert.match(src("src/app/app/MiniAppClient.tsx"),/collectAllPages/);
});

test("secondary header menu also has no Profile and freezes underlying scroll",()=>{
 const header=src("src/components/LexiHeader.tsx");
 assert.doesNotMatch(header,/\["Profile","\/?view=profile"\]/);
 assert.match(header,/root\.style\.overflow="hidden"/);
 assert.ok(header.includes("onTouchMove={e=>{if(e.target===e.currentTarget){e.preventDefault();e.stopPropagation();setMenu(false)"),"outside header drawer touch must be consumed");
 assert.match(src("src/app/globals.css"),/lx-global-nav-panel\{overflow-y:auto;overscroll-behavior:contain;touch-action:pan-y/);
});
