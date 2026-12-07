import test from "node:test";
import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
const read=p=>readFileSync(new URL("../"+p,import.meta.url),"utf8");
const mini=read("src/app/app/MiniAppClient.tsx");
const css=read("src/app/app/mini.css");
const route=read("src/app/anime/[anime_id]/page.tsx");
const routeCss=read("src/app/anime/[anime_id]/anime.css");

test("Home/Browse retain shared header while Profile/Saved/Search/details do not",()=>{
 assert.match(mini,/!selected&&tab!=="saved"&&tab!=="search"&&tab!=="profile"&&<LexiHeader/);
 assert.doesNotMatch(route,/<LexiHeader/);
 assert.match(css,/\.mini-catalog\.lx-saved-catalog\{padding-top:28px/);
 assert.match(routeCss,/\.anime-page\{padding-top:0\}/);
});
test("9242119 search input is the top bar itself and obsolete hint is gone",()=>{
 assert.match(css,/#lxSearchPage\{top:0\}/);
 assert.doesNotMatch(mini,/Search by anime name or alternate title/);
 assert.match(mini,/id="lxSearchInput"/);
});
test("hero progress tracks restore 9242119 five-pixel grey and 10-second orange fill",()=>{
 assert.doesNotMatch(mini,/TOP TRENDING/);
 assert.match(mini,/className="lx-featured-progress"/);
 assert.match(css,/\.lx-featured-progress button\.active::after/);
 assert.match(css,/animation:lxFeatureFill 10s linear forwards/);
 assert.match(mini,/10000\);return\(\)=>window.clearInterval\(timer\)/);
});
test("detail CTA fade is transparent at top and black at bottom, sides soften",()=>{
 for(const c of [css,routeCss]){
  assert.match(c,/rgba\(0,0,0,0\) 0%,rgba\(0,0,0,\.10\) 16%,rgba\(0,0,0,\.72\) 52%,#000 82%/);
  assert.match(c,/linear-gradient\(to right,rgba\(0,0,0,\.32\) 0%,#000 8%,#000 92%,rgba\(0,0,0,\.32\) 100%\)/);
 }
});
