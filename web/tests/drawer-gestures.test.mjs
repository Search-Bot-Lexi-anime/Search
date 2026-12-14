import test from "node:test";
import assert from "node:assert/strict";
import {installDrawerGestures} from "../src/lib/drawerGestures.ts";

function fixture(){
 const shield=new EventTarget(),host=new EventTarget(),timers=new Map();
 let now=0,id=0,hidden=0,dismissed=0,captured=[];
 host.setTimeout=(cb,delay)=>{timers.set(++id,{cb,when:now+delay});return id};
 host.clearTimeout=id=>timers.delete(id);
 shield.setPointerCapture=id=>captured.push(id);
 const cleanup=installDrawerGestures(shield,host,()=>hidden++,()=>dismissed++);
 const advance=ms=>{
  const end=now+ms;
  while(true){
   const next=[...timers.entries()].sort((a,b)=>a[1].when-b[1].when)[0];
   if(!next||next[1].when>end)break;
   now=next[1].when;timers.delete(next[0]);next[1].cb();
  }
  now=end;
 };
 const fire=(name,props={})=>{
  const event=new Event(name,{cancelable:true,bubbles:true});Object.assign(event,props);
  shield.dispatchEvent(event);assert.equal(event.defaultPrevented,true,name+" must not hit background");
 };
 return {fire,advance,captured,cleanup,hidden:()=>hidden,dismissed:()=>dismissed};
}
test("long pointer hold and release remain shielded until the click is swallowed",()=>{
 const f=fixture();
 f.fire("pointerdown",{pointerId:1});
 assert.equal(f.hidden(),1);
 assert.deepEqual(f.captured,[1]);
 f.advance(1500);
 assert.equal(f.dismissed(),0);
 f.fire("pointermove",{pointerId:1});
 f.fire("pointerup",{pointerId:1});
 f.fire("click");
 assert.equal(f.dismissed(),1);
 f.advance(500);
 assert.equal(f.dismissed(),1);
 f.cleanup();
});
test("long touch drag (including pointercancel) never unlocks background before release",()=>{
 const f=fixture();
 f.fire("pointerdown",{pointerId:3});
 f.fire("touchstart",{touches:[{}]});
 f.fire("pointercancel",{pointerId:3});
 f.fire("touchmove",{touches:[{}]});
 f.advance(2000);
 assert.equal(f.dismissed(),0);
 f.fire("touchend",{touches:[]});
 f.advance(349);
 assert.equal(f.dismissed(),0);
 f.advance(1);
 assert.equal(f.dismissed(),1);
 f.cleanup();
});
test("wheel momentum remains blocked until idle; menu disappears on first event",()=>{
 const f=fixture();
 f.fire("wheel");
 assert.equal(f.hidden(),1);
 for(let i=0;i<7;i++){
  f.advance(200);f.fire("wheel");assert.equal(f.dismissed(),0);
 }
 f.advance(250);assert.equal(f.dismissed(),1);
 f.cleanup();
});
