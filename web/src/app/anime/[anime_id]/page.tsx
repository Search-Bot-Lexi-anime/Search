import type { Metadata } from "next";
import { notFound } from "next/navigation";
import "./anime.css";

type Anime = {
  anime_id: string;
  title: string;
  title_english?: string;
  title_romaji?: string;
  title_japanese?: string;
  poster_url?: string;
  banner_url?: string;
  synopsis?: string;
  year?: number;
  status?: string;
  format?: string;
  rating?: number;
  audio?: string;
  studio?: string;
  genres?: string[];
  categories?: string[];
  seasons?: { season_no: number; label?: string }[];
  trailer_url?: string;
};

async function getAnime(id: string): Promise<Anime | null> {
  const apiOrigin = (process.env.GO_API_URL || "").replace(/\/+$/, "");
  if (!apiOrigin) return null;
  try {
    const response = await fetch(apiOrigin + "/api/anime/" + encodeURIComponent(id), {
      headers: { Accept: "application/json" },
      next: { revalidate: 300 },
    });
    if (!response.ok) return null;
    return (await response.json()) as Anime;
  } catch {
    return null;
  }
}

type PageProps = { params: Promise<{ anime_id: string }> };

export async function generateMetadata({ params }: PageProps): Promise<Metadata> {
  const { anime_id } = await params;
  const anime = await getAnime(anime_id);
  if (!anime) return { title: "Anime not found" };
  const description = (anime.synopsis || `Explore ${anime.title} on Lexi Anime.`).slice(0, 300);
  const canonical = process.env.NEXT_PUBLIC_SITE_URL
    ? new URL("/anime/" + encodeURIComponent(anime.anime_id), process.env.NEXT_PUBLIC_SITE_URL).toString()
    : undefined;
  const image = anime.banner_url || anime.poster_url;
  return {
    title: anime.title,
    description,
    alternates: canonical ? { canonical } : undefined,
    openGraph: { type: "article", title: anime.title, description, url: canonical, images: image ? [image] : [] },
    twitter: { card: image ? "summary_large_image" : "summary", title: anime.title, description, images: image ? [image] : [] },
  };
}

export default async function AnimePage({ params }: PageProps) {
  const { anime_id } = await params;
  const anime = await getAnime(anime_id);
  if (!anime) notFound();
  const tags = Array.from(new Set([...(anime.genres || []), ...(anime.categories || [])])).slice(0, 16);
  return (
    <main className="anime-page">
      <header className="anime-nav">
        <a href="/" className="anime-brand">LEXI <span>ANIME</span></a>
        <nav aria-label="Anime navigation"><a href="/app">Open Mini App</a></nav>
      </header>
      <article className="anime-article">
        {anime.banner_url ? <div className="anime-cover"><img src={anime.banner_url} alt="" /></div> : null}
        <div className="anime-main">
          {anime.poster_url ? <img className="anime-poster" src={anime.poster_url} alt={anime.title + " poster"} /> : null}
          <div className="anime-copy">
            <p className="anime-eyebrow">{[anime.format, anime.year].filter(Boolean).join(" · ") || "ANIME"}</p>
            <h1>{anime.title}</h1>
            {anime.title_english && anime.title_english !== anime.title ? <p className="anime-alias">{anime.title_english}</p> : null}
            <p className="anime-meta">{[anime.status, anime.audio, anime.rating ? "★ " + anime.rating + "/10" : ""].filter(Boolean).join(" · ")}</p>
            <a className="anime-cta" href="/app">Open in Lexi Anime</a>
          </div>
        </div>
        {anime.synopsis ? <section className="anime-section"><h2>Synopsis</h2><p>{anime.synopsis}</p></section> : null}
        {tags.length ? <section className="anime-section"><h2>Genres and categories</h2><ul className="anime-tags">{tags.map(tag => <li key={tag}>{tag}</li>)}</ul></section> : null}
        <section className="anime-section"><h2>Details</h2><dl className="anime-details">
          {anime.studio ? <><dt>Studio</dt><dd>{anime.studio}</dd></> : null}
          {anime.format ? <><dt>Format</dt><dd>{anime.format}</dd></> : null}
          {anime.year ? <><dt>Release year</dt><dd>{anime.year}</dd></> : null}
          {anime.seasons?.length ? <><dt>Seasons</dt><dd>{anime.seasons.length}</dd></> : null}
        </dl></section>
        {anime.trailer_url ? <p className="anime-trailer"><a href={anime.trailer_url} target="_blank" rel="noreferrer">Watch trailer ↗</a></p> : null}
      </article>
      <footer className="anime-footer"><a href="/">Lexi Anime</a> · Anime discovery and catalogue</footer>
    </main>
  );
}
