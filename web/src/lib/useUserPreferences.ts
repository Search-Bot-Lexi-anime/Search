"use client";
import {useCallback,useEffect,useRef,useState} from "react";
import {applyActivity,encodePreference,preferenceEvents,savedIDs,type Activity,type PickAnime} from "./personalPicks";

const GUEST_KEY="lexi-anime:guest-pr";
type Pending={id:string;action:Activity;genres:string[]};
const request=async(initData:string,activity?:Pending):Promise<string>=>{
 const response=await fetch(activity?"/api/activity":"/api/saved",{
  cache:"no-store",keepalive:!!activity,
  headers:{"Content-Type":"application/json","X-Telegram-Init-Data":initData},
  ...(activity?{method:"POST",body:JSON.stringify({anime_id:activity.id,action:activity.action})}:{})
 });
 const result=await response.json();
 if(!response.ok||typeof result.PR!=="string")throw new Error(result.error||"Preferences could not be synced");
 return result.PR;
};
function guestPreference():string{
 try{
  const stored=localStorage.getItem(GUEST_KEY);
  if(stored!==null)return stored;
  // Only import explicitly anonymous legacy saves. The old global key mixed
  // different Telegram accounts and must never be merged into a user profile.
  const legacy:unknown=JSON.parse(localStorage.getItem("lexi_saved_browser")||"[]");
  const ids=Array.isArray(legacy)?[...new Set(legacy.filter((x):x is string=>typeof x==="string"))].slice(-10).reverse():[];
  const raw=encodePreference(ids.map(id=>({id,saved:true,watched:false,genres:[]})));
  localStorage.setItem(GUEST_KEY,raw);
  localStorage.removeItem("lexi_saved_browser");
  return raw;
 }catch{return "|"}
}
function storeGuest(raw:string){try{localStorage.setItem(GUEST_KEY,raw)}catch{/* In-memory fallback for restricted WebViews. */}}

// The API is authoritative for Telegram accounts; guest preferences stay on
// their device. Serialize mutations and apply pending actions optimistically
// so quick Save/Watch taps cannot overwrite each other's server responses.
export function useUserPreferences(){
 const [pr,setPr]=useState(""),[ready,setReady]=useState(false),[syncError,setSyncError]=useState("");
 const committed=useRef(""),displayed=useRef(""),pending=useRef<Pending[]>([]);
 const queue=useRef<Promise<void>>(Promise.resolve());
 const auth=useRef(""),generation=useRef(0),initialized=useRef(false);
 const publish=useCallback(()=>{
  let raw=committed.current;
  for(const a of pending.current)raw=applyActivity(raw,a.id,a.action,a.genres);
  displayed.current=raw;setPr(raw);
 },[]);
 useEffect(()=>{
  const current=++generation.current;
  const initData=window.Telegram?.WebApp?.initData||"";
  auth.current=initData;initialized.current=false;pending.current=[];committed.current="";setSyncError("");
  if(!initData){committed.current=guestPreference();publish();setReady(true);return}
  setReady(false);publish();
  queue.current=request(initData).then(raw=>{
   if(generation.current===current){committed.current=raw;publish()}
  }).catch(()=>{
   if(generation.current===current)setSyncError("Saved preferences could not be loaded.");
  }).finally(()=>{
   if(generation.current===current){initialized.current=true;setReady(true)}
  });
  return()=>{generation.current++};
 },[publish]);
 const record=useCallback((anime:PickAnime,action:Activity,serverPR?:string)=>{
  const entry:Pending={id:anime.anime_id,action,genres:anime.genres||[]};
  const initData=auth.current;
  if(!initData){
   committed.current=applyActivity(committed.current,entry.id,entry.action,entry.genres);
   storeGuest(committed.current);publish();return;
  }
  // The invite endpoint already recorded an authenticated watch. Avoid a
  // second database write, but reconcile after any in-flight save mutations.
  if(typeof serverPR==="string"&&initialized.current&&!pending.current.length){
   committed.current=serverPR;setSyncError("");publish();return;
  }
  const current=generation.current;
  pending.current.push(entry);publish();
  queue.current=queue.current.then(async()=>{
   if(generation.current!==current)return;
   try{
    const raw=await request(initData,typeof serverPR==="string"?undefined:entry);
    if(generation.current===current){committed.current=raw;setSyncError("")}
   }catch{
    if(generation.current===current)setSyncError("Could not sync anime activity. Please try again.");
   }finally{
    if(generation.current===current){pending.current=pending.current.filter(a=>a!==entry);publish()}
   }
  });
 },[publish]);
 const toggle=useCallback((anime:PickAnime)=>record(anime,savedIDs(displayed.current).includes(anime.anime_id)?"unsave":"save"),[record]);
 const hydrateGuestGenres=useCallback((items:PickAnime[])=>{
  if(auth.current)return;
  const byId=new Map(items.map(a=>[a.anime_id,a.genres||[]]));
  const events=preferenceEvents(committed.current);
  if(!events.some(e=>!e.genres.length&&byId.get(e.id)?.length))return;
  committed.current=encodePreference(events.map(e=>e.genres.length?e:{...e,genres:byId.get(e.id)||[]}));
  storeGuest(committed.current);publish();
 },[publish]);
 return {pr,saved:savedIDs(pr),ready,syncError,toggle,record,hydrateGuestGenres};
}
