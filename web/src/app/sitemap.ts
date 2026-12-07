import type { MetadataRoute } from "next";

export const revalidate = 3600;

type SitemapAnime = { anime_id: string; updated_at?: string | Date };

export default async function sitemap(): Promise<MetadataRoute.Sitemap> {
  const siteUrl = process.env.NEXT_PUBLIC_SITE_URL || process.env.WEB_APP_URL || 'https://search.sharebot33029.workers.dev';
  if (!siteUrl) return [];
  const base = siteUrl.replace(/\/+$/, "");
  const routes: MetadataRoute.Sitemap = [
    { url: base, lastModified: new Date(), changeFrequency: "weekly", priority: 1 },
    { url: base + "/app", changeFrequency: "daily", priority: 0.8 },
  ];
  const apiOrigin = (process.env.GO_API_URL || "").replace(/\/+$/, "");
  if (!apiOrigin) return routes;
  try {
    const response = await fetch(apiOrigin + "/api/animes?page=1&limit=100", {
      headers: { Accept: "application/json" },
      next: { revalidate: 3600 },
    });
    if (!response.ok) return routes;
    const rows = (await response.json()) as SitemapAnime[];
    for (const anime of rows) {
      if (!anime?.anime_id) continue;
      const parsed = anime.updated_at ? new Date(anime.updated_at) : null;
      routes.push({
        url: base + "/anime/" + encodeURIComponent(anime.anime_id),
        lastModified: parsed && !Number.isNaN(parsed.getTime()) ? parsed : undefined,
        changeFrequency: "monthly",
        priority: 0.65,
      });
    }
  } catch {
    // Keep the public root sitemap available if the Go API is temporarily offline.
  }
  return routes;
}
