// Public catalogue only: never store Telegram initData, invites, or account PR.
export const HOME_CACHE_KEY="lexi-anime:home-v1";
export type HomeRow={anime_id:string;title:string};
export type HomeSections=Partial<Record<"hero_ids"|"trending_ids"|"ongoing_ids"|"top_pick_ids"|"new_anime_ids"|"movie_ids",string[]>>;
export type AssetRevisions=Partial<Record<"posters"|"banners",Record<string,string>>>;
export type HomeSnapshot<T extends HomeRow=HomeRow>={revision:string;rows:T[];sections:HomeSections;assets:AssetRevisions};
type Store=Pick<Storage,"getItem"|"setItem">;
const object=(v:unknown):v is Record<string,unknown>=>!!v&&typeof v==="object"&&!Array.isArray(v);
const revision=(v:unknown):v is string=>typeof v==="string"&&/^[0-9a-f]{64}$/.test(v);
const strings=(v:unknown):v is string[]=>Array.isArray(v)&&v.every(x=>typeof x==="string");
const unique=(ids:string[])=>new Set(ids).size===ids.length;
const sectionKeys=["hero_ids","trending_ids","ongoing_ids","top_pick_ids","new_anime_ids","movie_ids"] as const;
function validateRows<T extends HomeRow>(v:unknown):T[] {
 if(!Array.isArray(v)||!v.every(r=>object(r)&&typeof r.anime_id==="string"&&r.anime_id&&typeof r.title==="string")||!unique(v.map(r=>r.anime_id)))throw new Error("Invalid catalogue rows");
 return v as T[];
}
function validateSections(v:unknown):HomeSections {
 if(!object(v))throw new Error("Invalid homepage sections");
 const out:HomeSections={};
 for(const key of sectionKeys){const ids=v[key];if(!strings(ids))throw new Error("Invalid homepage section");out[key]=ids}
 return out;
}
function validateAssets(v:unknown):AssetRevisions {
 if(!object(v))throw new Error("Invalid asset revisions");
 const out:AssetRevisions={};
 for(const key of ["posters","banners"] as const){
  if(!Object.hasOwn(v,key))continue;
  const files=v[key];
  if(!object(files)||Object.values(files).some(sha=>typeof sha!=="string"||!/^[0-9a-f]{40}$/.test(sha)))throw new Error("Invalid asset version");
  out[key]=files as Record<string,string>;
 }
 return out;
}
export function readHomeCache<T extends HomeRow>(store:Store|null):HomeSnapshot<T>|null {
 try {
  const raw=store?.getItem(HOME_CACHE_KEY);if(!raw)return null;
  const value:unknown=JSON.parse(raw);
  if(!object(value)||!revision(value.revision))return null;
  return {revision:value.revision,rows:validateRows<T>(value.rows),sections:validateSections(value.sections),assets:validateAssets(value.assets)};
 }catch{return null}
}
export function writeHomeCache<T extends HomeRow>(store:Store|null,snapshot:HomeSnapshot<T>):boolean {
 try{if(!store)return false;store.setItem(HOME_CACHE_KEY,JSON.stringify(snapshot));return true}catch{return false}
}
// Validate and assemble the entire update before replacing the cached snapshot.
export function applyHomeResponse<T extends HomeRow>(base:HomeSnapshot<T>|null,value:unknown):HomeSnapshot<T>{
 if(!object(value)||!revision(value.revision))throw new Error("Invalid catalogue revision");
 if(value.unchanged===true){if(!base||base.revision!==value.revision)throw new Error("Missing catalogue base");return base}
 const incoming=validateRows<T>(value.rows),sections=validateSections(value.sections);
 const assets={...base?.assets,...validateAssets(value.assets)};
 let rows=incoming;
 if(Object.hasOwn(value,"base")){
  if(!base||base.revision!==value.base||!strings(value.deleted)||!unique(value.deleted)||!strings(value.order)||!unique(value.order))throw new Error("Invalid catalogue delta");
  const byId=new Map(base.rows.map(r=>[r.anime_id,r]));
  for(const id of value.deleted){if(!byId.delete(id))throw new Error("Unknown deleted anime")}
  for(const r of incoming){if(value.deleted.includes(r.anime_id))throw new Error("Conflicting catalogue delta");byId.set(r.anime_id,r)}
  if(byId.size!==value.order.length||value.order.some(id=>!byId.has(id)))throw new Error("Incomplete catalogue delta");
  rows=value.order.map(id=>byId.get(id)!);
 }
 return {revision:value.revision,rows,sections,assets};
}
export async function verifyHome<T extends HomeRow>(base:HomeSnapshot<T>|null,request:typeof fetch=fetch,signal?:AbortSignal):Promise<HomeSnapshot<T>>{
 const url="/api/home-sync"+(base?"?rev="+encodeURIComponent(base.revision):"");
 const response=await request(url,{cache:"no-store",signal,headers:{Accept:"application/json"}});
 if(!response.ok)throw new Error("Catalogue request failed");
 return applyHomeResponse(base,await response.json());
}
export function versionedAssetURL(url:string|null|undefined,assets:AssetRevisions):string|null {
 if(!url)return null;
 const match=/^https:\/\/raw\.githubusercontent\.com\/Search-Bot-Lexi-anime\/(Posters\/main\/posters|Banners\/main\/banners)\/([^?#]+)$/.exec(url);
 if(!match)return url;
 try{
  const kind=match[1].startsWith("Posters")?"posters":"banners",name=decodeURIComponent(match[2]);
  const files=assets[kind];
  if(!files)return url;
  const hash=Object.hasOwn(files,name)?files[name]:null;
  // A successful manifest can explicitly remove an asset.
  return hash?url+"?v="+hash:null;
 }catch{return url}
}

// A new or renamed file may not be in the deployed filename mapping yet.
// Match only an unambiguous exact slug in the verified repository tree.
export function resolveRepositoryAsset(animeId:string,kind:"posters"|"banners",mapped:string|null,assets:AssetRevisions):string|null{
 const existing=versionedAssetURL(mapped,assets);
 if(existing)return existing;
 const files=assets[kind];if(!files)return null;
 const normalize=(name:string)=>name.normalize("NFKD").replace(/[\u0300-\u036f]/g,"").toLowerCase().replace(/[^a-z0-9]+/g,"-").replace(/^-|-$/g,"");
 const slug=normalize(animeId),names=Object.keys(files).filter(name=>{
  const stem=name.replace(/\.(webp|png|jpe?g)$/i,"");
  const exact=normalize(stem),withoutSuffix=normalize(stem.replace(kind==="posters"?/[ _-]+poster(?:[ _-]+\d+)?$/i:/[ _-]+(?:banner|b)(?:[ _-]+\d+)?$/i,""));
  return exact===slug||withoutSuffix===slug;
 });
 if(names.length!==1)return null;
 const repo=kind==="posters"?"Posters":"Banners";
 return "https://raw.githubusercontent.com/Search-Bot-Lexi-anime/"+repo+"/main/"+kind+"/"+encodeURIComponent(names[0])+"?v="+files[names[0]];
}
