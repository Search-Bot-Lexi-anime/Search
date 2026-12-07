"use client";
import { useEffect, useState } from "react";

type Props = { animeId: string; title: string; firstSeason: number };
export default function AnimeActions({ animeId, title, firstSeason }: Props) {
  const [saved, setSaved] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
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
  const watch = async () => {
    setBusy(true); setError("");
    try {
      const response = await fetch("/api/get-channel-link", {
        method: "POST",
        headers: { "Content-Type": "application/json", "X-Telegram-Init-Data": window.Telegram?.WebApp?.initData || "" },
        body: JSON.stringify({ anime_id: animeId, season_no: firstSeason })
      });
      const body = (await response.json().catch(() => ({}))) as { invite_link?: string; error?: string };
      if (!response.ok) throw new Error(body.error || "Cannot create watch link");
      if (!body.invite_link?.startsWith("https://t.me/")) throw new Error("No valid Telegram invite returned");
      if (window.Telegram?.WebApp?.openTelegramLink) window.Telegram.WebApp.openTelegramLink(body.invite_link);
      else window.location.assign(body.invite_link);
    } catch (e) { setError(e instanceof Error ? e.message : "Watch link failed"); }
    finally { setBusy(false); }
  };
  return <>
    {error && <p className="anime-action-error" role="alert">{error}</p>}
    <div className="anime-fixed-actions" role="group" aria-label={"Actions for " + title}>
      <button className="anime-fixed-watch" onClick={() => void watch()} disabled={busy}>▷ {busy ? "Creating link…" : "Start Watching"}</button>
      <button className={"anime-fixed-save" + (saved ? " is-saved" : "")} onClick={toggleSaved} aria-label={saved ? "Remove saved anime" : "Save anime"}>{saved ? "♥" : "♡"}</button>
    </div>
  </>;
}
