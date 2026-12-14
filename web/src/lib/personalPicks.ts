export type PickAnime={anime_id:string;rating?:number;genres?:string[];is_hub?:boolean};
export const genreKey=(s:string)=>s.toLowerCase().replace(/[^a-z0-9]/g,"").slice(0,40);
const validID=(id:string)=>id.length>0&&id.length<=100&&!/[~;|#]/.test(id);
export type PreferenceEvent={id:string;saved:boolean;watched:boolean;genres:string[]};
export type Activity="save"|"unsave"|"watch";
const normalize=(genres:string[])=>Array.from(new Set(genres.map(genreKey).filter(Boolean))).slice(0,20);
export function preferenceScores(raw:string):Record<string,number>{
 const scores:Record<string,number>={};
 for(const pair of raw.split("|",1)[0].split(",")){
  const [genre,n]=pair.split(":");const count=Number(n);
  if(genre&&/^[a-z0-9]{1,40}$/.test(genre)&&Number.isInteger(count)&&count>0&&count<=10)scores[genre]=count;
 }
 return scores;
}
// Compact device-cache scalar format, including legacy PR decoding.
export function preferenceEvents(raw:string):PreferenceEvent[]{
 const delimiter=raw.indexOf("|");
 if(delimiter<0)return [];
 let suffix=raw.slice(delimiter+1);
 const compact=suffix.startsWith("#");
 if(compact)suffix=suffix.slice(1);
 const names=raw.slice(0,delimiter).split(",").map(pair=>pair.split(":")[0]);
 const seen=new Set<string>();const events:PreferenceEvent[]=[];
 for(const token of suffix.split(";")){
  const [id,flag,refs]=token.split("~");
  if(!id||!validID(id)||seen.has(id)||!["s","w","b"].includes(flag)||refs===undefined)continue;
  const genres=refs.split(".").map(g=>compact&&/^[a-z0-9]+$/.test(g)?names[parseInt(g,36)]||"":compact?"":g);
  seen.add(id);events.push({id,saved:flag!=="w",watched:flag!=="s",genres:normalize(genres)});
  if(events.length===10)break;
 }
 return events;
}
export function encodePreference(events:PreferenceEvent[]):string{
 const seen=new Set<string>(),valid:PreferenceEvent[]=[];
 const scores=new Map<string,number>();
 for(const event of events){
  if(!validID(event.id)||seen.has(event.id)||(!event.saved&&!event.watched))continue;
  seen.add(event.id);const genres=normalize(event.genres);
  for(const g of genres)scores.set(g,(scores.get(g)||0)+1);
  valid.push({...event,genres});if(valid.length===10)break;
 }
 if(!valid.length)return "|";
 const pairs=[...scores.entries()].sort(([a,x],[b,y])=>y-x||(a<b?-1:a>b?1:0));
 const refs=new Map(pairs.map(([g],i)=>[g,i.toString(36)]));
 return pairs.map(([g,n])=>g+":"+n).join(",")+"|#"+valid.map(e=>e.id+"~"+(e.saved?(e.watched?"b":"s"):"w")+"~"+e.genres.map(g=>refs.get(g)).join(".")).join(";");
}
export function applyActivity(raw:string,id:string,action:Activity,genres:string[]):string{
 const events=preferenceEvents(raw);
 if(!validID(id))return raw;
 if(action==="unsave")return encodePreference(events.map(e=>e.id===id?{...e,saved:false}:e));
 const previous=events.find(e=>e.id===id);
 return encodePreference([{id,saved:action==="save"||!!previous?.saved,watched:action==="watch"||!!previous?.watched,genres},...events.filter(e=>e.id!==id)]);
}
export function savedIDs(raw:string):string[]{return preferenceEvents(raw).filter(e=>e.saved).map(e=>e.id)}
export function personalizedPicks<T extends PickAnime>(items:T[],scores:Record<string,number>,saved:string[],fallback:string[]):T[]{
 const byId=new Map(items.filter(a=>!a.is_hub).map(a=>[a.anime_id,a]));
 const unique=[...byId.values()],savedSet=new Set(saved);
 const hasPreference=Object.keys(scores).length>0;
 if(!hasPreference){
  const ranked=[...new Set(fallback)].map(id=>byId.get(id)).filter((a):a is T=>Boolean(a));
  const done=new Set(ranked.map(a=>a.anime_id));
  return [...ranked,...unique.filter(a=>!done.has(a.anime_id)).sort((a,b)=>(b.rating||0)-(a.rating||0)||a.anime_id.localeCompare(b.anime_id))].slice(0,25);
 }
 const ranking=unique.map(a=>{
  const genres=new Set((a.genres||[]).map(genreKey));
  let weight=0;for(const g of genres)weight+=Object.hasOwn(scores,g)?scores[g]:0;
  return {a,weight};
 }).filter(x=>x.weight>0);
 // Show only matching titles once there is a preference; fewer than 25 is
 // better than filling the row with unrelated genres. No extra DB queries.
 ranking.sort((a,b)=>b.weight-a.weight||(Number(savedSet.has(a.a.anime_id))-Number(savedSet.has(b.a.anime_id)))||(b.a.rating||0)-(a.a.rating||0)||a.a.anime_id.localeCompare(b.a.anime_id));
 return ranking.slice(0,25).map(x=>x.a);
}
