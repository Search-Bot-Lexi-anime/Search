# Web deployment

The repository root currently serves the existing Python/Telegram production application through the root Vercel configuration. The Python app and the Next.js app cannot both own the same Vercel project's root deployment/routing configuration in this repository: the root `vercel.json` and `main.py` currently define the production Python app, while `web/` is a separate Next.js application. Deploy Next.js as a **separate Vercel project** with Root Directory `web` (it can use a subdomain on the same domain). Keep the existing Python project alive until parity and cutover checks pass. Do not point `LEGACY_API_URL` at the Next.js origin, because that would create a rewrite loop.

## Required environment
- `LEGACY_API_URL`: origin of the currently working Python API deployment, with no `/api` suffix (for example, set the actual service origin from your deployment dashboard). Next.js rewrites same-origin `/api/*` requests to this service, avoiding browser CORS requirements.
- `NEXT_PUBLIC_SITE_URL`: the final public Next.js site origin, used for canonical metadata and sitemap URLs.

Do not use a guessed domain. Verify the actual deployment origin before setting these values. The Mini App and manager are only connected to the legacy API after `LEGACY_API_URL` is configured.

## Telegram setup
After the new Next.js deployment is verified over HTTPS, set the Telegram Web App URL/button to its `/app` route using the bot's existing configuration process. Do not change the bot's active production menu until the new route and backend connectivity pass smoke tests.

## Local
Copy `.env.example` to `.env.local`, set the two values above, then run `npm install`, `npm run typecheck`, `npm run build`, and `npm start`.
