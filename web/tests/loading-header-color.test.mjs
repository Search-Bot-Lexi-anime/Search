import test from "node:test";
import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
const client=readFileSync(new URL("../src/app/app/MiniAppClient.tsx",import.meta.url),"utf8");
const css=readFileSync(new URL("../src/app/app/mini.css",import.meta.url),"utf8");
test("top navigation is black only while loading",()=>{
 assert.match(client,/loading\?" lx-loading":""/);
 assert.match(css,/\.lexi-classic\.lx-loading \.lx-global-header\{background:#000000!important\}/);
 assert.doesNotMatch(css,/\.lexi-classic(?!\.lx-loading) \.lx-global-header\{background:#000000/);
});
