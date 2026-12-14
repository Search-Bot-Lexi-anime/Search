"use client";
import {useCallback,useEffect,useLayoutEffect,useMemo,useRef,useState} from "react";
import WatchLinkModal, {type WatchTarget} from "@/components/WatchLinkModal";
import "./mini.css";
import PosterImage from "@/components/PosterImage";
import { repositoryBannerSrc } from "@/lib/bannerRepository";
import { repositoryPosterSrc } from "@/lib/posterRepository";
import LexiHeader from "@/components/LexiHeader";
import { cleanSynopsis } from "@/lib/cleanSynopsis";
import { collectAllPages } from "@/lib/catalog";
import { personalizedPicks, preferenceScores } from "@/lib/personalPicks";
type Season={season_no:number;label?:string};
type Anime={anime_id:string;title:string;alt_titles?:string[];poster_url?:string;banner_url?:string;mobile_banner_url?:string;synopsis?:string;year?:number;status?:string;format?:string;rating?:number;categories?:string[];genres?:string[];seasons?:Season[];audio?:string;trailer_url?:string;details?:{label:string;value:string}[];gallery?:{url?:string;label?:string}[];studio?:string};
type Sections={hero_ids?:string[];trending_ids?:string[];ongoing_ids?:string[];top_pick_ids?:string[];new_anime_ids?:string[];movie_ids?:string[]};
type SearchResult={results:Anime[]};
const API="";
const headers=()=>({"Accept":"application/json","Content-Type":"application/json","X-Telegram-Init-Data":typeof window!=="undefined"?(window.Telegram?.WebApp?.initData||""):""});
async function catalogPage(page:number){const r=await fetch(API+"/api/animes?page="+page+"&limit=100",{cache:"no-store",headers:headers()});const data=await r.json();if(!r.ok)throw new Error(data.error||"Catalogue request failed");return {rows:Array.isArray(data)?data as Anime[]:[],hasMore:r.headers.get("X-Has-More")==="true"};}
async function api<T>(path:string,init:RequestInit={}):Promise<T>{const r=await fetch(API+path,{...init,cache:"no-store",headers:{...headers(),...(init.headers||{})}});const data=await r.json().catch(()=>({}));if(!r.ok)throw new Error(data.error||"Request failed ("+r.status+")");return data as T}
export default function MiniAppClient(){
 const [items,setItems]=useState<Anime[]>([]),[searchResults,setSearchResults]=useState<Anime[]>([]),[sections,setSections]=useState<Sections>({}),[query,setQuery]=useState(""),[category,setCategory]=useState("all"),[tab,setTab]=useState("home"),[sectionKey,setSectionKey]=useState("all"),[drawer,setDrawer]=useState(false),[featureIndex,setFeatureIndex]=useState(0),[heroSlideDirection,setHeroSlideDirection]=useState<"next"|"previous">("next"),[selected,setSelected]=useState<Anime|null>(null),[saved,setSaved]=useState<string[]>([]),[pr,setPr]=useState(""),[drawerGuard,setDrawerGuard]=useState(false),[loading,setLoading]=useState(true),[cloudReady,setCloudReady]=useState(false),[busy,setBusy]=useState(false),[error,setError]=useState(""),[watchError,setWatchError]=useState(""),[isOwner,setIsOwner]=useState(false),[watchTarget,setWatchTarget]=useState<WatchTarget|null>(null);
 const abort=useRef<AbortController|null>(null);
 const drawerGuardTimer=useRef<number|null>(null);
 const lastSyncedSaved=useRef<string>("");
 const detailScrollRef=useRef<HTMLDivElement|null>(null);
 const detailIsOpen=Boolean(selected);
 useLayoutEffect(()=>{
  if(!detailIsOpen)return;
  const oldHtmlOverflow=document.documentElement.style.overflow;
  const oldBodyOverflow=document.body.style.overflow;
  const previousX=window.scrollX,previousY=window.scrollY;
  document.documentElement.style.overflow="hidden";
  document.body.style.overflow="hidden";
  window.scrollTo({top:0,left:0,behavior:"instant"});
  if(detailScrollRef.current)detailScrollRef.current.scrollTop=0;
  return()=>{
   document.documentElement.style.overflow=oldHtmlOverflow;
   document.body.style.overflow=oldBodyOverflow;
   window.requestAnimationFrame(()=>window.scrollTo({top:previousY,left:previousX,behavior:"instant"}));
  };
 },[detailIsOpen]);
 useLayoutEffect(()=>{
  if(!selected)return;
  if(detailScrollRef.current)detailScrollRef.current.scrollTop=0;
 },[selected?.anime_id]);

 useEffect(()=>{const initData=window.Telegram?.WebApp?.initData;if(!initData){setIsOwner(false);return}let active=true;void api<{is_owner:boolean}>("/api/admin/access").then(r=>{if(active)setIsOwner(r.is_owner===true)}).catch(()=>{if(active)setIsOwner(false)});return()=>{active=false}},[]);
 useEffect(()=>{
  if(!drawer&&!drawerGuard)return;
  const body=document.body,root=document.documentElement;
  const scrollPosition=window.scrollY;
  const previous={bodyPosition:body.style.position,bodyTop:body.style.top,bodyWidth:body.style.width,bodyOverflow:body.style.overflow,rootOverflow:root.style.overflow};
  root.style.overflow="hidden";body.style.overflow="hidden";body.style.position="fixed";body.style.top="-"+scrollPosition+"px";body.style.width="100%";
  return()=>{
   root.style.overflow=previous.rootOverflow;body.style.overflow=previous.bodyOverflow;body.style.position=previous.bodyPosition;body.style.top=previous.bodyTop;body.style.width=previous.bodyWidth;
   window.scrollTo({top:scrollPosition,left:0,behavior:"instant"});
  };
 },[drawer,drawerGuard]);
 useEffect(()=>()=>{if(drawerGuardTimer.current!==null)window.clearTimeout(drawerGuardTimer.current)},[]);
 const dismissDrawer=()=>{setDrawer(false);setDrawerGuard(true);if(drawerGuardTimer.current!==null)window.clearTimeout(drawerGuardTimer.current);drawerGuardTimer.current=window.setTimeout(()=>setDrawerGuard(false),400)};
 const heroTouchStart=useRef<{x:number;y:number}|null>(null);
 const heroSwipeRef=useRef(false);
 useEffect(()=>{let local:string[]=[];for(const key of ["lexi-anime:saved","lexi_saved_"+(window.Telegram?.WebApp?.initDataUnsafe?.user?.id||"browser")]){try{const v=JSON.parse(localStorage.getItem(key)||"[]");if(Array.isArray(v))local=Array.from(new Set([...local,...v.filter((x):x is string=>typeof x==="string")]))}catch{}}setSaved(local.slice(-10));const initData=window.Telegram?.WebApp?.initData||"";if(!initData){setCloudReady(true);return}let active=true;void api<{anime_ids:string[];PR?:string}>("/api/saved").then(remote=>{if(!active)return;setPr(typeof remote.PR==="string"?remote.PR:"");const remoteIDs=Array.isArray(remote.anime_ids)?remote.anime_ids:[];lastSyncedSaved.current=JSON.stringify(remoteIDs);const merged=Array.from(new Set([...remoteIDs,...local])).slice(-10);setSaved(merged)}).catch(()=>{}).finally(()=>{if(active)setCloudReady(true)});return()=>{active=false}},[]);
 useEffect(()=>{localStorage.setItem("lexi-anime:saved",JSON.stringify(saved.slice(-10)));const legacy="lexi_saved_"+(window.Telegram?.WebApp?.initDataUnsafe?.user?.id||"browser");localStorage.setItem(legacy,JSON.stringify(saved.slice(-10)))},[saved]);
 useEffect(()=>{if(!cloudReady||!window.Telegram?.WebApp?.initData)return;const ids=saved.slice(-10);const json=JSON.stringify(ids);if(json===lastSyncedSaved.current)return;lastSyncedSaved.current=json;void api<{PR:string;anime_ids:string[]}>("/api/saved",{method:"PUT",body:JSON.stringify({anime_ids:ids})}).then(result=>{if(result.PR)setPr(result.PR);lastSyncedSaved.current=JSON.stringify(result.anime_ids||ids)}).catch(()=>{lastSyncedSaved.current=""})},[saved,cloudReady]);
 useEffect(()=>{if("serviceWorker" in navigator)void navigator.serviceWorker.register("/poster-sw.js").catch(()=>{})},[]);
 useEffect(()=>{const tg=window.Telegram?.WebApp;tg?.ready();tg?.expand();const back=()=>{if(selected){setSelected(null);setWatchError("")}else setTab("home")};tg?.BackButton?.onClick(back);if(selected)tg?.BackButton?.show();else tg?.BackButton?.hide();return()=>{tg?.BackButton?.offClick?.(back);tg?.BackButton?.hide()}},[selected]);
 const load=useCallback(async()=>{setLoading(true);setError("");try{const [allAnime,selections]=await Promise.all([collectAllPages(catalogPage),api<Sections>("/api/catalog-selections")]);setItems(allAnime);setSections(selections||{})}catch(e){setError(e instanceof Error?e.message:"Catalogue could not be loaded")}finally{setLoading(false)}},[]);
 useEffect(()=>{void load()},[load]);
 useEffect(()=>{const q=query.trim();if(q.length<2){abort.current?.abort();setBusy(false);setSearchResults([]);return}const controller=new AbortController();abort.current?.abort();abort.current=controller;const timer=window.setTimeout(async()=>{setBusy(true);try{const result=await api<SearchResult>("/api/search?q="+encodeURIComponent(q)+"&limit=40&category="+encodeURIComponent(category),{signal:controller.signal});setSearchResults(result.results||[])}catch(e){if(!controller.signal.aborted)setError(e instanceof Error?e.message:"Search failed")}finally{if(!controller.signal.aborted)setBusy(false)}},250);return()=>{window.clearTimeout(timer);controller.abort()}},[query,category]);
 const featuredAnimes=useMemo(()=>{const list=(sections.hero_ids||[]).map(id=>items.find(a=>a.anime_id===id)).filter((a):a is Anime=>Boolean(a));return list.length?list:items.slice(0,10)},[items,sections.hero_ids]);
 const heroAnime=featuredAnimes.length?featuredAnimes[((featureIndex%featuredAnimes.length)+featuredAnimes.length)%featuredAnimes.length]:undefined;
 const heroPosterSrc=heroAnime?repositoryPosterSrc(heroAnime.anime_id):undefined;
 const heroBannerSrc=heroAnime?repositoryBannerSrc(heroAnime.anime_id):undefined;
 const selectedBannerSrc=selected?(repositoryBannerSrc(selected.anime_id)||selected.banner_url||selected.mobile_banner_url):undefined;
 const showFeature=useCallback((nextIndex:number,direction:"next"|"previous"="next")=>{
  const count=featuredAnimes.length;
  if(count<2)return;
  const normalized=((nextIndex%count)+count)%count;
  // Set direction before changing the index so the incoming slide enters from the swipe side.
  setHeroSlideDirection(direction);
  setFeatureIndex(normalized);
 },[featuredAnimes.length]);
 const swipeFeature=(step:number)=>{showFeature(featureIndex+step,step>0?"next":"previous")};
 useEffect(()=>{
  const count=featuredAnimes.length;
  if(count<2||selected||tab!=="home")return;
  // Warm both responsive hero assets in the background for near-instant swipes.
  for(const offset of [1,2]){
   const anime=featuredAnimes[(featureIndex+offset)%count];
   if(!anime)continue;
   for(const src of [repositoryPosterSrc(anime.anime_id),repositoryBannerSrc(anime.anime_id)]){
    if(!src)continue;
    const image=new Image();
    image.decoding="async";
    image.src=src;
    if(typeof image.decode==="function")void image.decode().catch(()=>{});
   }
  }
 },[featuredAnimes,featureIndex,selected,tab]);
 useEffect(()=>{const count=featuredAnimes.length;if(count<2||selected||tab!=="home")return;const timer=window.setInterval(()=>{void showFeature(featureIndex+1)},10000);return()=>window.clearInterval(timer)},[featuredAnimes.length,selected,tab,featureIndex,showFeature]);
 const shown=useMemo(()=>{let a=query.trim().length>=2?searchResults:items;if(category!=="all"&&query.trim().length<2)a=a.filter(x=>(x.categories||[]).includes(category)||(category==="ongoing"&&x.status==="RELEASING"));if(tab==="saved")a=a.filter(x=>saved.includes(x.anime_id));return a},[items,searchResults,query,category,tab,saved]);
 const byId=useMemo(()=>new Map(items.map(x=>[x.anime_id,x])),[items]);
 const recommendations=useMemo(()=>{if(!selected)return [];const genres=new Set((selected.genres||[]).map(g=>g.toLowerCase()));const cats=new Set((selected.categories||[]).map(g=>g.toLowerCase()));return items.filter(a=>a.anime_id!==selected.anime_id).map(a=>({a,score:(a.genres||[]).filter(g=>genres.has(g.toLowerCase())).length*3+(a.categories||[]).filter(g=>cats.has(g.toLowerCase())).length*2+(a.format===selected.format?1:0)})).filter(x=>x.score>0).sort((a,b)=>b.score-a.score||(b.a.rating||0)-(a.a.rating||0)).slice(0,12).map(x=>x.a)},[items,selected]);
 const toggle=(id:string)=>setSaved(a=>a.includes(id)?a.filter(x=>x!==id):a.concat(id).slice(-10));
 const watch=(a:Anime,n:number)=>{setWatchError("");setWatchTarget({animeId:a.anime_id,title:a.title,seasonNo:n})};
 const recordWatch=(id:string)=>{if(!window.Telegram?.WebApp?.initData)return;void api<{PR:string}>("/api/activity",{method:"POST",body:JSON.stringify({anime_id:id,action:"watch"})}).then(result=>{if(result.PR)setPr(result.PR)}).catch(()=>{})};
 const topPicks=useMemo(()=>personalizedPicks(items,preferenceScores(pr),saved,sections.top_pick_ids||[]),[items,pr,saved,sections.top_pick_ids]);
 const sectionDefs=[
  {key:"ongoing",title:"Ongoing",ids:sections.ongoing_ids},
  {key:"popular",title:"Most Popular",ids:sections.trending_ids},
  {key:"new",title:"New Animes",ids:sections.new_anime_ids},
  {key:"picks",title:"Top Picks For You"},
  {key:"movies",title:"Anime Movies",ids:sections.movie_ids},
  {key:"action",title:"Action",category:"action"},
  {key:"isekai",title:"Isekai",category:"isekai"},
  {key:"romance",title:"Romance",category:"romance"},
  {key:"fantasy",title:"Fantasy",category:"fantasy"},
  {key:"sports",title:"Sports",category:"sports"},
  {key:"all",title:"All Anime"}
 ];
 const getSectionItems=(key:string):Anime[]=>{
  const spec=sectionDefs.find(s=>s.key===key);
  if(!spec)return [];
  if(key==="picks")return topPicks;
  if(spec.ids){
   const list=spec.ids.map(id=>byId.get(id)).filter((x):x is Anime=>Boolean(x));
   if(list.length)return list;
  }
  if(spec.category)return items.filter(a=>(a.categories||[]).some(c=>c.toLowerCase()===spec.category));
  if(key==="ongoing")return items.filter(a=>a.status==="RELEASING"||(a.categories||[]).includes("ongoing"));
  if(key==="movies")return items.filter(a=>String(a.format||"").toLowerCase()==="movie");
  if(key==="popular")return items.filter(a=>a.rating!=null).sort((a,b)=>(b.rating||0)-(a.rating||0));
  if(key==="new")return [...items].sort((a,b)=>(b.year||0)-(a.year||0));
  return items;
 };
 const openSection=(key:string)=>{setSectionKey(key);setTab("section");setQuery("");setCategory("all");setDrawer(false);setSelected(null);window.scrollTo({top:0,left:0,behavior:"instant"})};
 const collection=(title:string,key:string)=>{const a=getSectionItems(key).slice(0,key==="picks"?25:12);if(!a.length)return null;return <section className="mini-section lx-row" key={key}><div className="mini-head"><h2>{title}</h2><button onClick={()=>openSection(key)}>See All <span aria-hidden="true">›</span></button></div><div className="mini-row lx-track">{a.map(x=><Card key={x.anime_id} anime={x} open={setSelected}/>)}</div></section>};
 const navigate=(to:string)=>{setTab(to);setQuery("");setCategory("all");setDrawer(false);setSelected(null);window.scrollTo({top:0,behavior:"instant"})};
 const profile=typeof window!=="undefined"?window.Telegram?.WebApp?.initDataUnsafe?.user:undefined;
 useEffect(()=>{const view=new URLSearchParams(window.location.search).get("view");if(view&&["home","catalog","saved","profile","search"].includes(view))setTab(view)},[]);
 const searchOpen=tab==="search"; const setSearchOpen=(open:boolean)=>navigate(open?"search":"home");
 return <main className={"mini-shell lexi-classic"+(loading?" lx-loading":"")}>
 {!selected&&tab!=="saved"&&tab!=="search"&&tab!=="profile"&&<LexiHeader onMenu={()=>setDrawer(true)} onHome={()=>navigate("home")} onSearch={()=>navigate("search")}/>}
 {drawerGuard&&!drawer&&<div className="lx-drawer-guard" aria-hidden="true" onClick={e=>{e.preventDefault();e.stopPropagation()}} onWheel={e=>{e.preventDefault();e.stopPropagation()}} onTouchMove={e=>{e.preventDefault();e.stopPropagation()}}/>}
 {drawer&&<div className="lx-drawer-shade" onClick={e=>{e.preventDefault();e.stopPropagation();if(e.target===e.currentTarget)dismissDrawer()}} onPointerDown={e=>{if(e.target===e.currentTarget){e.preventDefault();e.stopPropagation()}}} onPointerUp={e=>{if(e.target===e.currentTarget){e.preventDefault();e.stopPropagation()}}} onTouchStart={e=>{if(e.target===e.currentTarget){e.stopPropagation()}}} onTouchEnd={e=>{if(e.target===e.currentTarget){e.preventDefault();e.stopPropagation();dismissDrawer()}}} onTouchMove={e=>{if(e.target===e.currentTarget){e.preventDefault();e.stopPropagation();dismissDrawer()}}} onWheel={e=>{if(e.target===e.currentTarget){e.preventDefault();e.stopPropagation();dismissDrawer()}}}>
  <aside className="lx-drawer" onClick={e=>e.stopPropagation()} role="dialog" aria-modal="true" aria-label="Browse categories">
   <div className="lx-drawer-heading"><b>LEXI <span>ANIME</span></b><button onClick={()=>setDrawer(false)} aria-label="Close navigation">×</button></div>
   {[
    ["home","⌂","Home"],["catalog","▦","All Anime"],["ongoing","◷","Ongoing"],["movie","▣","Anime Movies"],
    ["action","✦","Action"],["romance","♡","Romance"],["comedy","✧","Comedy"],
    ["adventure","◇","Adventure"],["saved","▤","Saved"]
   ].map(([id,icon,name])=><button className="lx-drawer-link" key={id} onClick={()=>{navigate(["home","catalog","saved"].includes(id)?id:"catalog");if(!["home","catalog","saved"].includes(id))setCategory(id)}}><span className="lx-drawer-icon" aria-hidden="true">{icon}</span><span className="lx-drawer-text">{name}</span><span className="lx-drawer-arrow" aria-hidden="true">›</span></button>)}
  </aside>
 </div>}
 {searchOpen&&!selected&&<div id="lxSearchPage" className="lx-search-page"><div className="lx-search"><button type="button" id="lxSearchBack" aria-label="Back" onClick={()=>setSearchOpen(false)}><svg viewBox="0 0 24 24" width="21" height="21" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d="M15 18l-6-6 6-6"/><path d="M9 12h11"/></svg></button><input id="lxSearchInput" aria-label="Search anime" autoFocus value={query} onChange={e=>setQuery(e.target.value)} placeholder="Search" autoComplete="off"/><button type="button" id="lxSearchClear" aria-label="Clear search" hidden={!query} onClick={()=>setQuery("")}><svg viewBox="0 0 24 24" width="19" height="19" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" aria-hidden="true"><path d="M18 6 6 18M6 6l12 12"/></svg></button></div>{(busy||query.trim().length>=2)&&<p className="lx-search-hint">{busy?"Searching anime…":shown.length+" results"}</p>}<div className="mini-grid lx-search-grid">{query.trim().length>=2&&shown.map(x=><Card key={x.anime_id} anime={x} open={setSelected}/>)}</div>{query.trim().length>=2&&!shown.length&&!busy&&<div className="mini-empty">No anime found. Try another keyword.</div>}</div>}
 {tab!=="search"&&<>
  {error&&<div className="mini-error">{error}<button onClick={()=>void load()}>Retry</button></div>}
 {tab==="home"&&<>{watchError&&!selected&&<p className="lx-home-watch-error" role="alert">{watchError}</p>}<section className="lx-featured" aria-label="Featured trending anime" onClick={e=>{if(heroSwipeRef.current){heroSwipeRef.current=false;return}if(e.target instanceof Element&&e.target.closest("button,a"))return;if(heroAnime)setSelected(heroAnime)}} onTouchStart={e=>{heroSwipeRef.current=false;const t=e.touches[0];heroTouchStart.current={x:t.clientX,y:t.clientY}}} onTouchEnd={e=>{const start=heroTouchStart.current;heroTouchStart.current=null;if(!start)return;const t=e.changedTouches[0],dx=t.clientX-start.x,dy=t.clientY-start.y,moved=Math.abs(dx)>12||Math.abs(dy)>12;if(moved){heroSwipeRef.current=true;window.setTimeout(()=>{heroSwipeRef.current=false},500)}if(Math.abs(dx)>45&&Math.abs(dx)>Math.abs(dy)*1.25)swipeFeature(dx<0?1:-1)}}>{heroAnime&&<><picture className="lx-featured-art"><source media="(orientation: landscape)" srcSet={heroBannerSrc||heroPosterSrc||undefined}/><img key={heroAnime.anime_id} className={"lx-hero-slide-image lx-hero-slide-"+heroSlideDirection} src={heroPosterSrc||undefined} alt="" draggable={false} decoding="async" fetchPriority="high"/></picture><div className="lx-featured-shade"/><div className={"lx-featured-content lx-hero-slide-content lx-hero-slide-"+heroSlideDirection} key={heroAnime.anime_id}><h1>{heroAnime.title}</h1><p className="lx-featured-genre">{(heroAnime.genres||[]).slice(0,3).join("  •  ")}{heroAnime.rating?"  •  ★ "+heroAnime.rating:""}</p><p className="lx-featured-desc">{heroAnime.synopsis||"Watch your favourite Hindi Dub anime on Lexi Anime."}</p><div className="lx-featured-actions"><button className="lx-watch" disabled={busy} onClick={()=>watch(heroAnime,heroAnime.seasons?.[0]?.season_no??1)}>▷ <span>{busy?"Creating link…":"Start Watching"}</span></button><button className="lx-favorite" onClick={()=>toggle(heroAnime.anime_id)} aria-label="Save featured anime"><BookmarkIcon filled={saved.includes(heroAnime.anime_id)}/></button></div><div className="lx-featured-progress" role="group" aria-label="Featured anime slides">{featuredAnimes.map((a,i)=><button key={a.anime_id} className={i===featureIndex%featuredAnimes.length?"active":""} aria-label={"Featured "+(i+1)} aria-current={i===featureIndex%featuredAnimes.length?"true":undefined} onClick={()=>{void showFeature(i,i>=featureIndex?"next":"previous")}}/>)}</div></div></>}</section><div className="lx-home-rows">{sectionDefs.map(section=>collection(section.title,section.key))}</div></>}
  {tab==="section"&&<section className="mini-catalog lx-section-catalog" aria-label={sectionDefs.find(s=>s.key===sectionKey)?.title||"Anime collection"}>
  <div className="mini-head lx-section-title"><div><h1>{sectionDefs.find(s=>s.key===sectionKey)?.title||"Anime Collection"}</h1><p>{getSectionItems(sectionKey).length} anime available</p></div>
  <button className="lx-section-back" type="button" onClick={()=>navigate("home")}>← Home</button></div>
  <div className="mini-grid">{getSectionItems(sectionKey).map(a=><Card key={a.anime_id} anime={a} open={setSelected}/>)}</div>
  {!getSectionItems(sectionKey).length&&!loading&&<div className="mini-empty">No anime available in this collection yet.</div>}
 </section>}
 {(tab==="catalog"||tab==="saved")&&<section className={"mini-catalog"+(tab==="saved"?" lx-saved-catalog":"")}><div className="mini-head"><div><h1>{tab==="saved"?"Saved":"Browse"}</h1><p>{busy?"Searching…":tab==="saved"?shown.length+" saved anime":shown.length+" anime available"}</p></div></div><div className="mini-filters">{["all","ongoing","movie","action","romance","comedy","adventure"].map(x=><button key={x} className={category===x?"active":""} onClick={()=>setCategory(x)}>{x==="all"?"All":x[0].toUpperCase()+x.slice(1)}</button>)}</div><div className="mini-grid">{shown.map(x=><Card key={x.anime_id} anime={x} open={setSelected}/>)}</div>{!shown.length&&!loading&&<div className="mini-empty">{tab==="saved"?"No saved anime yet. Open a title and tap Save.":"No anime matched this search or filter."}</div>}</section>}
 {tab==="profile"&&<section id="lxProfilePage" className="lx-profile lx-page">
 <div className="lx-profile-row">
  <img id="lxProfilePhoto" className="lx-profilepic" src={profile?.photo_url||"data:image/svg+xml,"+encodeURIComponent('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><rect width="100" height="100" fill="#282832"/><circle cx="50" cy="37" r="19" fill="#999"/><path d="M15 100c3-25 17-37 35-37s32 12 35 37" fill="#999"/></svg>')} alt="Profile"/>
  <div><h2 id="lxProfileName">{[profile?.first_name,profile?.last_name].filter(Boolean).join(" ")||"Guest User"}</h2><p id="lxProfileUsername">{profile?.username?"@"+profile.username:"Web profile"}</p></div>
 </div>
 <div className="lx-panel lx-profile-panel"><h3>Account</h3><p id="lxProfileId">{profile?.id?"Telegram account · "+profile.id:"Browser profile"}</p></div>
 {isOwner&&<section id="lxOwnerManagePanel" className="lx-panel lx-owner-panel"><h3>Catalogue Management</h3><div className="lx-owner-actions">
  {[["ongoing","Manage Ongoing"],["popular","Manage Most Popular"],["new","Manage New Animes"],["picks","Manage Top Picks For You"],["movies","Manage Anime Movies"],["hero","Manage Home Hero"],["animes","Manage Catalogues"]].map(([section,label])=><a key={section} href={"/manage?section="+section}>{label}<span aria-hidden="true">›</span></a>)}
 </div></section>}
 </section>}
 {loading&&<div className="lx-catalog-loader" role="status" aria-live="polite"><div className="lx-loader-symbol"><span/><span/><span/></div><b>LEXI <em>ANIME</em></b><div className="lx-loader-track"><span/></div></div>}</>}
 <nav className="lx-bottom" aria-label="Main navigation" hidden={searchOpen}>{[["home","Home"],["catalog","Browse"],["saved","Saved"],["profile","Profile"]].map(([id,label])=><button key={id} className={(tab===id||(tab==="section"&&id==="catalog"))?"active":""} onClick={()=>navigate(id)}><TabIcon name={id}/>{label}</button>)}</nav>
 {selected&&<div key={selected.anime_id} ref={detailScrollRef} className="mini-overlay lx-detail-page" role="dialog" aria-modal="true" aria-label={selected.title}>
  <article className="mini-detail lx-anime-detail">
   <div className="lx-detail-hero">{selectedBannerSrc&&<picture className="lx-detail-backdrop"><img className="lx-detail-backdrop-fill" src={selectedBannerSrc} alt="" draggable={false} aria-hidden="true"/><img className="lx-detail-backdrop-main" src={selectedBannerSrc} alt="" draggable={false}/></picture>}<div className="lx-detail-fade"/><div className="mini-detail-main"><PosterImage className="mini-poster" animeId={selected.anime_id} alt={selected.title}/><div className="lx-detail-meta"><div className="lx-detail-badges"><span>OFFICIAL HINDI DUB</span><span>{selected.status||"AVAILABLE"}</span>{selected.studio&&<span>{selected.studio}</span>}</div><h2>{selected.title}</h2><p className="lx-detail-facts">{selected.rating?"★ "+Number(selected.rating).toFixed(1)+"  •  ":""}{selected.year||""}  •  {selected.format||"Anime"}</p><div className="mini-tags">{(selected.genres||[]).slice(0,5).map(x=><span key={x}>{x}</span>)}</div></div></div></div>
   {watchError&&<p className="mini-error">{watchError}</p>}
   <div className="lx-detail-body"><section><h3>Storyline</h3><p className="mini-synopsis">{cleanSynopsis(selected.synopsis)||"Synopsis coming soon."}</p></section>{(selected.gallery||[]).length>0&&<section><h3>Gallery</h3><div className="lx-detail-gallery">{selected.gallery?.filter(x=>x.url).map((x,i)=><span className="lx-gallery-static" key={i}><img src={x.url} alt={x.label||selected.title+" artwork "+(i+1)} loading="lazy" draggable={false}/></span>)}</div></section>}{selected.trailer_url&&<section><h3>Trailer</h3><a className="mini-trailer" href={selected.trailer_url} target="_blank" rel="noopener noreferrer">▶ Watch trailer ↗</a></section>}{(selected.details||[]).length>0&&<section><h3>More Details</h3>{selected.details?.map((d,i)=><p className="mini-detail-row" key={i}><b>{d.label}</b>{d.value}</p>)}</section>}{recommendations.length>0&&<section className="lx-more-like"><h3>More Like This</h3><div className="mini-row lx-track">{recommendations.map(a=><Card key={a.anime_id} anime={a} open={setSelected}/>)}</div></section>}</div>
  </article>
  <div className="lx-fixed-detail-actions" role="group" aria-label={"Actions for "+selected.title}><button disabled={busy} className="lx-fixed-start" onClick={()=>void watch(selected,selected.seasons?.[0]?.season_no??1)}>▷ {busy?"Creating link…":"Start Watching"}</button><button className={"lx-fixed-save"+(saved.includes(selected.anime_id)?" is-saved":"")} onClick={()=>toggle(selected.anime_id)} aria-label={saved.includes(selected.anime_id)?"Remove saved anime":"Save anime"}><BookmarkIcon filled={saved.includes(selected.anime_id)}/></button></div>
 </div>}
 <WatchLinkModal target={watchTarget} onReady={recordWatch} onClose={()=>setWatchTarget(null)}/></main>
}
function Card({anime,open}:{anime:Anime;open:(x:Anime)=>void}){return <button className="mini-card" onClick={()=>open(anime)}><span className="mini-card-image"><PosterImage animeId={anime.anime_id} alt="" loading="lazy"/>{anime.rating?<i>★ {anime.rating}</i>:null}</span><b>{anime.title}</b><small>Hindi Dub</small></button>}

function BookmarkIcon({filled=false}:{filled?:boolean}){return <svg aria-hidden="true" viewBox="0 0 24 24" width="23" height="23" fill={filled?"currentColor":"none"} stroke="currentColor" strokeWidth="1.9" strokeLinejoin="round"><path d="M6 3h12v18l-6-4-6 4z"/></svg>}
function TabIcon({name}:{name:string}){return <svg aria-hidden="true" viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinejoin="round" strokeLinecap="round">{name==="home"?<path d="m3 10 9-7 9 7v10a1 1 0 0 1-1 1h-5v-7H9v7H4a1 1 0 0 1-1-1z"/>:name==="catalog"?<><rect x="3" y="3" width="7" height="7" rx="1"/><rect x="14" y="3" width="7" height="7" rx="1"/><rect x="3" y="14" width="7" height="7" rx="1"/><rect x="14" y="14" width="7" height="7" rx="1"/></>:name==="saved"?<path d="M6 3h12v18l-6-4-6 4z"/>:<><circle cx="12" cy="8" r="4"/><path d="M4 21a8 8 0 0 1 16 0"/></>}</svg>}
