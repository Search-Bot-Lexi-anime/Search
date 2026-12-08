"use client";

import { useEffect, useState, type ImgHTMLAttributes } from "react";
import { repositoryPosterSrc } from "@/lib/posterRepository";

const PLACEHOLDER = "data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='240' height='426' viewBox='0 0 240 426'%3E%3Crect width='240' height='426' fill='%23151b28'/%3E%3Ctext x='120' y='218' text-anchor='middle' fill='%23a9b4ca' font-size='20'%3ELEXI ANIME%3C/text%3E%3C/svg%3E";

type Props = Omit<ImgHTMLAttributes<HTMLImageElement>, "src" | "onError"> & { animeId: string };
/** Only actual files in Search-Bot-Lexi-anime/Posters may be rendered as posters. */
export default function PosterImage({ animeId, ...props }: Props) {
  const [failed, setFailed] = useState(false);
  useEffect(() => { setFailed(false); }, [animeId]);
  const poster = repositoryPosterSrc(animeId);
  return <img {...props} data-anime-id={animeId} src={!failed && poster ? poster : PLACEHOLDER} onError={() => setFailed(true)} />;
}
