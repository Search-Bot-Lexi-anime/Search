export type AnimeSeason = { season_no: number; label?: string };
export type AnimeSummary = { anime_id: string; title: string; alt_titles?: string[]; poster_url?: string; banner_url?: string; synopsis?: string; year?: number; status?: string; categories?: string[]; genres?: string[]; seasons?: AnimeSeason[] };
export type SearchResponse = { query: string; results: AnimeSummary[]; total: number; engine: string; has_more: boolean };
const apiBase = (process.env.NEXT_PUBLIC_LEGACY_API_URL || "").replace(/\\/$/, "");
export async function searchAnime(query: string, signal?: AbortSignal): Promise<SearchResponse> {
  const url = new URL(apiBase + "/api/search", typeof window === "undefined" ? "http://localhost" : window.location.origin);
  url.searchParams.set("q", query);
  const response = await fetch(url, { signal, headers: { Accept: "application/json" }, cache: "no-store" });
  if (!response.ok) throw new Error(`Anime search failed (${response.status})`);
  return response.json() as Promise<SearchResponse>;
}
