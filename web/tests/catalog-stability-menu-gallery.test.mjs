import test from "node:test";
import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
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
 assert.match(mini,/onTouchMove=\{e=>\{if\(e\.target===e\.currentTarget\)setDrawer\(false\)\}\}/);
 assert.match(mini,/onWheel=\{e=>\{if\(e\.target===e\.currentTarget\)setDrawer\(false\)\}\}/);
 const sideMenu=mini.slice(mini.indexOf("{drawer&&"),mini.indexOf("{searchOpen"));
 assert.doesNotMatch(sideMenu,/\["profile","Profile"\]/);
 for(const icon of ["◷","✦","♡","◇","▦"])assert.ok(mini.includes(icon));
 assert.match(css,/overscroll-behavior:contain;touch-action:pan-y/);
 assert.match(css,/lx-drawer-shade\{position:fixed;inset:0;overscroll-behavior:none;touch-action:pan-y\}/);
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
test("only unused static legacy website files are removed, new website and bot retained",()=>{
 const python=src("../Root/main.py");
 assert.doesNotMatch(python,/send_from_directory\(FRONTEND_DIR/);
 assert.match(python,/@health_app\.get\("\/manage"\)/);
});

test("secondary header menu also has no Profile and freezes underlying scroll",()=>{
 const header=src("src/components/LexiHeader.tsx");
 assert.doesNotMatch(header,/\["Profile","\/?view=profile"\]/);
 assert.match(header,/root\.style\.overflow="hidden"/);
 assert.match(header,/onTouchMove=\{e=>\{if\(e\.target===e\.currentTarget\)setMenu\(false\)\}\}/);
 assert.match(src("src/app/globals.css"),/lx-global-nav-panel\{overflow-y:auto;overscroll-behavior:contain;touch-action:pan-y/);
});
