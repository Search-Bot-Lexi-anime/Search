import {applyActivity,encodePreference,preferenceEvents,savedIDs,type Activity,type PickAnime} from "./personalPicks";

type Store=Pick<Storage,"getItem"|"setItem">;
type Pending={id:string;action:Activity;genres:string[]};
const GUEST_KEY="lexi-anime:guest-pr";
export function preferenceCacheIdentity(initData:string,unsafeId?:number){
 // Telegram account identity is only a local storage namespace. The optional
 // legacy import is separately authenticated by the server using initData.
 let id=unsafeId;
 if(initData){
  try{const user=JSON.parse(new URLSearchParams(initData).get("user")||"null");if(user?.id!==undefined)id=user.id}catch{}
 }
 const uid=initData&&typeof id==="number"&&Number.isSafeInteger(id)&&id>0?String(id):"";
 return {key:uid?"lexi-anime:pr:"+uid:GUEST_KEY,legacyKey:"lexi_saved_"+(uid||"browser"),uid};
}
const canonical=(raw:string)=>encodePreference(preferenceEvents(raw));
function read(store:Store|null,key:string):string|null{
 try{return store?.getItem(key)??null}catch{return null}
}
function localLegacy(store:Store|null,key:string):string{
 try{
  const old:unknown=JSON.parse(read(store,key)||"[]");
  const ids=Array.isArray(old)?[...new Set(old.filter((x):x is string=>typeof x==="string").reverse())].slice(0,10):[];
  return encodePreference(ids.map(id=>({id,saved:true,watched:false,genres:[]})));
 }catch{return "|"}
}
export function createDevicePreferenceCache(store:Store|null,key:string,legacyKey:string,changed:(raw:string,persisted:boolean)=>void){
 const existing=read(store,key);
 let raw=existing===null?localLegacy(store,legacyKey):canonical(existing);
 let closed=false,importing=false,started=false,cancelImport=false,storeUsable=!!store;
 let pending:Pending[]=[];
 const persist=(value:string)=>{
  raw=canonical(value);
  let persisted=false;
  try{if(store){store.setItem(key,raw);persisted=true}}catch{}
  storeUsable=persisted;
  changed(raw,persisted);
 };
 const latest=()=>{
  const value=storeUsable?read(store,key):null;
  if(value!==null)raw=canonical(value);
  return raw;
 };
 const record=(anime:PickAnime,action:Activity)=>{
  const entry={id:anime.anime_id,action,genres:anime.genres||[]};
  if(importing)pending.push(entry);
  persist(applyActivity(latest(),entry.id,entry.action,entry.genres));
 };
 return {
  get raw(){return raw},
  record,
  toggle(anime:PickAnime){record(anime,savedIDs(latest()).includes(anime.anime_id)?"unsave":"save")},
  hydrate(items:PickAnime[]){
   const byId=new Map(items.map(a=>[a.anime_id,a.genres||[]]));
   const events=preferenceEvents(latest());
   if(events.some(e=>!e.genres.length&&byId.get(e.id)?.length))persist(encodePreference(events.map(e=>e.genres.length?e:{...e,genres:byId.get(e.id)||[]})));
  },
  sync(){
   const value=read(store,key);
   cancelImport=true;
   raw=value===null?"|":canonical(value);
   storeUsable=!!store;
   changed(raw,storeUsable);
  },
  async initialize(loadLegacy?:()=>Promise<string>){
   if(started||closed)return;
   started=true;
   if(existing!==null){if(existing!==raw)persist(raw);return}
   if(!loadLegacy){persist(raw);return}
   importing=true;
   try{
    const imported=await loadLegacy();
    if(closed||cancelImport)return;
    // Never replace another tab's newer cache. For this tab, replay changes
    // made while the one-time legacy read was in flight.
    const other=storeUsable?read(store,key):null;
    if(other!==null&&canonical(other)!==raw){raw=canonical(other);changed(raw,true);return}
    if(typeof imported==="string"&&imported!==""){
     raw=canonical(imported);
     for(const a of pending)raw=applyActivity(raw,a.id,a.action,a.genres);
    }
    persist(raw);
   }catch{if(!closed&&!cancelImport)persist(latest())}
   finally{importing=false;pending=[]}
  },
  close(){closed=true;pending=[]}
 };
}
