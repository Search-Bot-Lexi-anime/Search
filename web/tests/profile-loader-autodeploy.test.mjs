import test from "node:test";
import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
const read = path => readFileSync(new URL("../"+path,import.meta.url),"utf8");
test("Hobby-safe Git auto deployment disabled at both Vercel roots",()=>{
 const root=JSON.parse(read("../vercel.json"));
 const web=JSON.parse(read("vercel.json"));
 assert.equal(root.git.deploymentEnabled,false);
 assert.equal(web.git.deploymentEnabled,false);
 assert.ok(root.functions["main.py"]);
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
