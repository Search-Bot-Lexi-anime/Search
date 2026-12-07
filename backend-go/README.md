# Lexi Anime Go backend

This is the Go migration target for the existing Python/Aiogram bot and Flask API. The migration is in progress; the Python service remains the production entrypoint until all routes, Telegram update types, side effects, scheduled work, and deployment routing have been ported.

## Current Go API

- Health/readiness: `GET /health`, `GET /ready`.
- Public catalogue: `GET /api/animes`, `GET /api/anime/:anime_id`, `GET /api/search`, `GET /api/catalog-selections`.
- Mini App: `GET/PUT /api/saved`, owner access and catalogue CRUD, visual curation and TMDB refresh.
- Channel invite: `POST /api/get-channel-link`, rate limited and backed by persisted invite records and revocation worker.
- Telegram webhook: validates Telegram's secret token and persists update claims for idempotent processing.
- Telegram update dispatch: messages, edited messages, channel posts and callback queries now enter the Go bot dispatcher; join-request/member updates continue to revoke tracked single-use invite links.
- Initial bot commands: `/start`, `/commands`, `/settings`, `/add`, `/show`; saved-title delivery uses the existing `anime` collection.
- Owner flows: add-title aliases and forwarded data-channel post persistence; saved-title pagination/detail navigation.
- Broadcast: `/broadcast` and `/pbroadcast` create persistent MongoDB jobs. A worker copies the source message to active users and optionally pins it, persisting recipient progress for chunked retries.

## Remaining migration work

- Full Aiogram parity for every command, callback and input state, including all start-message media/button options, result-button settings, anime replacement/link editing, and complete owner UI cleanup.
- `/share` destination selection, permissions, export jobs and resumable delivery.
- Poster/image archive exports, asset refresh workflows and their chunking/progress state.
- Exact Python RapidFuzz `WRatio`/ratio/token-sort scoring and alias enrichment parity. The current Go matcher is a basic fallback, not a ranking-equivalent replacement.
- Full webhook update coverage and exact legacy user/session migration behaviour.
- Replace process-local background worker assumptions with Vercel-compatible durable queue/scheduled execution. A worker goroutine inside a conventional server process is not a reliable Vercel Function scheduler.
- Vercel Go Function routing/build configuration for the Go API and Telegram webhook, while preserving the existing frontend/static routes.
- MongoDB integration tests, Telegram API mock tests, browser E2E and deployment verification.

## Environment

- `MONGODB_URI` and `DATABASE_NAME` (defaults to `Search`).
- `BOT_TOKEN`, `WEBHOOK_SECRET`, `OWNER_ID` / `OWNER_IDS`.
- `DATA_CHANNEL` for saved Telegram posts and bot delivery.
- `TMDB_API` for provider-backed visual refresh.
- `ADDR` for the standalone server (defaults to `:8080`).

The Go code deliberately reuses the legacy `anime`, `users`, `bot_settings`, `web_anime_catalog`, `web_active_links` and webhook collections. Do not create parallel collections for the same records.