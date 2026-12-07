# Lexi Anime Go API

Gin-based Go service with MongoDB connectivity and read-side API compatibility.

## Implemented
- `GET /health`: process liveness (does not imply dependencies are ready).
- `GET /ready`: MongoDB ping; returns 503 until a database connection is configured and healthy.
- `GET /api/animes`: MongoDB catalogue listing, category/title filters, bounded page/limit and legacy pagination headers.
- `GET /api/search`: safe MongoDB regex fallback across catalogue title aliases, category/year/format/status filters. This is deliberately labelled `mongo-regex-fallback`; it does not claim Atlas Search fuzzy-score parity.
- `GET /api/catalog-selections`: saved home sections or the same documented default selections.
- `GET /api/admin/access` and `GET /api/admin/catalog`: Telegram WebApp initData HMAC verification and configured owner allowlist.

## Environment
- `MONGODB_URI` (required for readiness and database routes)
- `DATABASE_NAME` (defaults to `Search`)
- `BOT_TOKEN` and `OWNER_ID` / `OWNER_IDS` (required for owner routes)
- `ADDR` (defaults to `:8080`)

MongoDB uses the existing `web_catalog` and `web_catalog_settings` collections and does not rewrite existing documents. Public API projections omit internal Telegram channel/chat IDs. This service is not yet a production cutover replacement: write-side catalogue CRUD, invite-link lifecycle, Telegram handlers/webhook, queue consumers, poster export and Atlas Search score parity remain on the legacy Python implementation until separately ported and regression-tested. Do not route production traffic here yet.
