"use client";
import { useState } from "react";
import WatchLinkModal, {type WatchTarget} from "@/components/WatchLinkModal";
import {useUserPreferences} from "@/lib/useUserPreferences";

type Props = { animeId: string; title: string; firstSeason: number; genres?:string[] };
export default function AnimeActions({ animeId, title, firstSeason, genres }: Props) {
  const {saved:ids,toggle,record,syncError}=useUserPreferences();
  const saved=ids.includes(animeId);
  const anime={anime_id:animeId,genres};
  const [watchTarget, setWatchTarget] = useState<WatchTarget | null>(null);
  const watch = () => setWatchTarget({animeId,title,seasonNo:firstSeason});
  return <>
    {syncError&&<p role="alert" className="mini-error">{syncError}</p>}
    <div className="anime-fixed-actions" role="group" aria-label={"Actions for " + title}>
      <button className="anime-fixed-watch" onClick={watch}>▷ Start Watching</button>
      <button className={"anime-fixed-save" + (saved ? " is-saved" : "")} onClick={()=>toggle(anime)} aria-label={saved ? "Remove saved anime" : "Save anime"}>{saved ? "♥" : "♡"}</button>
    </div>
    <WatchLinkModal target={watchTarget} onReady={(_,pr)=>record(anime,"watch",pr)} onClose={()=>setWatchTarget(null)}/>
  </>;
}
