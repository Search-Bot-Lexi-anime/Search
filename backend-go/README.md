# Lexi Anime Go backend

The Go migration target for the existing Python/Aiogram bot and Flask API. The migration is in progress. Python remains the production entrypoint until remaining commands, side effects, deployment routing and parity checks are complete.

## Current implementation

- Gin API: health/readiness, catalogue listing/detail/search, home selections, saved-title sync, owner catalogue CRUD, visuals and TMDB refresh.
- Telegram webhook: secret-token validation, durable update claims/idempotency, dispatch for messages, edited messages, channel posts and callback queries, plus invite revocation on join-request/member events.
- Bot commands: `/start`, `/commands`, `/settings`, `/add`, `/show`, `/broadcast`, `/pbroadcast`, `/setstart`.
- Owner add flow: collect aliases, reject existing aliases, copy original post to the configured data channel, set fixed button URL, persist the legacy `anime` record.
- Saved anime management: pagination/detail navigation and saved post delivery.
- Result buttons: fixed/custom button rendering and settings input.
- Broadcasts: persistent MongoDB jobs, active-user fan-out, optional pinning, chunked progress and retries.
- Share: `/share <destination_chat_id>` validates that the owner and bot are admins, then copies saved anime posts in resumable batches through the Vercel worker.
- Search: NFKC query normalization, word-coverage filtering, edit ratio, token-sort and partial-ratio scoring. This is an approximation, not exact RapidFuzz parity.
- Vercel worker endpoint: `GET /internal/worker` is authenticated with `CRON_SECRET`; the adjacent `vercel.json` schedules it each minute to sweep invite revocations and process broadcast batches.

## Remaining migration work

- `/share` uses an explicit destination chat ID for now; the legacy Telegram chat picker UX still needs porting.
- Poster/image archive exports, asset refresh commands and chunked progress state.
- Remaining owner UI/callback parity, including full start-message media/buttons, record replacement and fixed-link edit flows.
- Exact RapidFuzz `WRatio`/ratio/token-sort semantics and complete web-catalog alias enrichment.
- Full Telegram update coverage, legacy user migration and persistent session compatibility.
- Vercel project cutover: set the project root directory to `backend-go/cmd/api`, select Go, verify `CRON_SECRET`, and update the frontend API base URL only after parity is complete.
- MongoDB integration tests, Telegram API mocks, browser E2E, deployment verification and rollback checks.

## Vercel deployment

The `backend-go/cmd/api` directory is a self-contained Go backend module with its own `go.mod` and `main.go`. Vercel can deploy it as a Go backend when that directory is selected as the project root. The process listens on Vercel's `PORT` variable.

Configure these project environment variables:
- `MONGODB_URI`, `DATABASE_NAME`
- `BOT_TOKEN`, `WEBHOOK_SECRET`, `OWNER_ID` / `OWNER_IDS`
- `DATA_CHANNEL`, `TMDB_API`
- `CRON_SECRET` (required by the scheduled worker)
- `WEB_APP_URL` where used by the Mini App

The Go service reuses the legacy `anime`, `users`, `bot_settings`, `web_anime_catalog`, `web_active_links` and webhook collections. Do not create parallel collections for the same records.