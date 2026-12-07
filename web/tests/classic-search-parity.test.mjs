import test from "node:test";
import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
const c=readFileSync(new URL("../src/app/app/MiniAppClient.tsx",import.meta.url),"utf8");
const css=readFileSync(new URL("../src/app/app/mini.css",import.meta.url),"utf8");
test("9242119 search input uses original Back, Clear SVG and semantics",()=>{
 for(const id of ["lxSearchPage","lxSearchBack","lxSearchInput","lxSearchClear"])assert.ok(c.includes('id="'+id+'"'));
 assert.match(c,/hidden=\{!query\}/);
 assert.match(c,/d="M15 18l-6-6 6-6"/);
 assert.match(c,/d="M18 6 6 18M6 6l12 12"/);
});
test("final mobile values from original 9242119 search bar preserved",()=>{
 for(const x of ["46.08px","2.17px","16.8px","15.4px","26px","1.5svh","91.2%"])assert.ok(css.includes(x),"missing "+x);
 assert.match(css,/#lxSearchPage \.lx-search input::placeholder\{color:#fff;opacity:1\}/);
 assert.match(css,/#lxSearchPage #lxSearchClear\[hidden\]\{display:none\}/);
});
