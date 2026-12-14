export type PickAnime={anime_id:string;rating?:number;genres?:string[];categories?:string[]};
export function preferenceScores(raw:string):Record<string,number>{
 const scores:Record<string,number>={};
 for(const pair of raw.split("|",1)[0].split(",")){
  const [genre,n]=pair.split(":");const count=Number(n);
  if(genre&&/^[a-z0-9]{1,24}$/.test(genre)&&Number.isInteger(count)&&count>0&&count<=10)scores[genre]=count;
 }
 return scores;
}
const key=(s:string)=>s.toLowerCase().replace(/[^a-z0-9]/g,"");
export function personalizedPicks<T extends PickAnime>(items:T[],scores:Record<string,number>,saved:string[],fallback:string[]):T[]{
 const byId=new Map(items.map(a=>[a.anime_id,a]));
 const savedSet=new Set(saved);const hasPreference=Object.keys(scores).length>0;
 if(!hasPreference){
  const ranked=fallback.map(id=>byId.get(id)).filter((a):a is T=>Boolean(a));
  const done=new Set(ranked.map(a=>a.anime_id));
  return [...ranked,...items.filter(a=>!done.has(a.anime_id)).sort((a,b)=>(b.rating||0)-(a.rating||0))].slice(0,25);
 }
 const ranking=items.map(a=>{
  const genres=new Set((a.genres?.length?a.genres:a.categories||[]).map(key));
  let weight=0;for(const g of genres)weight+=scores[g]||0;
  return {a,weight};
 });
 // Saved anime can still be recommended if matching new titles are exhausted.
 ranking.sort((a,b)=>b.weight-a.weight||(Number(savedSet.has(a.a.anime_id))-Number(savedSet.has(b.a.anime_id)))||(b.a.rating||0)-(a.a.rating||0)||a.a.anime_id.localeCompare(b.a.anime_id));
 return ranking.slice(0,25).map(x=>x.a);
}
