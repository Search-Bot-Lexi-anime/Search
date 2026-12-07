"use client";

import { useEffect, useState, type ImgHTMLAttributes } from "react";
import { loadPosterManifest, posterSources } from "@/lib/posters";

const PLACEHOLDER = "data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='240' height='360' viewBox='0 0 240 360'%3E%3Crect width='240' height='360' fill='%23151b28'/%3E%3Ctext x='120' y='184' text-anchor='middle' fill='%23a9b4ca' font-size='20'%3ELEXI ANIME%3C/text%3E%3C/svg%3E";
type Props = Omit<ImgHTMLAttributes<HTMLImageElement>, "src" | "onError"> & { animeId: string; fallbackUrl?: string };

export default function PosterImage({ animeId, fallbackUrl, ...props }: Props) {
  const key = animeId + "\n" + (fallbackUrl || "");
  const [loaded, setLoaded] = useState<{ key: string; sources: string[]; index: number } | null>(null);
  useEffect(() => {
    let active = true;
    void loadPosterManifest().then(manifest => {
      if (active) setLoaded({ key, sources: posterSources(manifest, animeId, fallbackUrl), index: 0 });
    });
    return () => { active = false; };
  }, [animeId, fallbackUrl, key]);
  const current = loaded?.key === key ? loaded : null;
  const source = current?.sources[current.index];
  return <img {...props} src={source || PLACEHOLDER} onError={() => {
    if (source) setLoaded(value => value?.key === key ? { ...value, index: value.index + 1 } : value);
  }} />;
}
