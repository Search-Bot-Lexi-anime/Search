import test from "node:test";
import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
const file=(p)=>readFileSync(new URL("../"+p,import.meta.url),"utf8");
test("owner section options open dedicated per-section selectors",()=>{
 const mini=file("src/app/app/MiniAppClient.tsx");
 const page=file("src/app/manage/page.tsx");
 const sections=file("src/app/manage/SectionsManageClient.tsx");
 for(const key of ["ongoing","popular","new","picks","movies","hero"]) {
  assert.ok(mini.includes('["'+key+'","Manage '),key);
  assert.ok(page.includes('"'+key+'"'),"route "+key);
 }
 for(const id of ["ongoing_ids","trending_ids","new_anime_ids","top_pick_ids","movie_ids","hero_ids"])assert.ok(sections.includes(id));
 assert.ok(sections.includes('aria-pressed={active}'));
 assert.ok(sections.includes('sm-item"+(active?" selected":"")'));
 assert.ok(sections.includes('onClick={()=>toggle(anime.anime_id)}'));
 assert.ok(sections.includes('"/api/admin/catalog-selections"'));
 assert.ok(sections.includes('normalize(selections)'));
 assert.ok(page.includes("<ManageClient/>"));
});
test("orange selected outlines follow the existing brand color",()=>{
 const styles=file("src/app/manage/sections.css");
 assert.match(styles,/\.sm-item\.selected\{[^}]*border-color:#ff5e00/);
});
test("catalogue manager has no global search-menu header and has centered refresh",()=>{
 const client=file("src/app/manage/ManageClient.tsx");
 const css=file("src/app/manage/manage.css");
 assert.doesNotMatch(client,/<LexiHeader\s*\/>/);
 assert.ok(client.includes('className="manage-header-copy"'));
 assert.ok(client.includes('className="manage-refresh"'));
 assert.ok(client.includes('className="manage-search"'));
 assert.ok(css.includes('.manage-header-copy{grid-column:2}'));
 assert.ok(css.includes('.manage-form-label'));
});
