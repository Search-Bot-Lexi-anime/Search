# Frontend deployment (Cloudflare)

`web/` is the **only frontend** for the public website and Telegram Mini App. It is built and deployed as one Cloudflare Worker. The API, bot, MongoDB, owner authentication and queue processing live in the **Go backend**, not in Cloudflare or a separate Python service.

## Connection

- `GO_API_URL`: the Go production API origin, normally `https://search-searchbot0.vercel.app`, without an `/api` suffix.
- `NEXT_PUBLIC_SITE_URL` (or the existing `WEB_APP_URL` fallback): public Cloudflare origin used for canonical metadata.
- Do not put bot tokens, MongoDB connection strings or other backend secrets into frontend build/runtime variables.

`web/next.config.ts` forwards same-origin `/api/*` to the configured Go origin. There is no Python fallback. See `CLOUDFLARE.md` for existing Worker build commands and deployment checks.

## Release checks

From `web/`, run `npm install --no-audit --no-fund`, `npm run typecheck`, `npm test`, and `npm run build:cloudflare`. After deployment, verify `/`, `/app`, an anime detail page, and `/api/search?q=naruto` against the existing Cloudflare Worker origin. The backend deploys separately and manually from Vercel project `search`.

Do not remove or migrate production MongoDB records as part of frontend or repository cleanups.
