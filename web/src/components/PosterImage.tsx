"use client";

import { useEffect, useState, type ImgHTMLAttributes } from "react";

const PLACEHOLDER = "data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='240' height='426' viewBox='0 0 240 426'%3E%3Crect width='240' height='426' fill='%23151b28'/%3E%3Ctext x='120' y='218' text-anchor='middle' fill='%23a9b4ca' font-size='20'%3ELEXI ANIME%3C/text%3E%3C/svg%3E";

type Props = Omit<ImgHTMLAttributes<HTMLImageElement>, "src" | "onError"> & {
  animeId: string;
  fallbackUrl?: string;
};

/**
 * Render the poster URL already stored on the anime catalogue record.
 * This component deliberately performs no manifest lookup or image discovery.
 */
export default function PosterImage({ animeId, fallbackUrl, ...props }: Props) {
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    setFailed(false);
  }, [animeId, fallbackUrl]);

  return (
    <img
      {...props}
      data-anime-id={animeId}
      src={!failed && fallbackUrl ? fallbackUrl : PLACEHOLDER}
      onError={() => setFailed(true)}
    />
  );
}
