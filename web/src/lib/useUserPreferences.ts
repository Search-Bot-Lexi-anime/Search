"use client";
import {useCallback,useEffect,useRef,useState} from "react";
import {savedIDs,type Activity,type PickAnime} from "./personalPicks";
import {createDevicePreferenceCache,preferenceCacheIdentity} from "./preferenceCache";

export function useUserPreferences(){
 const [pr,setPr]=useState(""),[ready,setReady]=useState(false),[syncError,setSyncError]=useState("");
 const cache=useRef<ReturnType<typeof createDevicePreferenceCache>|null>(null);
 const catalogue=useRef<PickAnime[]>([]);
 useEffect(()=>{
  const tg=window.Telegram?.WebApp,initData=tg?.initData||"";
  const {key,legacyKey,uid}=preferenceCacheIdentity(initData,tg?.initDataUnsafe?.user?.id);
  let storage:Storage|null=null;
  try{storage=window.localStorage}catch{}
  const device=createDevicePreferenceCache(storage,key,legacyKey,(raw,persisted)=>{
   setPr(raw);
   setSyncError(persisted?"":"Device storage is unavailable. Preferences may not survive a reload.");
  });
  cache.current=device;
  setPr(device.raw);setReady(true);
  // Only devices without this user's local PR make a one-time, read-only
  // legacy import. It never delays the global catalogue loading screen.
  const controller=new AbortController();
  let timeout:number|undefined;
  const loadLegacy=uid?async()=>{
   timeout=window.setTimeout(()=>controller.abort(),6000);
   const response=await fetch("/api/saved",{
    cache:"no-store",signal:controller.signal,
    headers:{"Accept":"application/json","X-Telegram-Init-Data":initData}
   });
   if(!response.ok)throw new Error("Legacy preferences unavailable");
   const result=await response.json();
   return typeof result.PR==="string"?result.PR:"";
  }:undefined;
  let live=true;
  void device.initialize(loadLegacy).finally(()=>{
   if(timeout!==undefined)window.clearTimeout(timeout);
   if(live)device.hydrate(catalogue.current);
  });
  const sync=(event:StorageEvent)=>{if(event.key===key||event.key===null)device.sync()};
  window.addEventListener("storage",sync);
  return()=>{
   live=false;device.close();controller.abort();
   if(timeout!==undefined)window.clearTimeout(timeout);
   window.removeEventListener("storage",sync);
   if(cache.current===device)cache.current=null;
  };
 },[]);
 const record=useCallback((anime:PickAnime,action:Activity)=>cache.current?.record(anime,action),[]);
 const toggle=useCallback((anime:PickAnime)=>cache.current?.toggle(anime),[]);
 const hydrateGuestGenres=useCallback((items:PickAnime[])=>{
  catalogue.current=items;
  cache.current?.hydrate(items);
 },[]);
 return {pr,saved:savedIDs(pr),ready,syncError,toggle,record,hydrateGuestGenres};
}
