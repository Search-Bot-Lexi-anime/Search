# Lexi Anime Go API

Gin service with MongoDB-backed catalogue APIs. This is a compatibility implementation, not yet a production cutover replacement.

## Implemented routes
- `GET /health`: process liveness.
- `GET /ready`: MongoDB ping; stays 503 until the database is configured and reachable.
- `GET /api/animes`: catalogue listing, title/category filters, bounded pagination and legacy response headers.
- `GET /api/search`: safe MongoDB regex search fallback. It does not claim Atlas Search/RapidFuzz ranking parity.
- `GET /api/catalog-selections`: saved home sections and documented defaults.
- `GET /api/admin/access`, `GET/POST /api/admin/catalog`, `PUT/DELETE /api/admin/catalog/:anime_id`, `PUT /api/admin/catalog-selections`: owner-only catalogue management with Telegram WebApp initData HMAC validation and owner allowlist.

## Environment
- `MONGODB_URI` (required for readiness and data routes)
- `DATABASE_NAME` (defaults to `Search`)
- `BOT_TOKEN`, `OWNER_ID` / `OWNER_IDS` (required for owner routes)
- `ADDR` (defaults to `:8080`)

MongoDB uses the existing `web_anime_catalog` and `web_catalog_settings` collections. The catalogue collection name intentionally matches the legacy Python API and the migration contract; do not create or switch to a parallel catalogue collection. Public projections omit Telegram channel/chat IDs. Writes preserve the existing catalogue document fields handled by the admin form and reject non-HTTP(S) media URLs. The existing Python service remains the production API until route/side-effect parity and integration tests are complete.

## Not yet ported
Telegram invite generation/revocation, rate-limit and durable queue lifecycle, bot commands/callbacks, webhook idempotency, broadcast, poster/export generation, visual refresh, scheduled jobs, and Atlas Search/RapidFuzz score parity remain on the legacy Python implementation. Keep Python production routing active until disposable-MongoDB integration tests, Telegram API mocks, browser E2E, deployment and rollback checks pass.
