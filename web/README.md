# Web artwork rules — Posters repository is the sole poster source

The single website and Telegram Mini App frontend lives in `web/`. **Every anime poster must come from a real image stored inside [Search-Bot-Lexi-anime/Posters](https://github.com/Search-Bot-Lexi-anime/Posters), under `posters/`.** No external poster providers, MongoDB poster URL fields, TMDB, Netflix, Crunchyroll, image search, or image-proxy poster fallbacks are allowed.

## Poster rules (mandatory)

1. The canonical list of available poster files is `Posters/posters.json`; every entry must point to an existing `Posters/posters/<filename>` file. The frontend keeps a **checked-in static snapshot** in `web/src/lib/posterRepository.ts` and resolves images by exact `anime_id`. No runtime manifest API request, title guessing, URL fallback, or automatic image discovery is allowed.
2. Poster images are delivered directly from the **same Posters GitHub repository**, using its raw file-serving endpoint; this transport URL identifies a stored repository file, **not** an alternative poster-image source. Only the known repository owner, repository name and `posters/` directory may appear in poster image sources. Do not load any poster image from other websites or use old `web_anime_catalog.poster_url` values.
3. Posters on cards, home browsing, search results, saved lists, anime detail pages and owner management previews must all use `PosterImage` and the same repository-backed ID mapping. Maintain a 9:16 portrait frame. Do not mix providers for posters across screens.
4. If a poster file is missing, show the neutral local `LEXI ANIME` placeholder, **never** show a different anime image, a banner, a gallery image, or an arbitrary external poster URL. First add the exact title-matched image to the Posters repository and update its `posters.json` entry, then update the checked-in web manifest and rerun tests/build.
5. Poster uploads must be genuine, correctly attributed/authorized images for that anime. Do not invent a mismatched poster, scrape protected pages, or assume a catalogue `poster_url` is permission to redistribute a third-party image. No automatic poster crawler, replacement or refresh job.
6. The owner manager **must not request or accept poster URLs**. Poster source is fixed as `Posters repository` in Go catalogue writes; legacy `poster_url` records in MongoDB are ignored by poster rendering. Do not delete existing MongoDB records as part of UI work.

## Repository inventory (verified December 8, 2026)

- Live catalogue: **141** non-hub anime records.
- Posters repository: **140** correctly mapped image files, all present in the repository tree.
- One unfilled poster: **Black Clover: Sword of the Wizard King**, ID `black-clover-sword-of-the-wizard-king`. Until its verified image has been committed to the Posters repository and both manifest mappings updated, render only the neutral placeholder for that anime.

## Banners and galleries — separate from posters

`mobile_banner_url` and `banner_url` remain **separate manually curated catalogue fields**, not poster sources:

| Field | Purpose | Target frame | Source |
| --- | --- | --- | --- |
| Posters repository mapping | Anime cards and profile posters | 9:16 | Only `Search-Bot-Lexi-anime/Posters/posters/` |
| `mobile_banner_url` | Phone hero and anime backdrop | 3:4 to 3:5 | Manually approved catalogue banner URL |
| `banner_url` | Desktop hero and backdrop | 16:9 | Manually approved catalogue banner URL |
| `gallery[].url` | Anime gallery and artwork collection | Original aspect ratio | Manually approved catalogue gallery URL |

On screens below 768 CSS pixels use `mobile_banner_url`; on desktop use `banner_url`. Never replace a missing banner with a poster or use a banner as a missing poster. Image gallery entries should use `object-fit: contain`; poster frames should use 9:16.

For **banners and galleries only**, prioritize verified Crunchyroll/Netflix assets, then TMDB, then other authorized sources when appropriate. Preserve proper `banner_source`, `mobile_banner_source` and `gallery[].source` attributions, and manually inspect title, resolution, crop and availability before saving. These provider rules **do not apply to posters**.

## Validation and release

- Confirm every poster-manifest filename corresponds to a real file committed to Posters, and its mapped anime ID belongs to the live catalogue.
- Run `cd web && npm run typecheck && npm test && npm run build:cloudflare`.
- Run Go backend tests before deploying any catalogue validation changes.
- Update both repository manifests when adding a new poster; do not add a guessed URL or switch the UI to MongoDB `poster_url` when an image fails to load.
- GitHub source history may contain old poster URL values; those are not active frontend poster sources.
