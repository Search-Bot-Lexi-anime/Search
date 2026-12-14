// Native, non-passive listeners cancel the complete outside gesture rather
// than relying on React's passive touch/wheel delegation.
// The shield must stay mounted until onDismiss; onHide only hides the panel.
export function installDrawerGestures(
 shield:EventTarget & {setPointerCapture?:(id:number)=>void},
 host:Pick<Window,"setTimeout"|"clearTimeout"|"addEventListener"|"removeEventListener">,
 onHide:()=>void,onDismiss:()=>void
){
  const pointers=new Set<number>();
  let touches=0,timer:number|undefined,wheel=false,done=false;
  const stop=(e:Event)=>{if(e.cancelable)e.preventDefault();e.stopPropagation()};
  const cancelTimer=()=>{if(timer!==undefined)host.clearTimeout(timer);timer=undefined};
  const finish=()=>{if(done)return;done=true;cancelTimer();onDismiss()};
  const waitForEnd=(delay:number)=>{
   cancelTimer();
   if(!pointers.size&&!touches)timer=host.setTimeout(finish,delay);
  };
  const down=(e:PointerEvent)=>{
   stop(e);cancelTimer();pointers.add(e.pointerId);onHide();
   try{shield.setPointerCapture?.(e.pointerId)}catch{/* Touch events also keep the shield alive. */}
  };
  const move=(e:PointerEvent)=>{if(pointers.has(e.pointerId))stop(e)};
  const up=(e:PointerEvent)=>{stop(e);pointers.delete(e.pointerId);waitForEnd(350)};
  const touchStart=(e:TouchEvent)=>{stop(e);cancelTimer();touches=e.touches.length;onHide()};
  const touchMove=(e:TouchEvent)=>{stop(e);cancelTimer();touches=e.touches.length;onHide()};
  const touchEnd=(e:TouchEvent)=>{stop(e);touches=e.touches.length;waitForEnd(350)};
  const click=(e:MouseEvent)=>{stop(e);if(!pointers.size&&!touches&&!wheel)finish()};
  const scroll=(e:WheelEvent)=>{
   stop(e);wheel=true;onHide();
   // Consume momentum until the wheel gesture goes quiet, including after hide.
   waitForEnd(250);
  };
  const key=(e:KeyboardEvent)=>{if(e.key==="Escape"){stop(e);finish()}};
  const listeners:Array<[string,EventListener]>=[
   ["pointerdown",down as EventListener],["pointermove",move as EventListener],
   ["pointerup",up as EventListener],["pointercancel",up as EventListener],
   ["touchstart",touchStart as EventListener],["touchmove",touchMove as EventListener],
   ["touchend",touchEnd as EventListener],["touchcancel",touchEnd as EventListener],
   ["click",click as EventListener],["wheel",scroll as EventListener]
  ];
  for(const [name,listener] of listeners)shield.addEventListener(name,listener,{passive:false});
  host.addEventListener("keydown",key);
 return()=>{
  done=true;cancelTimer();
  for(const [name,listener] of listeners)shield.removeEventListener(name,listener);
  host.removeEventListener("keydown",key);
 };
}
