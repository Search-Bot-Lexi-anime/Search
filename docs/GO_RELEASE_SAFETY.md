# Go release safety and shared frontend

## Deployment root

Use the Vercel Go framework with Root Directory `backend-go`. There is one Go module at `backend-go/go.mod`; `cmd/api` is its executable package. A nested module at `cmd/api/go.mod` prevents the Vercel preset and Docker build from finding `./cmd/api`. Dependencies and checksums are committed at the module root.

Run from `backend-go`:

```sh
go mod download
go test -race -count=1 ./...
go vet ./...
go build ./cmd/api
```

The retired root Python application, Python queue handlers, and root Vercel configuration have been deleted from the current branch. Git history retains them; the live backend resides under `backend-go/`.

## Serverless safety

When `VERCEL` is set, application startup does not launch in-process broadcast or invite-cleanup tickers. Read-only previews must not consume production jobs. The authenticated `/internal/worker` endpoint remains the durable worker entrypoint. The current Hobby-compatible daily cron is only a maintenance fallback: it does not provide timely broadcast/export processing. Verify a supported frequent/durable trigger before declaring bot migration complete or switching its webhook.

Telegram transport errors can contain the bot token in the request URL. Error strings are redacted before reaching logs, API consumers or persisted job errors. Atomic webhook reclaim excludes already-processed records even if completion raced with the preceding read.

## One frontend

Website and Telegram Mini App are the same `web` application and must share one Cloudflare deployment. `GO_API_URL` is a server-only backend origin; all `/api/*` requests use it. `LEGACY_API_URL` is an explicit rollback only when Go is not configured. Do not place MongoDB, Telegram or TMDB credentials in frontend configuration. Posters remain in the separate Posters repository; banner/backdrop sources are unchanged.

## Dependency preflight

Inside a hosting environment that already has the configured secrets, run:

```sh
LEXI_RUN_INTEGRATION=1 go test -count=1 -v -run '^TestProductionDependencies$' ./cmd/api
```

This opt-in test pings MongoDB, reads the catalogue, exercises read-only API routes, and calls Telegram getMe/getWebhookInfo. It does not write data, send messages, consume jobs, or register a webhook. It logs only the webhook hostname, not a potentially secret URL path. A passing preflight is not an end-to-end bot test.

## Cutover gate and rollback

Preserve the existing webhook until command/callback/media/admin flows, queued work, duplicate delivery and retries are integration-tested. Asset export/refresh bot workflows and complete start/settings parity still require verification/implementation; do not infer completion from the API build. Verify the actual Cloudflare origin and Go deployment URL before updating public configuration or Telegram settings. Record the previous deployment and webhook securely before any cutover; rollback must preserve MongoDB data and must not drop pending updates.
