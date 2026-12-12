"use client";
import {useEffect,useMemo,useState} from "react";
import PosterImage from "@/components/PosterImage";
import "./sections.css";
type Anime={anime_id:string;title:string;year?:number;rating?:number;format?:string};
type Key="ongoing_ids"|"trending_ids"|"new_anime_ids"|"top_pick_ids"|"movie_ids"|"hero_ids";
type Selection=Record<Key,string[]>;
const keys:Key[]=["ongoing_ids","trending_ids","new_anime_ids","top_pick_ids","movie_ids","hero_ids"];
const configs:Record<string,{key:Key;label:string;max:number}>={
 ongoing:{key:"ongoing_ids",label:"Ongoing",max:500},
 popular:{key:"trending_ids",label:"Most Popular",max:500},
 new:{key:"new_anime_ids",label:"New Animes",max:500},
 picks:{key:"top_pick_ids",label:"Top Picks For You",max:500},
 movies:{key:"movie_ids",label:"Anime Movies",max:500},
 hero:{key:"hero_ids",label:"Home Hero",max:10}
};
export function isManageSection(value:string){return Object.hasOwn(configs,value)}
function normalize(value:Partial<Selection>):Selection{return Object.fromEntries(keys.map(key=>[key,Array.isArray(value?.[key])?value[key]:[]])) as Selection}
export default function SectionsManageClient({section}:{section:string}){
 const cfg=configs[section], [token,setToken]=useState(""),[rows,setRows]=useState<Anime[]>([]);
 const [selections,setSelections]=useState<Selection>(()=>normalize({}));
 const [query,setQuery]=useState(""),[onlySelected,setOnlySelected]=useState(false);
 const [message,setMessage]=useState("Checking Telegram owner access…"),[error,setError]=useState(false),[busy,setBusy]=useState(false),[dirty,setDirty]=useState(false);
 useEffect(()=>{const app=window.Telegram?.WebApp;app?.ready();app?.expand();setToken(app?.initData||"");},[]);
 useEffect(()=>{
  if(!token){setError(true);setMessage("Open this manager as an owner from Telegram.");return}
  let active=true;
  (async()=>{try{
   const headers={"X-Telegram-Init-Data":token};
   const [a,b]=await Promise.all([fetch("/api/admin/catalog",{headers,cache:"no-store"}),fetch("/api/catalog-selections",{headers,cache:"no-store"})]);
   if(!a.ok||!b.ok)throw new Error("Owner access or catalogue could not be verified.");
   const catalogue=await a.json(),saved=await b.json();
   if(active){setRows(Array.isArray(catalogue)?catalogue:[]);setSelections(normalize(saved));setMessage("Tap the anime you want to show in this section.");setError(false)}
  }catch(err){if(active){setError(true);setMessage(err instanceof Error?err.message:"Unable to load section")}}})();
  return()=>{active=false};
 },[token]);
 const selected=selections[cfg.key]||[];
 const filtered=useMemo(()=>rows.filter(a=>(!query||a.title.toLowerCase().includes(query.toLowerCase())||a.anime_id.includes(query.toLowerCase()))&&(!onlySelected||selected.includes(a.anime_id))),[rows,query,onlySelected,selected]);
 const toggle=(id:string)=>{
  if(busy)return;
  if(!selected.includes(id)&&selected.length>=cfg.max){setMessage("Maximum "+cfg.max+" anime for this section.");setError(true);return}
  setSelections(prev=>({...prev,[cfg.key]:prev[cfg.key].includes(id)?prev[cfg.key].filter(x=>x!==id):[...prev[cfg.key],id]}));
  setDirty(true);setError(false);
 };
 const all=()=>{setSelections(prev=>{let ids=[...prev[cfg.key]];for(const anime of filtered){if(ids.length>=cfg.max)break;if(!ids.includes(anime.anime_id))ids.push(anime.anime_id)}return {...prev,[cfg.key]:ids}});setDirty(true)};
 const clear=()=>{setSelections(prev=>({...prev,[cfg.key]:[]}));setDirty(true)};
 const save=async()=>{setBusy(true);setError(false);setMessage("Saving section…");try{
  // Send all keys because the existing backend expects them; no other
  // section is edited by this screen.
  const response=await fetch("/api/admin/catalog-selections",{method:"PUT",headers:{"Content-Type":"application/json","X-Telegram-Init-Data":token},body:JSON.stringify(normalize(selections))});
  const data=await response.json().catch(()=>({}));
  if(!response.ok)throw new Error(data.error||"Could not save selection");
  setDirty(false);setMessage(cfg.label+" saved · "+selected.length+" anime selected.");
 }catch(err){setError(true);setMessage(err instanceof Error?err.message:"Save failed")}finally{setBusy(false)}};
 return <main className="sm-page"><header className="sm-header">
  <a className="sm-back" href="/app">‹ Back to Profile</a>
  <div className="sm-title"><small>LEXI ANIME · OWNER STUDIO</small><h1>Manage <em>{cfg.label}</em></h1><p>Select multiple anime from your existing catalogue.</p></div>
  <strong className="sm-count">{selected.length} Selected</strong>
 </header><section className="sm-panel">
  <div className="sm-toolbar"><div><h2>{cfg.label} Selection</h2><p>Selected titles have the same orange border as the main UI.</p></div><div className="sm-controls"><button type="button" className={onlySelected?"on":""} onClick={()=>setOnlySelected(!onlySelected)}>{onlySelected?"Show All":"Selected Only"}</button><button type="button" onClick={all} disabled={busy}>Select Visible</button><button type="button" onClick={clear} disabled={busy||!selected.length}>Clear</button></div></div>
  <input className="sm-search" aria-label="Search anime" placeholder="Search catalogue by anime name…" value={query} onChange={e=>setQuery(e.target.value)}/>
  <p className={"sm-message"+(error?" error":"")} role="status">{message}</p>
  <div className="sm-grid">{filtered.map(anime=>{const active=selected.includes(anime.anime_id);return <button className={"sm-item"+(active?" selected":"")} type="button" aria-pressed={active} key={anime.anime_id} disabled={busy} onClick={()=>toggle(anime.anime_id)}>
   <PosterImage animeId={anime.anime_id} alt="" loading="lazy"/><span className="sm-copy"><b>{anime.title}</b><small>{[anime.year,anime.format,anime.rating?"★ "+anime.rating:""].filter(Boolean).join(" · ")}</small></span><span className="sm-check">{active?"✓":"+"}</span>
  </button>})}</div>
  {rows.length===0||filtered.length===0?<p className="sm-empty">{rows.length?"No anime match this filter.":"No anime loaded yet."}</p>:null}
  <footer className="sm-footer"><span>{selected.length} selected {dirty?"· Unsaved changes":"· Saved"}</span><button className="sm-submit" disabled={!token||busy||!dirty} onClick={()=>void save()}>{busy?"Saving…":"Set "+cfg.label+" ✓"}</button></footer>
 </section></main>;
}
