# Lexi Anime Go backend

The active backend for the website, Telegram Mini App and Telegram bot is `backend-go/`. Python/Aiogram and Flask source files were retired after the Go production deployment. Older versions remain available in Git history.

## Responsibilities

- Gin API for catalogue, search, saved titles, owner management, artwork, invite links, and readiness checks.
- Telegram webhook, command/callback handlers, owner settings and durable update deduplication.
- MongoDB-backed broadcast, share, asset export and invite-cleanup jobs.
- `api/worker.ts` is a **required Vercel queue transport**, not an old TypeScript backend. It sends a signed, authenticated HTTPS request to the Go `/internal/queue-batch` endpoint so the Go backend processes durable jobs without depending on a binary in the Node function bundle.
- `vercel.json` in this directory contains the Go build, queue trigger and maintenance cron.

## Development checks

```sh
cd backend-go
go mod download
go test -race -count=1 ./...
go vet ./...
go build ./cmd/api
```

## Production

Vercel project: `search`, framework: Go, source root: `backend-go/`. The deployed API origin used by Cloudflare is `https://search-searchbot0.vercel.app`. Deployments are intentionally manual. Verify Git commit SHA and CI before each release.

Configure secrets only within Vercel: `MONGODB_URI`, `DATABASE_NAME`, `BOT_TOKEN`, `WEBHOOK_SECRET`, `OWNER_ID` or `OWNER_IDS`, `DATA_CHANNEL`, `TMDB_API`, `CRON_SECRET` and `WEB_APP_URL` as required.

**Preserve existing MongoDB collections and Telegram data.** This repository cleanup only removes obsolete tracked source and configuration files; it does not drop collections, queued work or external assets. Names containing `legacy` in Go source identify preserved UI compatibility behavior and must not be deleted solely because of the name.
