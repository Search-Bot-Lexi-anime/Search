"use client";
import {useEffect,useRef,useState} from "react";
import "./watch-link.css";

export type WatchTarget={animeId:string;title:string;seasonNo:number};
type Phase="loading"|"active"|"expired";
type InviteResponse={invite_link?:string;expires_in?:number;error?:string;detail?:string;PR?:string};
const RING=339.292;
const VALID_INVITE=/^https:\/\/t\.me\/(?:\+[^\s/]+|joinchat\/[^\s/]+)$/i;

export default function WatchLinkModal({target,onClose,onReady}:{target:WatchTarget|null;onClose:()=>void;onReady?:(id:string,pr?:string)=>void}){
 const [phase,setPhase]=useState<Phase>("loading");
 const [invite,setInvite]=useState("");
 const [message,setMessage]=useState("");
 const [linkExpired,setLinkExpired]=useState(false);
 const [remaining,setRemaining]=useState(60);
 const [duration,setDuration]=useState(60);
 const [expiresAt,setExpiresAt]=useState(0);
 const [attempt,setAttempt]=useState(0);
 const [copied,setCopied]=useState(false);
 const controllerRef=useRef<AbortController|null>(null);

 useEffect(()=>{
  if(!target)return;
  const root=document.documentElement,body=document.body;
  const scrollY=window.scrollY,scrollX=window.scrollX;
  const previous={rootOverflow:root.style.overflow,bodyOverflow:body.style.overflow,bodyPosition:body.style.position,bodyTop:body.style.top,bodyLeft:body.style.left,bodyWidth:body.style.width};
  root.style.overflow="hidden";
  body.style.overflow="hidden";
  body.style.position="fixed";
  body.style.top="-"+scrollY+"px";
  body.style.left="-"+scrollX+"px";
  body.style.width="100%";
  return()=>{
   root.style.overflow=previous.rootOverflow;
   body.style.overflow=previous.bodyOverflow;
   body.style.position=previous.bodyPosition;
   body.style.top=previous.bodyTop;
   body.style.left=previous.bodyLeft;
   body.style.width=previous.bodyWidth;
   window.scrollTo({top:scrollY,left:scrollX,behavior:"instant"});
  };
 },[Boolean(target)]);
 useEffect(()=>{
  if(!target){controllerRef.current?.abort();return;}
  let live=true;
  const controller=new AbortController();
  controllerRef.current=controller;
  const timeout=window.setTimeout(()=>controller.abort(),55000);
  setPhase("loading");setInvite("");setMessage("");setLinkExpired(false);setCopied(false);setRemaining(60);
  void (async()=>{
   try{
    const response=await fetch("/api/get-channel-link",{
     method:"POST",cache:"no-store",signal:controller.signal,
     headers:{"Content-Type":"application/json","Accept":"application/json","X-Telegram-Init-Data":window.Telegram?.WebApp?.initData||""},
     body:JSON.stringify({anime_id:target.animeId,season_no:target.seasonNo})
    });
    const result=(await response.json().catch(()=>({}))) as InviteResponse;
    if(!response.ok)throw new Error(result.detail||result.error||"Invite generation failed (HTTP "+response.status+").");
    const url=String(result.invite_link||"").trim();
    if(!VALID_INVITE.test(url))throw new Error("Telegram returned an invalid invite link.");
    if(!live)return;
    const seconds=Math.max(1,Math.min(60,Math.floor(Number(result.expires_in)||60)));
    setInvite(url);setDuration(seconds);setRemaining(seconds);
    setExpiresAt(Date.now()+seconds*1000);setPhase("active");onReady?.(target.animeId,result.PR);
    // As in the original UI: hand off to Telegram automatically,
    // but leave a Join / Copy option if the platform does not switch.
    const telegram=window.Telegram?.WebApp;
    if(telegram?.openTelegramLink){
     try{telegram.openTelegramLink(url)}catch{ /* The manual Join button remains available. */ }
    }else if(telegram?.openLink){
     try{telegram.openLink(url)}catch{ /* The manual Join button remains available. */ }
    }else{
     window.location.assign(url);
    }
   }catch(e){
    if(!live)return;
    setPhase("expired");
    setLinkExpired(false);
    setMessage("");
   }
  })();
  return()=>{live=false;window.clearTimeout(timeout);controller.abort();};
 },[target?.animeId,target?.seasonNo,target?.title,attempt]);
 useEffect(()=>{
  if(phase!=="active"||!expiresAt)return;
  const tick=()=>{const left=Math.max(0,Math.ceil((expiresAt-Date.now())/1000));setRemaining(left);if(left===0){setPhase("expired");setInvite("");setLinkExpired(true);setMessage("Your invite link has expired.")}};
  tick();const interval=window.setInterval(tick,250);
  return()=>window.clearInterval(interval);
 },[phase,expiresAt]);
 if(!target)return null;
 const time=String(Math.floor(remaining/60)).padStart(2,"0")+":"+String(remaining%60).padStart(2,"0");
 const retry=()=>setAttempt(i=>i+1);
 const open=(event:React.MouseEvent<HTMLAnchorElement>)=>{
  const tg=window.Telegram?.WebApp;
  if(tg?.openTelegramLink&&invite){event.preventDefault();tg.openTelegramLink(invite)}
 };
 const copy=async()=>{
  if(!invite)return;
  try{await navigator.clipboard.writeText(invite);setCopied(true);window.setTimeout(()=>setCopied(false),1800)}
  catch{setCopied(false)}
 };
 return <div id="timerModal" className="lx-link-overlay" role="dialog" aria-modal="true" aria-label="Generating Telegram invite link">
  <div className="lx-link-panel">
   <button type="button" className="lx-link-close" aria-label="Close generating link screen" onClick={onClose}>×</button>
   {phase==="loading"&&<div id="timerLoading" className="lx-link-loading" role="status" aria-live="polite"><div className="lx-link-spinner"/><h4>Generating Link...</h4></div>}
   {phase==="active"&&<div id="timerActive" className="lx-link-active">
    <h4 id="timerAnimeName">{target.title}</h4><p className="lx-link-sub">Open the channel to continue</p>
    <div className="lx-link-ring"><svg viewBox="0 0 120 120" width="128" height="128" aria-hidden="true"><circle cx="60" cy="60" r="54" fill="none" stroke="rgba(255,255,255,.08)" strokeWidth="7"/><circle className="lx-link-ring-progress" cx="60" cy="60" r="54" fill="none" stroke="#ff5e00" strokeWidth="7" strokeLinecap="round" strokeDasharray={RING} strokeDashoffset={RING*(1-remaining/duration)}/></svg><div className="lx-link-time"><strong id="timerText">{time}</strong><span>LEFT</span></div></div>
    <p className="lx-link-note">This invite link is valid for one user and Automatically Expired After 1 Min.</p>
    <a id="telegramDeepLink" className="lx-link-join" href={invite} target="_blank" rel="noopener noreferrer" onClick={open}>Join Channel ↗</a>
    <button id="copyLinkBtn" type="button" className="lx-link-copy" onClick={()=>void copy()}>{copied?"Copied!":"Copy Invite Link"}</button>
   </div>}
   {phase==="expired"&&<div id="timerExpired" className="lx-link-expired" role="alert"><div className="lx-link-expired-icon">⏱</div><h4>{linkExpired?"Link Expired":"Unable to generate link"}</h4>{linkExpired&&<p id="timerErrorText">{message}</p>}<button id="retryLinkBtn" type="button" onClick={retry}>{linkExpired?"Get Again":"Retry"}</button></div>}
  </div>
 </div>;
}
