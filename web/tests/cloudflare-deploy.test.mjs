import assert from "node:assert/strict";
import test from "node:test";
import { readFileSync } from "node:fs";
const cfg=JSON.parse(readFileSync(new URL("../wrangler.jsonc",import.meta.url),"utf8"));
test("existing Cloudflare search Worker deploys the OpenNext entrypoint",()=>{
 assert.equal(cfg.name,"search");
 assert.equal(cfg.main,".open-next/worker.js");
 assert.equal(cfg.assets.directory,".open-next/assets");
 assert.equal(cfg.assets.binding,"ASSETS");
 assert.equal(cfg.keep_vars,true,"preserve Cloudflare dashboard variables across deploys");
 assert.ok(cfg.compatibility_flags.includes("nodejs_compat"));
});
test("Cloudflare build does not silently lose Go API proxy",()=>{
 const next=readFileSync(new URL("../next.config.ts",import.meta.url),"utf8");
 assert.ok(next.includes('process.env.GO_API_URL'));
 assert.ok(next.includes('https://search-searchbot0.vercel.app'));
 assert.ok(next.includes('"/api/:path*"'));
});

test("Cloudflare's default build command creates the Worker before Wrangler deploy",()=>{
 const pkg=JSON.parse(readFileSync(new URL("../package.json",import.meta.url),"utf8"));
 assert.equal(pkg.scripts.build,"opennextjs-cloudflare build");
 assert.equal(pkg.scripts["build:next"],"next build");
});
