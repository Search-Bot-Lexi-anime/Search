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
test("homepage hero uses repository-backed landscape banners",()=>{
 const client=read("src/app/app/MiniAppClient.tsx");
 assert.ok(client.includes("repositoryBannerSrc"));
 assert.ok(client.includes('media="(orientation: landscape)" srcSet={heroBannerSrc||heroPosterSrc||undefined}'));
 assert.ok(client.includes("src={heroPosterSrc||undefined}"));
 assert.ok(!client.includes("src={heroAnime.banner_url}"));
 assert.ok(client.includes("const heroBannerSrc=heroAnime?resolveRepositoryAsset(heroAnime.anime_id,\"banners\",repositoryBannerSrc(heroAnime.anime_id),assets):undefined"));
});
test("drawer removes Explore Anime and outside gestures are consumed without clicking behind",()=>{
 const client=read("src/app/app/MiniAppClient.tsx");
 const menu=client.slice(client.indexOf("{drawer&&"),client.indexOf("{searchOpen"));
 assert.doesNotMatch(menu,/Explore Anime/);
 assert.match(menu,/<DrawerOverlay className="lx-drawer-shade" onDismiss=\{\(\)=>setDrawer\(false\)\}/);
 const overlay=read("src/components/DrawerOverlay.tsx");
 assert.match(overlay,/installDrawerGestures\(shield,window/);
 assert.match(overlay,/className="lx-drawer-guard"/);
});
