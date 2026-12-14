"use client";
import {createContext,useContext,useEffect,useState} from "react";
import {readHomeCache,type AssetRevisions,HOME_CACHE_KEY,versionedAssetURL} from "./homeCache";
export const AssetRevisionContext=createContext<AssetRevisions|null>(null);
export function useAssetRevisions():AssetRevisions{
 const provided=useContext(AssetRevisionContext);
 const [cached,setCached]=useState<AssetRevisions>({});
 useEffect(()=>{
  if(provided!==null)return;
  const read=()=>{try{setCached(readHomeCache(window.localStorage)?.assets||{})}catch{}};
  read();const sync=(event:StorageEvent)=>{if(event.key===HOME_CACHE_KEY||event.key===null)read()};
  window.addEventListener("storage",sync);return()=>window.removeEventListener("storage",sync);
 },[provided]);
 return provided??cached;
}
export function useVersionedAsset(url:string|null|undefined){return versionedAssetURL(url,useAssetRevisions())}
