// This is the same public manifest used by the legacy frontend. Never use it
// for banners, backdrops, logos or gallery assets.
export const POSTER_MANIFEST_URL = "https://raw.githubusercontent.com/Search-Bot-Lexi-anime/Posters/main/posters.json";
export type PosterManifest = { version: number; base_url: string; posters: Record<string, string> };

export function posterSources(manifest: unknown, animeId: string, fallback?: string): string[] {
  const result: string[] = [];
  if (manifest && typeof manifest === "object") {
    const m = manifest as Partial<PosterManifest>;
    const file = m.posters && Object.hasOwn(m.posters, animeId) ? m.posters[animeId] : undefined;
    if (m.version === 1 && typeof m.base_url === "string" && typeof file === "string" &&
        file !== "" && !/[\\/\u0000-\u001f]/.test(file) && file !== "." && file !== "..") {
      try {
        const base = new URL(m.base_url);
        const match = /^\/gh\/Search-Bot-Lexi-anime\/Posters@([A-Za-z0-9._-]+)\/posters\/$/.exec(base.pathname);
        if (base.protocol === "https:" && base.hostname === "cdn.jsdelivr.net" && !base.port &&
            !base.username && !base.password && !base.search && !base.hash && match) {
          result.push(new URL(encodeURIComponent(file), base).href);
          // Same repository, revision and filename; no guessed title-to-file mapping.
          result.push(`https://raw.githubusercontent.com/Search-Bot-Lexi-anime/Posters/${match[1]}/posters/${encodeURIComponent(file)}`);
        }
      } catch { /* Keep the existing catalogue fallback when the manifest is invalid. */ }
    }
  }
  if (fallback) result.push(fallback);
  return Array.from(new Set(result));
}

export function createPosterManifestLoader(fetcher: typeof fetch = fetch) {
  let pending: Promise<unknown> | undefined;
  let expires = 0;
  return function load(): Promise<unknown> {
    if (pending && Date.now() < expires) return pending;
    expires = Date.now() + 10 * 60_000;
    pending = (async () => {
      const controller = new AbortController();
      const timer = setTimeout(() => controller.abort(), 3000);
      try {
        const response = await fetcher(POSTER_MANIFEST_URL, { signal: controller.signal, cache: "default", headers: { Accept: "application/json" } });
        if (!response.ok) throw new Error("Poster manifest unavailable");
        return await response.json() as unknown;
      } catch {
        expires = Date.now() + 60_000;
        return null;
      } finally { clearTimeout(timer); }
    })();
    return pending;
  };
}

export const loadPosterManifest = createPosterManifestLoader();
