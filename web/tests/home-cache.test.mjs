import test from "node:test";
import assert from "node:assert/strict";
import {HOME_CACHE_KEY,readHomeCache,writeHomeCache,verifyHome,applyHomeResponse,versionedAssetURL,resolveRepositoryAsset} from "../src/lib/homeCache.ts";
const rev=n=>n.repeat(64),sha=n=>n.repeat(40);
const sections={hero_ids:["a"],ongoing_ids:[],trending_ids:[],new_anime_ids:[],top_pick_ids:[],movie_ids:[]};
const rows=[{anime_id:"a",title:"A",genres:["Action"]},{anime_id:"b",title:"B"}];
const initial={revision:rev("a"),rows,sections,assets:{posters:{"A.webp":sha("a")},banners:{"A.webp":sha("a")}}};
function storage(){const m=new Map();return {getItem:k=>m.get(k)??null,setItem:(k,v)=>m.set(k,v)}}
test("first visit and subsequent verification each use exactly one public request",async()=>{
 const calls=[];const request=async(url,options)=>{calls.push([url,options]);return Response.json(calls.length===1?initial:{revision:initial.revision,unchanged:true})};
 const s=storage();const first=await verifyHome(null,request);assert.equal(writeHomeCache(s,first),true);
 const cached=readHomeCache(s);assert.deepEqual(cached,initial);
 const result=await verifyHome(cached,request);
 assert.equal(result,cached);assert.equal(calls.length,2);
 assert.equal(calls[0][0],"/api/home-sync");assert.equal(calls[1][0],"/api/home-sync?rev="+initial.revision);
 assert.deepEqual(calls[1][1].headers,{Accept:"application/json"});
});
test("single delta atomically updates added, edited and removed titles, sections and assets",async()=>{
 const s=storage();writeHomeCache(s,initial);s.setItem("lexi-anime:pr:123","action:1|#a~s~0");
 const response={revision:rev("b"),base:initial.revision,rows:[{anime_id:"a",title:"A edited"},{anime_id:"c",title:"C"}],deleted:["b"],order:["c","a"],sections:{...sections,hero_ids:["c"]},assets:{posters:{"A.webp":sha("b")}}};
 let calls=0;const next=await verifyHome(readHomeCache(s),async()=>{calls++;return Response.json(response)});
 assert.equal(calls,1);assert.deepEqual(next.rows.map(a=>a.title),["C","A edited"]);
 assert.deepEqual(next.sections.hero_ids,["c"]);assert.equal(next.assets.posters["A.webp"],sha("b"));
 assert.equal(next.assets.banners["A.webp"],sha("a"),"partial asset outage retains last known versions");
 assert.deepEqual(readHomeCache(s),initial);
 writeHomeCache(s,next);assert.deepEqual(readHomeCache(s),next);assert.equal(s.getItem("lexi-anime:pr:123"),"action:1|#a~s~0");
});
test("unknown server revision can return a full snapshot, including an empty catalogue",()=>{
 const next=applyHomeResponse(initial,{revision:rev("b"),rows:[],sections:{...sections,hero_ids:[]},assets:{}});
 assert.equal(next.rows.length,0);assert.deepEqual(next.sections.hero_ids,[]);
});
test("malformed update, network failure and storage quota never overwrite last good cache",async()=>{
 const s=storage();writeHomeCache(s,initial);
 await assert.rejects(()=>verifyHome(readHomeCache(s),async()=>{throw new Error("offline")}),/offline/);
 for(const bad of [{...initial,revision:rev("b"),base:rev("c"),deleted:[],order:["a","b"]},{...initial,revision:rev("b"),base:initial.revision,deleted:[],order:["a"]},{...initial,rows:[rows[0],rows[0]]},{revision:rev("b"),unchanged:true}]){
  assert.throws(()=>applyHomeResponse(initial,bad));
 }
 assert.deepEqual(readHomeCache(s),initial);
 assert.equal(writeHomeCache({...s,setItem(){throw Error("quota")}},initial),false);
 assert.deepEqual(readHomeCache(s),initial);
 s.setItem(HOME_CACHE_KEY,"bad JSON");assert.equal(readHomeCache(s),null);
});
test("only repository file content version changes its URL; removed image is invalidated",()=>{
 const poster="https://raw.githubusercontent.com/Search-Bot-Lexi-anime/Posters/main/posters/A.webp";
 const banner="https://raw.githubusercontent.com/Search-Bot-Lexi-anime/Banners/main/banners/A.webp";
 assert.equal(versionedAssetURL(poster,initial.assets),poster+"?v="+sha("a"));
 assert.equal(versionedAssetURL(banner,initial.assets),banner+"?v="+sha("a"));
 assert.equal(versionedAssetURL(poster,{posters:{"A.webp":sha("b")}}),poster+"?v="+sha("b"));
 assert.equal(versionedAssetURL(poster,{posters:{}}),null);
 assert.equal(versionedAssetURL(poster,{}),poster);
 assert.equal(versionedAssetURL("https://example.test/private?token=foo",initial.assets),"https://example.test/private?token=foo");
});

test("new and renamed files resolve only from unambiguous exact slug matches",()=>{
 const assets={posters:{"New Anime Poster 01.webp":sha("a")},banners:{"New Anime B.webp":sha("b")}};
 assert.ok(resolveRepositoryAsset("new-anime","posters",null,assets).endsWith("New%20Anime%20Poster%2001.webp?v="+sha("a")));
 assert.ok(resolveRepositoryAsset("new-anime","banners",null,assets).endsWith("New%20Anime%20B.webp?v="+sha("b")));
 assert.equal(resolveRepositoryAsset("new-anime","posters",null,{posters:{"New Anime.webp":sha("a"),"New Anime Poster.webp":sha("b")}}),null);
});
