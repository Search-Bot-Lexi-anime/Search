# One shared Cloudflare frontend

The website and Telegram Mini App are the same `web/` application and the same Cloudflare Worker deployment. Existing `/`, `/app`, `/anime/:anime_id`, `/manage`, robots and sitemap routes are retained. Next.js rendering and the same-origin `/api/*` pass-through are frontend delivery; all database access, bot handlers, business rules and authorization stay in the Vercel Go backend.

## Verified 2026-12-07 build failure and corrected deployment

The Cloudflare build log confirms `npm run build` succeeded and the automatic OpenNext adapter generated `.open-next/worker.js` and `.open-next/assets`. The dashboard deploy command `npx wrangler deploy` then failed with **Missing entry-point to Worker script or to assets directory** because the repository had no `wrangler.jsonc`.

The committed `web/wrangler.jsonc` now explicitly selects the existing `search` Worker, the actual generated OpenNext worker entrypoint and static assets. `keep_vars: true` preserves the existing Cloudflare dashboard `GO_API_URL` and `WEB_APP_URL` values during Wrangler deployment.

**Existing Cloudflare Workers Builds settings (Root Directory `web`):**

- Build command: `npm run build` (the outer command runs OpenNext; when OpenNext invokes `npm run build` internally, a phase guard runs `next build` instead, preventing recursion).
- Deploy command: `npx wrangler deploy` (now explicitly configured via `wrangler.jsonc`).
- Keep build and deploy commands exactly `npm run build` and `npx wrangler deploy`; the build performs one Next.js compilation and produces the required Worker files.
- No new Worker is needed, and no backend secret belongs in Cloudflare.

The same guarded build script is exposed as `npm run build:cloudflare` for CI. Keep `npx wrangler deploy` as the Cloudflare dashboard deploy command.\n\nThe app's public `/api/*` rewrite uses the known Go production origin as fallback when Cloudflare only supplies `GO_API_URL` at runtime (instead of also at build time). After the next successful Worker deployment verify `/`, `/app`, and `/api/search?q=naruto` before assigning the Mini App menu.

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
