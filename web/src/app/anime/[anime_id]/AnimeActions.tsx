"use client";
import { useEffect, useState } from "react";
import WatchLinkModal, {type WatchTarget} from "@/components/WatchLinkModal";

type Props = { animeId: string; title: string; firstSeason: number };
export default function AnimeActions({ animeId, title, firstSeason }: Props) {
  const [saved, setSaved] = useState(false);
  const [watchTarget, setWatchTarget] = useState<WatchTarget | null>(null);
  useEffect(() => {
    try {
      const keys = ["lexi-anime:saved", "lexi_saved_" + (window.Telegram?.WebApp?.initDataUnsafe?.user?.id || "browser")];
      setSaved(keys.some(key => {
        const values: unknown = JSON.parse(localStorage.getItem(key) || "[]");
        return Array.isArray(values) && values.includes(animeId);
      }));
    } catch { setSaved(false); }
  }, [animeId]);
  const toggleSaved = () => {
    const next = !saved;
    setSaved(next);
    const keys = ["lexi-anime:saved", "lexi_saved_" + (window.Telegram?.WebApp?.initDataUnsafe?.user?.id || "browser")];
    for (const key of keys) {
      try {
        const values: unknown = JSON.parse(localStorage.getItem(key) || "[]");
        const entries = Array.isArray(values) ? values.filter((id): id is string => typeof id === "string") : [];
        localStorage.setItem(key, JSON.stringify(next ? Array.from(new Set([...entries, animeId])) : entries.filter(id => id !== animeId)));
      } catch { localStorage.setItem(key, JSON.stringify(next ? [animeId] : [])); }
    }
    const initData = window.Telegram?.WebApp?.initData;
    if (initData) {
      void fetch("/api/saved", {
        method: "PUT", headers: { "Content-Type": "application/json", "X-Telegram-Init-Data": initData },
        body: JSON.stringify({ anime_ids: JSON.parse(localStorage.getItem("lexi-anime:saved") || "[]") })
      }).catch(() => {});
    }
  };
  const watch = () => setWatchTarget({animeId,title,seasonNo:firstSeason});
  return <>
    <div className="anime-fixed-actions" role="group" aria-label={"Actions for " + title}>
      <button className="anime-fixed-watch" onClick={watch}>▷ Start Watching</button>
      <button className={"anime-fixed-save" + (saved ? " is-saved" : "")} onClick={toggleSaved} aria-label={saved ? "Remove saved anime" : "Save anime"}>{saved ? "♥" : "♡"}</button>
    </div>
    <WatchLinkModal target={watchTarget} onClose={()=>setWatchTarget(null)}/>
  </>;
}
