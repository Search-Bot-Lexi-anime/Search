import test from "node:test";
import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
const read=p=>readFileSync(new URL("../"+p,import.meta.url),"utf8");
test("opening any anime detail starts at top and background scroll is locked",()=>{
 const s=read("src/app/app/MiniAppClient.tsx");
 assert.match(s,/key=\{selected\.anime_id\} ref=\{detailScrollRef\}/);
 assert.match(s,/detailScrollRef\.current\.scrollTop=0/);
 assert.match(s,/document\.documentElement\.style\.overflow="hidden"/);
 assert.match(s,/document\.body\.style\.overflow="hidden"/);
 assert.match(s,/window\.requestAnimationFrame\(\(\)=>window\.scrollTo/);
 assert.match(s,/behavior:"instant"/);
});
test("Saved title list is inset below the top by 28px",()=>{
 assert.match(read("src/app/app/mini.css"),/\.mini-catalog\.lx-saved-catalog\{padding-top:28px/);
});
test("cache-first images only; storage survives reloads and never retains API or Telegram invites",()=>{
 const sw=read("public/sw.js"),bridge=read("src/app/TelegramBridge.tsx");
 assert.match(bridge,/serviceWorker\.register\("\/sw\.js"/);
 assert.match(sw,/request\.destination!=="image"/);
 assert.match(sw,/request\.credentials==="include"/);
 assert.match(sw,/url\.pathname\.startsWith\("\/api\/"\)/);
 assert.match(sw,/const hit=await cache\.match\(request\)/);
 assert.match(sw,/await cache\.put\(request,network\.clone\(\)\)/);
 assert.match(sw,/MAX_IMAGES=160/);
});
test("all watch entrypoints reuse original secure modal and expiry clock",()=>{
 const mini=read("src/app/app/MiniAppClient.tsx"),actions=read("src/app/anime/[anime_id]/AnimeActions.tsx");
 const modal=read("src/components/WatchLinkModal.tsx");
 for(const s of [mini,actions])assert.match(s,/<WatchLinkModal target=\{watchTarget\}/);
 for(const id of ["timerModal","timerLoading","timerActive","timerExpired","timerText","telegramDeepLink","copyLinkBtn","retryLinkBtn"])assert.ok(modal.includes(id),id);
 assert.match(modal,/expires_in/);
 assert.match(modal,/Math\.ceil\(\(expiresAt-Date\.now\(\)\)\/1000\)/);
 assert.match(modal,/openTelegramLink\(url\)/);
 assert.match(modal,/cache:"no-store"/);
});
