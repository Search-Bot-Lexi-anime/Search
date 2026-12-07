# Lexi Anime migration (main branch)

## Target architecture
- `web/`: Next.js App Router, React, TypeScript, responsive semantic HTML5/CSS3, public SEO pages and Telegram Mini App.
- `backend-go/`: Go + Gin API, MongoDB driver, Telegram invite operations and durable time-based workers.
- `backend-ts/`: TypeScript/Fastify supporting service and shared runtime contracts.
- Legacy Python/Aiogram remains the active Telegram command, callback and webhook processor until its complete handler set is ported and parity-tested.

## Existing production data and contracts
- MongoDB database defaults to `Search`; catalogue collection: `web_anime_catalog`.
- Home selections: `web_catalog_settings`, `_id=home_sections`.
- Invite rate limits: `web_invite_rate_limits`; active links: `web_active_links`.
- Telegram webhook idempotency: `telegram_webhook_updates`.
- Public routes: `GET /api/search`, `GET /api/animes`, `GET /api/anime/:anime_id`, `GET /api/catalog-selections`, `POST /api/get-channel-link`, `GET/PUT /api/saved`.
- Owner routes: `GET /api/admin/access`, `GET/POST /api/admin/catalog`, `PUT/DELETE /api/admin/catalog/:anime_id`, `PUT /api/admin/catalog-selections`, `PUT /api/admin/catalog/:anime_id/visuals`, `POST /api/admin/catalog/:anime_id/refresh-visuals`.
- Owner auth uses Telegram WebApp initData HMAC and configured owner IDs.

## Implemented workspace features
- Next.js public landing page, per-anime server-rendered SEO pages, metadata, robots and catalogue-backed sitemap.
- Telegram theme/viewport/safe-area bridge.
- React/Next Mini App at `/app`: catalogue, Atlas-backed search API, home sections, saved list, detail view, trailer links, Telegram watch-link request and pagination.
- Saved titles retain localStorage support and optionally sync across Telegram devices through the authenticated Go API.
- React/Next catalogue manager at `/manage`.
- Same-origin Next.js proxy to Python via `LEGACY_API_URL`; optional staged Go routing via `GO_API_URL` for invite creation, cloud saved titles, public anime details and owner-managed visual-gallery save/refresh only.
- Go/Gin MongoDB connection/readiness, catalogue listing, Atlas Search fuzzy autocomplete with typo-tolerant local fallback, home selections, signed owner access, catalogue CRUD/selections, owner-managed visual gallery updates, title-verified TMDB artwork refresh, Telegram invite generation, per-user/IP rate limiting, active-link persistence and restart-safe revocation sweeper.
- Go reads and writes the same `web_anime_catalog` collection as the existing Python backend.
- Fastify/Zod validation-only supporting service and shared TypeScript contracts.
- CI for Go tests/vet, Next.js and TypeScript typecheck/build, and legacy Python syntax.

## Remaining parity work — no production cutover yet
1. Atlas Search fuzzy autocomplete and a typo-tolerant local Levenshtein fallback are implemented in Go. The fallback is not an exact Python RapidFuzz WRatio match.
2. Go invite creation and scheduled revocation are implemented. Kitsu/Jikan visual fallback discovery is also ported to Go with title verification. A staged Go Telegram webhook slice now validates Telegram's secret token, claims update IDs durably with retry leases, and revokes tracked invite links for join-request/member updates. It is not connected to production routing; Python remains the active webhook and full update processor.
3. Telegram bot commands/callbacks, owner settings workflows, broadcasts, poster/export generation, full webhook/queue delivery, and remaining legacy side-effect endpoints are not yet ported to Go/TypeScript. The isolated Go join-event webhook path is staged and tested but is deliberately not routed in production. Manual gallery saves and TMDB + Kitsu/Jikan title-verified visual refresh are available in Go.
4. The TypeScript/Fastify service remains a validation foundation; it is not yet a production event/queue processor.
5. Set the actual deployment origins: `LEGACY_API_URL` for all remaining Python routes, `GO_API_URL` for the explicitly staged Go route groups, and `NEXT_PUBLIC_SITE_URL` for canonical SEO URLs. Do not point either API origin at the Next.js site itself.
6. MongoDB integration tests against disposable MongoDB, Telegram API mock tests and browser end-to-end tests are still required.
7. Production routing, environment variables, webhook, worker deployment, domain, smoke tests and rollback have not been configured or verified.

## Safe cutover rule
Do not delete or route away from Python until every bot handler, API, queue, database side effect and UI workflow has documented parity, integration/E2E tests pass, and production smoke/rollback checks are complete. Green compile/build is not proof of behavioural parity.
