# Lexi Anime migration (main branch)

## Target architecture
- web/: Next.js App Router, React, TypeScript, responsive HTML5/CSS3, public SEO site and Telegram Mini App.
- backend-go/: Go + Gin API, MongoDB driver, Telegram Bot API integration and durable worker processes.
- backend-ts/: TypeScript/Fastify supporting services and shared runtime contracts.

## Existing production data and contracts
- MongoDB database defaults to Search; catalogue collection: web_anime_catalog.
- Home selections: web_catalog_settings, _id=home_sections.
- Invite rate limits: web_invite_rate_limits; active links: web_active_links.
- Telegram webhook idempotency: telegram_webhook_updates.
- Public routes: GET /api/search, GET /api/animes, GET /api/catalog-selections, POST /api/get-channel-link.
- Owner routes: GET /api/admin/access, GET/POST /api/admin/catalog, PUT/DELETE /api/admin/catalog/:anime_id, GET/PUT /api/admin/catalog-selections.
- Owner auth uses Telegram WebApp initData HMAC and configured owner IDs.

## Implemented workspace features
- Next.js public SEO landing page, robots and sitemap.
- Telegram theme/viewport/safe-area bridge.
- React/Next Mini App at /app: catalogue, search, home sections, saved list, detail view, trailer links, Telegram watch-link request and pagination.
- React/Next catalogue manager at /manage.
- Same-origin Next.js `/api/*` proxy to the existing Python backend via `LEGACY_API_URL`, plus separate web/Go/TS container build definitions and deployment instructions.
- Go/Gin MongoDB connection/readiness, catalogue listing/search fallback, home selections, signed owner access and catalogue admin CRUD/selections. Go reads and writes the same `web_anime_catalog` collection as the existing Python backend.
- Fastify/Zod validation-only supporting service and shared TypeScript contracts.
- CI for Go tests/vet, Next.js and TS typecheck/build, and legacy Python syntax.

## Known compatibility gaps — no production cutover yet
1. Go search is a regex fallback, not Atlas Search fuzzy-score or RapidFuzz parity.
2. Go has not ported POST /api/get-channel-link, Telegram invite creation/revocation, durable queue worker, rate-limit TTL semantics, or Telegram bot commands/callbacks.
3. Go has not ported webhook processing/idempotency, broadcast, poster/export generation, scheduled tasks, visual refresh endpoints or every legacy API.
4. The Next Mini App and manager require `LEGACY_API_URL` at Next.js build/deploy time; Next.js rewrites same-origin `/api/*` requests to the existing Python service. Verify the real production origin and Telegram Web App URL before deploying.
5. Mini App saved titles currently use browser localStorage; cross-device/cloud sync is not implemented.
6. MongoDB integration tests against disposable MongoDB and browser end-to-end tests are still required.
7. Production routing, env vars, webhook, worker deployment, domain, smoke tests and rollback have not been configured or verified.

## Safe cutover rule
Do not delete or route away from Python until every API, bot handler, queue, database side effect and UI workflow has documented parity, integration/E2E tests pass, and production smoke/rollback checks are complete. Green compile/build is not proof of behaviour parity.
