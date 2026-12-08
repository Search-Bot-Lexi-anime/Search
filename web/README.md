# Web artwork rules

This folder contains the web frontend. Artwork shown by the frontend comes from the fixed image URLs stored on each anime record in the `Search.web_anime_catalog` collection.

## Fixed catalogue assets

Every anime record must keep all three of these fixed URLs populated. Store source attribution in `poster_source`, `mobile_banner_source`, and `banner_source`; gallery entries store `gallery[].source`.

| Field | Purpose | Target frame |
| --- | --- | --- |
| `poster_url` | Poster used in cards and the anime profile | 9:16 portrait (or as close as the available original allows) |
| `mobile_banner_url` | Phone hero and phone anime-page backdrop | 3:4 to 3:5 portrait |
| `banner_url` | Desktop hero and desktop anime-page backdrop | 16:9 landscape |

Do not substitute a poster for a landscape banner when a suitable banner exists. Keep the mobile and desktop banner URLs as separate fixed assets. The homepage hero and the anime detail backdrop must both use the same responsive rule: mobile source below 768 CSS pixels, desktop source at 768 CSS pixels and above.

The display layer may crop with `object-fit: cover` to fit the intended frame; it must not change which artwork is assigned to the record. Posters should use a 9:16 frame. Gallery images should preserve the image's full content with `object-fit: contain`.

## Source priority

Choose each poster, banner and gallery image independently in this order:

1. **Primary providers: Crunchyroll and Netflix** — both are the first-choice tier. Use whichever has the best publicly accessible, title-matched asset. If both are available, choose the one with the best match and image quality.
2. **TMDB** — use only when no suitable Crunchyroll or Netflix asset is available.
3. **Other platforms** — final fallback when neither the primary providers nor TMDB has a suitable asset.

Do not label an image as Crunchyroll or Netflix solely because the anime streams there. The image itself must be attributable to that source (for example, an official provider asset or a provider-published key visual). Record source attribution and a useful label for every gallery entry using `gallery[].source` and `gallery[].label`. Use the corresponding `*_source` field for the poster and each banner. Never invent a provider attribution.

Only use publicly accessible, authorized image references. Do not scrape provider sites, call undocumented/private endpoints, reuse session cookies, or bypass access controls.

## Source attribution fields

The catalogue stores provenance separately for each fixed asset:

- `poster_source` for `poster_url`.
- `mobile_banner_source` for `mobile_banner_url`.
- `banner_source` for `banner_url`.
- `gallery[].source` for each gallery image.

When an image is delivered through an image proxy such as `wsrv.nl`, attribute it to the underlying image URL in the proxy's `url` parameter, not to the proxy. Use a provider name only when the asset's origin is actually attributable to that provider. Otherwise record the actual third-party host as an `Other (...)` source. Streaming availability alone is never proof of image origin.

The source fields record provenance; they do not certify that an image has passed the manual title, composition, ratio or quality review. Do not mark an asset as manually verified until the image itself has been inspected.


## Manual curation only

Artwork is fixed catalogue data, not a runtime discovery task.

- Select and verify the image for the exact anime title before saving its URL.
- Check the artwork itself, title match, image role, crop suitability and source attribution manually.
- Save the final URL directly in the anime record. Keep all three required URL fields populated.
- Do not add a scheduled refresh, automatic image search, provider crawler, runtime manifest lookup, automatic source fallback or fallback discovery process. The owner manager must only save URLs and source labels entered by a human.
- A failed image URL must be corrected by manually replacing the stored URL; do not silently search for another asset at runtime.

The `Search-Bot-Lexi-anime/Posters` repository is retired as an artwork source. Do not read its manifest or depend on it for posters. Posters are read from the anime record's `poster_url`, just like the two banner URLs. The `PosterImage` component does not fetch a manifest or contact the Posters repository.

## Responsive rendering

The homepage featured hero and both anime detail views use a `<picture>` source:

- Phone layout: `mobile_banner_url` (3:4–3:5).
- Desktop / high-width layout: `banner_url` (16:9).

The same record URLs are used on the homepage and detail backdrop so the artwork does not switch to a different title-specific image between views.

## Current catalogue note

The catalogue currently contains 141 non-hub anime records. Before calling an artwork pass complete, verify all 141 records individually: 141 posters, 141 phone banners and 141 desktop banners (423 fixed image URLs total). A populated URL or a ratio-shaped delivery URL alone is not proof that its artwork was visually checked.
