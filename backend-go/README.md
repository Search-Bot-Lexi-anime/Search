# Lexi Anime Go API

Gin service with MongoDB-backed catalogue APIs. This is a compatibility implementation, not yet a production cutover replacement.

## Implemented routes
- `GET /health`: process liveness.
- `GET /ready`: MongoDB and Telegram configuration check; stays 503 until both `MONGODB_URI` and `BOT_TOKEN` are configured and MongoDB is reachable.
- `GET /api/animes`: catalogue listing, title/category filters, bounded pagination and legacy response headers.
- `GET /api/anime/:anime_id`: public single-title detail endpoint used by server-rendered SEO pages.
- `GET /api/search`: Atlas Search fuzzy autocomplete using the `lexi_anime_search` index, with a typo-tolerant Levenshtein-based local fallback when the index is unavailable. Its ranking is not an exact RapidFuzz WRatio match.
- `GET /api/catalog-selections`: saved home sections and documented defaults.
- `GET/PUT /api/saved`: Telegram-authenticated cloud saved-title sync, with catalogue ID validation and a 1,000-title cap.
- `POST /api/get-channel-link`: Telegram WebApp identity/IP rate limiting, single-use 60-second invite creation, durable MongoDB record, and automatic revocation sweeper that recovers overdue links after restarts.\n- `POST /telegram/webhook`: staged Telegram secret-token validation, durable update claims/idempotency, retryable processing leases, and immediate revocation for tracked invite links on join-request/member updates. This endpoint intentionally is not routed from production until full bot-handler parity is complete.
- `GET /api/admin/access`, `GET/POST /api/admin/catalog`, `PUT/DELETE /api/admin/catalog/:anime_id`, `PUT /api/admin/catalog-selections`: owner-only catalogue management with Telegram WebApp initData HMAC validation and owner allowlist.
- `PUT /api/admin/catalog/:anime_id/visuals`: save a manually curated gallery (10–40 unique HTTP(S) images).
- `POST /api/admin/catalog/:anime_id/refresh-visuals`: title-verified TMDB artwork refresh for poster, banner, logo, portrait mobile artwork and gallery. Requires `TMDB_API`; refuses to overwrite artwork if no confident Japanese/Chinese animation match is found.

## Environment
- `MONGODB_URI` (required for readiness and data routes)
- `DATABASE_NAME` (defaults to `Search`)
- `BOT_TOKEN` (required for invite creation/revocation and owner routes), `OWNER_ID` / `OWNER_IDS` (required for owner routes), `WEBHOOK_SECRET` (required to authenticate the staged `/telegram/webhook` endpoint), `TMDB_API` (required only for provider-backed artwork refresh)
- `ADDR` (defaults to `:8080`)

MongoDB uses the existing `web_anime_catalog` and `web_catalog_settings` collections. The catalogue collection name intentionally matches the legacy Python API and the migration contract; do not create or switch to a parallel catalogue collection. Public projections omit Telegram channel/chat IDs. Writes preserve the existing catalogue document fields handled by the admin form and reject non-HTTP(S) media URLs. The existing Python service remains the production API until route/side-effect parity and integration tests are complete.

## Not yet ported
Bot commands/callbacks, owner settings, webhook delivery for the full update set, queue processing for bot commands, broadcast, poster/export generation, scheduled jobs, and Atlas Search/RapidFuzz score parity remain on the legacy Python implementation. Go now has an isolated, tested join-event webhook slice, but it is not a replacement for the complete Aiogram dispatcher. Invite creation and time-based revocation are now implemented in Go; Python remains the active webhook/bot owner and can still revoke links when join updates arrive. Keep Python production routing active until disposable-MongoDB integration tests, Telegram API mocks, browser E2E, deployment and rollback checks pass.
