"use client";

import { useEffect, useState, type ImgHTMLAttributes } from "react";
import { useAssetRevisions } from "@/lib/assetRevisions";
import {resolveRepositoryAsset} from "@/lib/homeCache";
import { repositoryPosterSrc } from "@/lib/posterRepository";

const PLACEHOLDER = "data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='240' height='426' viewBox='0 0 240 426'%3E%3Cdefs%3E%3ClinearGradient id='g' x2='0' y2='1'%3E%3Cstop stop-color='%23242b3a'/%3E%3Cstop offset='1' stop-color='%230d111a'/%3E%3C/linearGradient%3E%3C/defs%3E%3Crect width='240' height='426' fill='url(%23g)'/%3E%3Crect x='76' y='145' width='88' height='136' rx='9' fill='none' stroke='%23ff7a32' stroke-width='5'/%3E%3Cpath d='M96 190h48M96 210h48M96 230h30' stroke='%23a9b4ca' stroke-width='5' stroke-linecap='round'/%3E%3C/svg%3E";

type Props = Omit<ImgHTMLAttributes<HTMLImageElement>, "src" | "onError"> & { animeId: string };
/** Only actual files in Search-Bot-Lexi-anime/Posters may be rendered as posters. */
export default function PosterImage({ animeId, ...props }: Props) {
  const [failed, setFailed] = useState(false);
  const poster = resolveRepositoryAsset(animeId,"posters",repositoryPosterSrc(animeId),useAssetRevisions());
  useEffect(() => { setFailed(false); }, [animeId,poster]);
  return <img {...props} data-anime-id={animeId} src={!failed && poster ? poster : PLACEHOLDER} onError={() => setFailed(true)} />;
}
