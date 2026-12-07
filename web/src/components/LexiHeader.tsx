"use client";
import {useEffect,useState} from "react";
type Props={onMenu?:()=>void;onHome?:()=>void;onSearch?:()=>void};
export default function LexiHeader({onMenu,onHome,onSearch}:Props){
 const [menu,setMenu]=useState(false);
 useEffect(()=>{
  if(!menu)return;
  const root=document.documentElement,body=document.body,y=window.scrollY;
  const restore={html:root.style.overflow,body:body.style.overflow,position:body.style.position,top:body.style.top,width:body.style.width};
  root.style.overflow="hidden";body.style.overflow="hidden";body.style.position="fixed";body.style.top="-"+y+"px";body.style.width="100%";
  return()=>{root.style.overflow=restore.html;body.style.overflow=restore.body;body.style.position=restore.position;body.style.top=restore.top;body.style.width=restore.width;window.scrollTo({top:y,left:0,behavior:"instant"})};
 },[menu]);
 const searchIcon=<svg viewBox="0 0 24 24" width="25" height="25" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" aria-hidden="true"><circle cx="11" cy="11" r="7"/><path d="m20 20-4-4"/></svg>;
 return <><header className="lx-global-header" aria-label="Lexi Anime navigation">
 <button className="lx-global-icon lx-global-menu" type="button" aria-label="Open navigation" onClick={()=>onMenu?onMenu():setMenu(true)}><svg viewBox="0 0 24 24" width="26" height="26" fill="none" stroke="currentColor" strokeWidth="2" aria-hidden="true"><path d="M3 6h18M3 12h18M3 18h18"/></svg></button>
 {onHome?<button className="lx-global-brand" type="button" onClick={onHome}>LEXI <span>ANIME</span></button>:<a className="lx-global-brand" href="/">LEXI <span>ANIME</span></a>}
 {onSearch?<button type="button" className="lx-global-icon lx-global-search" aria-label="Search anime" onClick={onSearch}>{searchIcon}</button>:<a href="/?view=search" className="lx-global-icon lx-global-search" aria-label="Search anime">{searchIcon}</a>}
 </header>{menu&&<div className="lx-global-nav-shade" onClick={e=>{e.preventDefault();e.stopPropagation();if(e.target===e.currentTarget)setMenu(false)}} onPointerDown={e=>{if(e.target===e.currentTarget){e.preventDefault();e.stopPropagation()}}} onPointerUp={e=>{if(e.target===e.currentTarget){e.preventDefault();e.stopPropagation();setMenu(false)}}} onTouchEnd={e=>{if(e.target===e.currentTarget){e.preventDefault();e.stopPropagation();setMenu(false)}}} onTouchMove={e=>{if(e.target===e.currentTarget){e.preventDefault();e.stopPropagation();setMenu(false)}}} onWheel={e=>{if(e.target===e.currentTarget){e.preventDefault();e.stopPropagation();setMenu(false)}}}><nav className="lx-global-nav-panel" aria-label="Browse anime" onClick={e=>e.stopPropagation()}><div className="lx-global-nav-title"><strong>LEXI <span>ANIME</span></strong><button type="button" aria-label="Close navigation" onClick={()=>setMenu(false)}>×</button></div>{[["⌂","Home","/"],["▦","Browse","/?view=catalog"],["⌕","Search","/?view=search"],["▤","Saved","/?view=saved"]].map(([icon,name,href])=><a key={href} href={href}><span className="lx-global-nav-icon" aria-hidden="true">{icon}</span><span className="lx-global-nav-text">{name}</span><span aria-hidden="true">›</span></a>)}</nav></div>}</>;
}
