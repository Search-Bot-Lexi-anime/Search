# Lexi Anime migration (main branch)

## Target stack

- Frontend: TypeScript, semantic HTML5, CSS3, React and Next.js App Router.
- Backend: Go + Gin as the primary API; TypeScript/Node.js for shared contracts and supporting services.
- Telegram: mobile-first Mini App integration, theme/viewport/safe-area handling, signed initData validation.

## Compatibility rule

The current production system remains the source of truth while migration is in progress. Do not remove or rename existing Root/main.py, Frontend/index.html, Frontend/admin.html, Frontend/sw.js, api/telegram_updates_queue.py, api/revoke_invite_queue.py, MongoDB collections, environment variables, or existing API contracts until replacement parity is verified.

## Work landed

- Added an isolated Next.js App Router application under web/ with TypeScript, semantic HTML5, responsive CSS, SEO metadata, robots and sitemap.
- Added shared TypeScript catalogue/search response types and a compatibility client for the existing /api/search endpoint.
- Added a Gin service foundation under backend-go/ with explicit liveness and not-yet-ready endpoints.
- Existing production routing and deployment configuration are intentionally unchanged in this initial migration commit to keep the running bot and Mini App intact.

## Required before production cutover

1. Port and test every Flask route and all Aiogram bot handlers, callbacks, scheduled work and queue consumers.
2. Match MongoDB document shapes, indexes, authentication rules, rate limits and idempotency semantics.
3. Port the complete Mini App and owner admin experience, including Telegram theme, viewport, safe-area and BackButton behaviour.
4. Add contract, security, integration and visual regression tests against the existing implementation.
5. Configure the single production Vercel deployment for Next.js plus the compatible API runtime, then verify Telegram webhook, queues, admin CRUD, search and invite creation end-to-end.
6. Remove Python only after a verified cutover and rollback window.

## Commands

- Frontend: cd web && npm install && npm run typecheck && npm run build
- Go API: cd backend-go && go test ./... && go run ./cmd/api

The Next.js app is currently an isolated workspace; the current production entrypoint remains unchanged until deployment routing and API parity work are completed.
