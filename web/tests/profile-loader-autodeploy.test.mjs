import test from "node:test";
import assert from "node:assert/strict";
import {readFileSync,existsSync} from "node:fs";
const read = path => readFileSync(new URL("../"+path,import.meta.url),"utf8");
test("Go Vercel auto deploy enabled; frontend deployment policy unchanged",()=>{
 const go=JSON.parse(read("../backend-go/vercel.json"));
 const web=JSON.parse(read("vercel.json"));
 assert.equal(go.git.deploymentEnabled,true);
 assert.equal(web.git.deploymentEnabled,false);
 assert.ok(go.functions["api/worker.ts"]);
 assert.equal(existsSync(new URL("../../vercel.json",import.meta.url)),false);
});
test("exact old profile info and avatar restored, top search header removed",()=>{
 const mini=read("src/app/app/MiniAppClient.tsx");
 for(const id of ["lxProfilePage","lxProfilePhoto","lxProfileName","lxProfileUsername","lxProfileId","lxOwnerManagePanel"])assert.ok(mini.includes(id));
 assert.ok(mini.includes('tab!=="profile"&&<LexiHeader'));
 assert.ok(mini.includes("Telegram account · "));
 const css=read("src/app/app/mini.css");
 assert.ok(css.includes("#lxProfilePage .lx-profilepic"));
 assert.ok(css.includes("padding:28px 20px 12px"));
});
test("loader text removed, existing progress animation moved directly below brand",()=>{
 const mini=read("src/app/app/MiniAppClient.tsx");
 assert.doesNotMatch(mini,/Preparing your anime catalogue/);
 assert.match(mini,/<b>LEXI <em>ANIME<\/em><\/b><div className="lx-loader-track">/);
 const css=read("src/app/app/mini.css");
 assert.match(css,/\.lx-catalog-loader \.lx-loader-track\{margin:0/);
});
