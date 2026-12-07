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

## Telegram bot parity still in progress — no production cutover
1. Go Telegram webhook dispatches messages, edited messages, channel posts, callbacks, join requests and member updates; it has persistent idempotency/retry leases.
2. Ported commands: `/start`, `/commands`, `/settings`, `/add`, `/show`, `/broadcast`, `/pbroadcast`, `/setstart`, and `/share <destination_chat_id>`. Broadcast/share jobs are persisted and checkpointed.
3. Still missing: legacy `/share` chat-picker UX; `/exportposters`, `/exportassets`, and full-catalogue `/refreshassets`; remaining owner UI/callback parity; start-message media/buttons/about settings; anime replacement and fixed-link editing; exact RapidFuzz and alias-enrichment parity; legacy session/user compatibility and all Telegram update types.
4. Search matching currently uses NFKC normalization, word coverage, edit ratio, token-sort and partial-ratio scoring. It is not an exact RapidFuzz WRatio implementation.
5. Go's bot handlers still need Telegram API mocks and end-to-end parity tests against the legacy bot before cutover.

## Vercel Go test project
- A separate Vercel project named `search-go-api` has been created and configured with Framework `go` and Root Directory `backend-go/cmd/api`. The existing `search` project remains Flask and continues to serve the current production app.
- The Go project has not yet been deployed: the current team has hit Vercel's free daily deployment API quota. The initial deployment was also rejected because the previous every-minute Cron schedule exceeded the Hobby plan's daily-Cron allowance.
- The Go project's Cron schedule is now once daily so the deployment configuration is plan-compatible. This is only a fallback schedule; frequent durable job processing requires an appropriate Vercel plan/worker architecture.
- Before the Go project can run the bot, add these environment variables to `search-go-api`: `BOT_TOKEN`, `MONGODB_URI`, `DATABASE_NAME`, `OWNER_ID`, `WEBHOOK_SECRET`, `DATA_CHANNEL`, `CRON_SECRET`, `TMDB_API`, and `WEB_APP_URL`. Copy the existing values from the current `search` project securely in Vercel; secret values are not stored in this repository.
- Do not change the Telegram webhook or production domain until the Go deployment is READY, required environment variables are present, and webhook smoke tests pass.

## Remaining production work
1. Complete the missing Telegram handlers and callback/settings parity above.
2. Complete exact search parity and migrate any remaining Python API/queue side effects.
3. Add MongoDB integration tests against disposable MongoDB, Telegram API mock tests and browser end-to-end tests.
4. Deploy and test the Go backend on its separate preview project, configure the Telegram webhook for a test bot, and verify commands, callbacks, invite creation/revocation, broadcasts and saved posts.
5. Only after successful parity tests, switch production routing/webhook and retain a rollback path to the Flask project.

## Safe cutover rule
Do not delete or route away from Python until every bot handler, API, queue, database side effect and UI workflow has documented parity, integration/E2E tests pass, and production smoke/rollback checks are complete. Green compile/build is not proof of behavioural parity.
