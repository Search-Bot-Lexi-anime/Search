"use client";

import {useLayoutEffect,useRef,useState,type ReactNode} from "react";
import {installDrawerGestures} from "@/lib/drawerGestures";

// Keep the same backdrop in the hit-test tree for the entire dismiss gesture.
// Removing it at touchstart/touchmove lets WebViews retarget the synthetic click.
export default function DrawerOverlay({className,onDismiss,children}:{className:string;onDismiss:()=>void;children:ReactNode}){
 const backdrop=useRef<HTMLDivElement>(null);
 const dismiss=useRef(onDismiss);
 dismiss.current=onDismiss;
 const [closing,setClosing]=useState(false);
 useLayoutEffect(()=>{
  const shield=backdrop.current;
  if(!shield)return;
  const root=document.documentElement,body=document.body,x=window.scrollX,y=window.scrollY;
  const restore={html:root.style.overflow,body:body.style.overflow,position:body.style.position,top:body.style.top,left:body.style.left,width:body.style.width};
  root.style.overflow="hidden";body.style.overflow="hidden";body.style.position="fixed";body.style.top="-"+y+"px";body.style.left="-"+x+"px";body.style.width="100%";
  const cleanup=installDrawerGestures(shield,window,()=>setClosing(true),()=>dismiss.current());
  return()=>{
   cleanup();
   root.style.overflow=restore.html;body.style.overflow=restore.body;body.style.position=restore.position;body.style.top=restore.top;body.style.left=restore.left;body.style.width=restore.width;
   window.scrollTo({top:y,left:x,behavior:"instant"});
  };
 },[]);
 return <div className={className+" lx-drawer-overlay"+(closing?" lx-drawer-dismissed":"")}>
  <div ref={backdrop} className="lx-drawer-guard" aria-hidden="true"/>
  {children}
 </div>;
}
