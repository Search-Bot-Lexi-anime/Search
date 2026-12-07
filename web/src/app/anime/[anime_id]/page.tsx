import type { Metadata } from "next";
import { notFound } from "next/navigation";
import "./anime.css";
import PosterImage from "@/components/PosterImage";
import AnimeActions from "./AnimeActions";
import { cleanSynopsis } from "@/lib/cleanSynopsis";

type Anime = {
  anime_id: string;
  title: string;
  title_english?: string;
  title_romaji?: string;
  title_japanese?: string;
  title_hindi?: string;
  alt_titles?: string[];
  poster_url?: string;
  banner_url?: string;
  mobile_banner_url?: string;
  synopsis?: string;
  year?: number;
  status?: string;
  format?: string;
  rating?: number;
  audio?: string;
  studio?: string;
  duration?: string;
  age_rating?: string;
  theme_color?: string;
  genres?: string[];
  categories?: string[];
  seasons?: { season_no: number; label?: string }[];
  gallery?: { url?: string; label?: string; text?: string }[];
  details?: { label: string; value: string }[];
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

  const description = (cleanSynopsis(anime.synopsis) || `Explore ${anime.title} on Lexi Anime.`).slice(0, 300);
  const canonical = process.env.NEXT_PUBLIC_SITE_URL
    ? new URL("/anime/" + encodeURIComponent(anime.anime_id), process.env.NEXT_PUBLIC_SITE_URL).toString()
    : undefined;
  const image = anime.banner_url || anime.poster_url;

  return {
    title: anime.title,
    description,
    alternates: canonical ? { canonical } : undefined,
    openGraph: {
      type: "article",
      title: anime.title,
      description,
      url: canonical,
      images: image ? [image] : [],
    },
    twitter: {
      card: image ? "summary_large_image" : "summary",
      title: anime.title,
      description,
      images: image ? [image] : [],
    },
  };
}

function cleanText(value?: string) {
  return value?.trim() || "";
}

export default async function AnimePage({ params }: PageProps) {
  const { anime_id } = await params;
  const anime = await getAnime(anime_id);
  if (!anime) notFound();

  const tags = Array.from(new Set([...(anime.genres || []), ...(anime.categories || [])]))
    .map((tag) => tag.trim())
    .filter(Boolean)
    .slice(0, 20);
  const aliases = Array.from(new Set([
    anime.title_english,
    anime.title_romaji,
    anime.title_japanese,
    anime.title_hindi,
    ...(anime.alt_titles || []),
  ].map(cleanText).filter((title) => title && title !== anime.title))).slice(0, 8);
  const facts = [
    { label: "Format", value: anime.format },
    { label: "Release year", value: anime.year ? String(anime.year) : "" },
    { label: "Status", value: anime.status },
    { label: "Audio", value: anime.audio },
    { label: "Duration", value: anime.duration },
    { label: "Age rating", value: anime.age_rating },
    { label: "Studio", value: anime.studio },
  ].filter((fact) => cleanText(fact.value));
  const gallery = (anime.gallery || []).filter((item) => cleanText(item.url)).slice(0, 24);
  const seasons = (anime.seasons || []).filter((season) => Number.isFinite(season.season_no));

  return (
    <main className="anime-page">
      <header className="anime-nav">
        <a href="/" className="anime-brand" aria-label="Lexi Anime home">LEXI <span>ANIME</span></a>
        <nav aria-label="Anime navigation">
          <a href="/">Discover</a>
          <a className="anime-nav-cta" href="/app">Open Mini App <span aria-hidden="true">↗</span></a>
        </nav>
      </header>

      <article className="anime-article">
        <section className="anime-hero" aria-labelledby="anime-title">
          {anime.banner_url || anime.mobile_banner_url || anime.poster_url ? (
            <picture className="anime-backdrop-picture"><source media="(max-width: 767px)" srcSet={anime.mobile_banner_url || anime.poster_url || anime.banner_url}/><img className="anime-backdrop" src={anime.banner_url || anime.mobile_banner_url || anime.poster_url} alt="" fetchPriority="high" draggable={false} /></picture>
          ) : null}
          <div className="anime-hero-shade" />
          <div className="anime-hero-content">
            <div className="anime-poster-frame">
              <PosterImage className="anime-poster" animeId={anime.anime_id} fallbackUrl={anime.poster_url} alt={anime.title + " poster"} fetchPriority="high" />
            </div>
            <div className="anime-copy">
              <p className="anime-kicker">LEXI ANIME <span>•</span> TITLE PROFILE</p>
              <div className="anime-format-row">
                {anime.format ? <span className="anime-format">{anime.format}</span> : null}
                {anime.year ? <span>{anime.year}</span> : null}
                {anime.status ? <span>{anime.status}</span> : null}
              </div>
              <h1 id="anime-title">{anime.title}</h1>
              {aliases.length ? <p className="anime-aliases">{aliases.slice(0, 3).join(" · ")}</p> : null}
              {cleanSynopsis(anime.synopsis) ? <p className="anime-hero-summary">{cleanSynopsis(anime.synopsis)}</p> : null}
              <div className="anime-hero-actions">
                <a className="anime-primary-cta" href="/app"><span aria-hidden="true">▶</span> Explore in Lexi Anime</a>
                {anime.trailer_url ? (
                  <a className="anime-secondary-cta" href={anime.trailer_url} target="_blank" rel="noopener noreferrer">
                    Watch trailer <span aria-hidden="true">↗</span>
                  </a>
                ) : null}
              </div>
              <div className="anime-highlights" aria-label="Anime highlights">
                {anime.rating != null && anime.rating > 0 ? (
                  <span className="anime-highlight anime-rating"><span aria-hidden="true">★</span> {anime.rating.toFixed(1)} <small>/ 10</small></span>
                ) : null}
                {anime.audio ? <span className="anime-highlight"><span aria-hidden="true">♫</span> {anime.audio}</span> : null}
                {anime.studio ? <span className="anime-highlight"><span aria-hidden="true">✦</span> {anime.studio}</span> : null}
              </div>
            </div>
          </div>
          <div className="anime-hero-bottom" />
        </section>

        <div className="anime-content">
          <div className="anime-content-main">
            {cleanSynopsis(anime.synopsis) ? (
              <section className="anime-panel anime-synopsis">
                <div className="anime-section-heading">
                  <span className="anime-section-index">01</span>
                  <div><p className="anime-overline">THE STORY</p><h2>Synopsis</h2></div>
                </div>
                <p>{cleanSynopsis(anime.synopsis)}</p>
              </section>
            ) : null}

            {gallery.length ? (
              <section className="anime-panel anime-gallery-section">
                <div className="anime-section-heading">
                  <span className="anime-section-index">02</span>
                  <div><p className="anime-overline">VISUAL COLLECTION</p><h2>Gallery</h2></div>
                </div>
                <div className="anime-gallery">
                  {gallery.map((item, index) => (
                    <div className="anime-gallery-item" key={`${item.url ?? "gallery"}-${index}`}>
                      <img src={item.url} alt={item.label || anime.title + " artwork " + (index + 1)} loading="lazy" />
                      {item.label ? <span>{item.label}</span> : null}
                    </div>
                  ))}
                </div>
              </section>
            ) : null}

            {seasons.length ? (
              <section className="anime-panel anime-seasons-section">
                <div className="anime-section-heading">
                  <span className="anime-section-index">03</span>
                  <div><p className="anime-overline">SERIES COLLECTION</p><h2>Seasons</h2></div>
                </div>
                <div className="anime-seasons">
                  {seasons.map((season) => (
                    <div className="anime-season-card" key={season.season_no}>
                      <span className="anime-season-number">{String(season.season_no).padStart(2, "0")}</span>
                      <div><p>SEASON {season.season_no}</p><h3>{season.label || `Season ${season.season_no}`}</h3></div>
                      <span className="anime-season-mark" aria-hidden="true">✦</span>
                    </div>
                  ))}
                </div>
                <p className="anime-section-note">Open the Lexi Anime Mini App to explore available content for this title.</p>
              </section>
            ) : null}

            {tags.length ? (
              <section className="anime-panel anime-tags-section">
                <div className="anime-section-heading">
                  <span className="anime-section-index">04</span>
                  <div><p className="anime-overline">EXPLORE THE VIBE</p><h2>Genres & categories</h2></div>
                </div>
                <ul className="anime-tags">{tags.map((tag) => <li key={tag}>{tag}</li>)}</ul>
              </section>
            ) : null}
          </div>

          <aside className="anime-sidebar">
            <section className="anime-info-card">
              <p className="anime-overline">AT A GLANCE</p>
              <h2>Anime details</h2>
              {facts.length ? (
                <dl className="anime-facts">
                  {facts.map((fact) => (
                    <div className="anime-fact" key={fact.label}>
                      <dt>{fact.label}</dt><dd>{fact.value}</dd>
                    </div>
                  ))}
                </dl>
              ) : <p className="anime-empty">More information will be added soon.</p>}
            </section>
            {anime.title_japanese || anime.title_romaji || anime.title_hindi ? (
              <section className="anime-info-card anime-titles-card">
                <p className="anime-overline">ALSO KNOWN AS</p>
                <h2>Titles</h2>
                {anime.title_japanese ? <div><span>Japanese</span><p lang="ja">{anime.title_japanese}</p></div> : null}
                {anime.title_romaji ? <div><span>Romaji</span><p>{anime.title_romaji}</p></div> : null}
                {anime.title_hindi ? <div><span>Hindi</span><p>{anime.title_hindi}</p></div> : null}
              </section>
            ) : null}
            {anime.rating != null && anime.rating > 0 ? (
              <section className="anime-score-card">
                <span aria-hidden="true">★</span>
                <div><p>LEXI CATALOGUE RATING</p><strong>{anime.rating.toFixed(1)}<small>/10</small></strong></div>
              </section>
            ) : null}
            <a className="anime-sidebar-cta" href="/app">Discover more on Lexi Anime <span aria-hidden="true">↗</span></a>
          </aside>
        </div>

        {anime.details?.some((item) => cleanText(item.label) && cleanText(item.value)) ? (
          <section className="anime-panel anime-extra-details">
            <div className="anime-section-heading">
              <span className="anime-section-index">05</span>
              <div><p className="anime-overline">MORE TO KNOW</p><h2>Additional information</h2></div>
            </div>
            <dl className="anime-extra-grid">
              {anime.details.filter((item) => cleanText(item.label) && cleanText(item.value)).map((item, index) => (
                <div key={item.label + index}><dt>{item.label}</dt><dd>{item.value}</dd></div>
              ))}
            </dl>
          </section>
        ) : null}
      </article>
      <AnimeActions animeId={anime.anime_id} title={anime.title} firstSeason={seasons[0]?.season_no ?? 1} />

      <footer className="anime-footer">
        <a className="anime-brand" href="/">LEXI <span>ANIME</span></a>
        <p>Discover your next favourite anime.</p>
        <a href="/app">Open Mini App <span aria-hidden="true">↗</span></a>
      </footer>
    </main>
  );
}
