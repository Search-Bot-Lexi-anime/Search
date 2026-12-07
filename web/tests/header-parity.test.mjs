import test from "node:test";
import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
const source=p=>readFileSync(new URL("../"+p,import.meta.url),"utf8");
test("shared search icon on Home, Browse and manager but not Profile or Anime details",()=>{
 const hdr=source("src/components/LexiHeader.tsx");
 assert.match(hdr,/className="lx-global-header"/);
 assert.match(hdr,/aria-label="Search anime"/);
 for(const p of ["src/app/app/MiniAppClient.tsx","src/app/manage/ManageClient.tsx"])assert.match(source(p),/<LexiHeader\b/);
 assert.doesNotMatch(source("src/app/anime/[anime_id]/page.tsx"),/<LexiHeader\b/);
 assert.match(source("src/app/app/MiniAppClient.tsx"),/tab!=="saved"&&tab!=="search"&&tab!=="profile"&&<LexiHeader/);
 assert.match(source("src/app/globals.css"),/--lexi-header-height:62px/);
});
test("transparent bar and exact no-gap content offset",()=>{
 const css=source("src/app/app/mini.css");
 assert.match(css,/padding:var\(--lexi-top\) 14px 8px/);
 assert.match(css,/padding:var\(--lexi-top\) 14px 12px/);
 assert.match(source("src/app/globals.css"),/background:transparent;border:0;box-shadow:none/);
});
