import test from "node:test";
import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
const read=path=>readFileSync(new URL("../"+path,import.meta.url),"utf8");
test("all 11 legacy homepage sections restored",()=>{
 const client=read("src/app/app/MiniAppClient.tsx");
 for(const title of ["Ongoing","Most Popular","New Animes","Top Picks For You","Anime Movies","Action","Isekai","Romance","Fantasy","Sports","All Anime"])assert.ok(client.includes('title:"'+title+'"'),title);
 assert.match(client,/sectionDefs\.map\(section=>collection\(section\.title,section\.key\)\)/);
});
test("See All opens its own section instead of unfiltered Browse",()=>{
 const client=read("src/app/app/MiniAppClient.tsx");
 assert.match(client,/onClick=\{\(\)=>openSection\(key\)\}>See All/);
 assert.match(client,/setTab\("section"\)/);
 assert.match(client,/getSectionItems\(sectionKey\)\.map/);
});
test("responsive Hero uses portrait mobile and wide desktop banner, not poster always",()=>{
 const client=read("src/app/app/MiniAppClient.tsx");
 assert.match(client,/media="\(max-width:767px\)" srcSet=\{heroAnime\.mobile_banner_url/);
 assert.match(client,/src=\{heroAnime\.banner_url\}/);\n assert.doesNotMatch(client,/heroAnime\.banner_url\|\|heroAnime\.mobile_banner_url/);
});
test("drawer removes Explore Anime and outside gestures are consumed without clicking behind",()=>{
 const client=read("src/app/app/MiniAppClient.tsx");
 const menu=client.slice(client.indexOf("{drawer&&"),client.indexOf("{searchOpen"));
 assert.doesNotMatch(menu,/Explore Anime/);
 assert.match(menu,/onPointerUp=\{e=>\{if\(e\.target===e\.currentTarget\)\{e\.preventDefault\(\);e\.stopPropagation\(\);setDrawer\(false\)/);
 assert.match(menu,/onWheel=\{e=>\{if\(e\.target===e\.currentTarget\)\{e\.preventDefault\(\);e\.stopPropagation\(\);setDrawer\(false\)/);
});
