# Web deployment

The repository root currently serves the existing Python/Telegram production application through the root Vercel configuration. The Python app and the Next.js app cannot both own the same Vercel project's root deployment/routing configuration in this repository: the root `vercel.json` and `main.py` currently define the production Python app, while `web/` is a separate Next.js application. Deploy Next.js as a **separate Vercel project** with Root Directory `web` (it can use a subdomain on the same domain). Keep the existing Python project alive until parity and cutover checks pass. Do not point `LEGACY_API_URL` at the Next.js origin, because that would create a rewrite loop.

## Required environment
- `LEGACY_API_URL`: origin of the currently working Python API deployment, with no `/api` suffix (for example, set the actual service origin from your deployment dashboard). Next.js rewrites same-origin `/api/*` requests to this service, avoiding browser CORS requirements.
- `GO_API_URL` (optional staged route): origin of the deployed Go API, with no path suffix. When present, only `/api/get-channel-link`, `/api/saved`, `/api/anime/:anime_id`, and owner catalogue visual save/refresh routes are routed to Go; every other API continues to use Python until full route parity is proven. Saved-title sync requires a valid Telegram Mini App session and gracefully retains browser local storage when unavailable.
- Go service environment: `MONGODB_URI`, `DATABASE_NAME=Search`, `BOT_TOKEN`, owner IDs, and `TMDB_API` if the owner visual-refresh action is enabled. Configure `WEBHOOK_SECRET` before enabling the staged `/telegram/webhook` endpoint; keep Telegram's production webhook on Python until every update type and bot handler has Go parity and the integration/smoke/rollback checks pass. It must access the existing database, and the bot must be able to create/revoke invites in configured channels.
- `NEXT_PUBLIC_SITE_URL`: the final public Next.js site origin, used for canonical metadata and sitemap URLs.

When `GO_API_URL` is configured, public `/anime/:anime_id` pages render on the server with title/synopsis metadata, and `/sitemap.xml` includes the first 100 catalogue entries. The `/manage` workspace remains `noindex`.

Do not use a guessed domain. Verify the actual deployment origin before setting these values. The Mini App and manager use the legacy API after `LEGACY_API_URL` is configured. Set `GO_API_URL` only after the Go service passes health/readiness and invite smoke tests. Do not route all APIs to Go yet: webhook, bot command and several legacy side-effect routes still run in Python.

## Telegram setup
After the new Next.js deployment is verified over HTTPS, set the Telegram Web App URL/button to its `/app` route using the bot's existing configuration process. Do not change the bot's active production menu until the new route and backend connectivity pass smoke tests.

## Local
Copy `.env.example` to `.env.local`, set the two values above, then run `npm install`, `npm run typecheck`, `npm run build`, and `npm start`.
