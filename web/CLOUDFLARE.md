# One shared Cloudflare frontend

The website and Telegram Mini App are the same `web/` application and the same Cloudflare Worker deployment. Existing `/`, `/app`, `/anime/:anime_id`, `/manage`, robots and sitemap routes are retained. Next.js rendering and the same-origin `/api/*` pass-through are frontend delivery; all database access, bot handlers, business rules and authorization stay in the Vercel Go backend.

## Existing Cloudflare Workers Builds project

Connect the existing Worker to `Search-Bot-Lexi-anime/Search`, branch `main`, root directory `web`. Do not create a second Worker for Telegram. The existing Worker name and public domain must be taken from its dashboard, not guessed.

Use Node 24.23.0 (`.node-version` is supplied).

- Build command: `npm run build:cloudflare`
- Deploy command: `npm run deploy:cloudflare`
- The frontend is built with the pinned OpenNext adapter and Cloudflare Vite plugin, then deployed through `cf deploy --prebuilt`. No Vercel frontend or Node server process is needed on Cloudflare.

Set plain-text **Build variables**:

| Name | Value |
|---|---|
| `GO_API_URL` | `https://search-searchbot0.vercel.app` |
| `NEXT_PUBLIC_SITE_URL` | The existing frontend's HTTPS origin, with no `/app` or other path |
| `CLOUDFLARE_WORKER_NAME` | The exact existing Worker name, not its URL |

Set the same `GO_API_URL` and `NEXT_PUBLIC_SITE_URL` under runtime Variables and Secrets. The checked-in Cloudflare config packages these two public bindings from the build environment, so runtime-only dashboard edits are insufficient: rebuild after a value changes. `CLOUDFLARE_WORKER_NAME` is a build/deploy input, not a runtime application binding.

The deploy preflight refuses missing target information and credential-bearing or non-HTTPS origins. A build without a Worker-name override is useful for local testing, but the deployment command requires the real existing name.

Do **not** add `BOT_TOKEN`, `WEBHOOK_SECRET`, `MONGODB_URI`, `DATA_CHANNEL`, `OWNER_ID`, `CRON_SECRET`, or `TMDB_API` to this frontend. Do not prefix backend secrets with `NEXT_PUBLIC_`. Cloudflare's connected build system supplies its own deployment authentication; do not put a Cloudflare API token in client code or chat. `LEGACY_API_URL` remains only an explicit emergency rollback option and should not be configured during Go cutover.

## Validation

Run `npm run typecheck`, `npm test`, `npm run build:cloudflare`, then `npm run preview:cloudflare`. The latter runs the built artifact in the Workers runtime. Check homepage, `/app`, all catalogue pages, search, saved titles, detail pages, posters and backdrops. `/api/admin/catalog` must reject an unauthenticated request. Owner requests forward Telegram initData unchanged to Go for HMAC verification.

The backend production alias must return JSON to an anonymous HTTPS client, not a Vercel login HTML page. Preview deployments can remain protected. Posters continue using the existing public Posters manifest; banners and gallery assets keep TMDB and the existing legitimate fallback sources.

Cloudflare account deployment and actual Telegram WebView verification are separate release gates. A local Worker build or simulation does not prove the public Cloudflare URL is deployed.

## Existing `search` Worker settings (December 2026)

The existing Worker is `search` at `https://search.sharebot33029.workers.dev`.
Its Production dashboard currently exposes `GO_API_URL` and `WEB_APP_URL`, not `NEXT_PUBLIC_SITE_URL` or `CLOUDFLARE_WORKER_NAME`.
The checked-in config therefore uses the existing Worker name `search` by default and accepts `WEB_APP_URL` as the canonical frontend origin when `NEXT_PUBLIC_SITE_URL` is absent. `GO_API_URL` must still point to the Go Vercel production alias. Both values are validated before deploy.
Do not delete the Python rollback files until the Telegram webhook cutover and live bot replies have been verified.
