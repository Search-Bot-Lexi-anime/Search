# Lexi Anime migration (main branch)

## Current migration status
The existing production implementation remains intact until equivalent replacement routes and behaviours pass end-to-end checks. This is a compatibility-first migration: do not delete legacy files or change production routing just because a new workspace builds.

## Target architecture
- web/: Next.js App Router, React, TypeScript, responsive HTML5/CSS3, public SEO site and Telegram Mini App surfaces.
- backend-go/: Go + Gin API, MongoDB driver, Telegram Bot API integration and durable worker processes.
- backend-ts/: TypeScript/Fastify supporting services, event validation and shared runtime contracts.
- packages/contracts/: shared API and data contracts.

## Preserved production contracts
- MongoDB database defaults to Search; catalogue collection is web_catalog.
- Home selections live in web_catalog_settings with _id: home_sections.
- Invite rate limits live in web_invite_rate_limits; active links in web_active_links.
- Telegram webhook idempotency records live in telegram_webhook_updates.
- Public APIs: GET /api/search, GET /api/animes, GET /api/catalog-selections, POST /api/get-channel-link.
- Owner APIs: GET /api/admin/access, GET/POST /api/admin/catalog, PUT/DELETE /api/admin/catalog/:anime_id, GET/PUT /api/admin/catalog-selections.
- Owner authentication uses Telegram WebApp initData HMAC and configured owner IDs. Do not weaken this to a client-provided user ID.

## Implemented in the current migration workspace
- Next.js public website shell, SEO metadata, robots and sitemap.
- Telegram theme, viewport and safe-area bridge.
- React/Next.js catalogue manager at /manage, preserving the existing owner header and CRUD API contract.
- Gin service with MongoDB connection/readiness, catalogue listing/search fallback, home selections and signed owner read access.
- Fastify support service foundation and Zod event validation.
- Shared TypeScript catalogue/search contracts.
- CI gates for Go tests/vet, Next.js build/typecheck, TypeScript service build/typecheck and legacy Python syntax.

## Still required before production cutover
1. Complete the entire Mini App feature surface (home sections, catalogue pagination, search, detail, saved items, direct watching, trailer, history/back navigation and owner tools) and compare against the legacy UI.
2. Port all catalogue write validation/CRUD and selections mutation, every Flask API and Aiogram command/callback, session persistence, webhook idempotency, broadcast, poster export, invite lifecycle and scheduled worker to Go.
3. Preserve MongoDB query semantics including Atlas Search fuzzy scoring, BSON shapes, indexes, TTLs, rate limits and transaction/error behaviour.
4. Add integration tests with disposable MongoDB and Telegram API mocks, plus browser E2E tests for Mini App and admin flows.
5. Configure and verify deployment routing, environment variables, Telegram webhook, queue consumers, custom domain and rollback path.
6. Keep Python deployed as fallback until production smoke tests and rollback window are complete; remove it only after cutover sign-off.

## Safe rule
A green compile/build is not evidence of business-logic parity. Production routing stays on the proven implementation until the parity and operational checks above pass.
