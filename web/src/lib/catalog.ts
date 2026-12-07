// Fetch every backend page before rendering the catalogue grid.
// Posters stay separately lazy-loaded so card boxes remain stable.
export type CatalogPage<T> = { rows: T[]; hasMore: boolean };
export async function collectAllPages<T extends {anime_id:string}>(
 fetchPage:(page:number)=>Promise<CatalogPage<T>>,
 maxPages=1000
):Promise<T[]> {
 const all:T[]=[];
 const ids=new Set<string>();
 for(let page=1;page<=maxPages;page++){
  const batch=await fetchPage(page);
  if(!Array.isArray(batch.rows))throw new Error("Catalogue response was invalid");
  for(const anime of batch.rows){
   if(!anime||typeof anime.anime_id!=="string")continue;
   if(!ids.has(anime.anime_id)){ids.add(anime.anime_id);all.push(anime)}
  }
  if(!batch.hasMore)return all;
  if(batch.rows.length===0)throw new Error("Catalogue pagination returned an empty continuation");
 }
 throw new Error("Catalogue exceeded the supported page count");
}
