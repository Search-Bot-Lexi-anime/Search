# Current architecture

The Python/Aiogram and Flask migration is retired in source control. The production architecture uses:

- `web/` — Next.js/React frontend deployed to Cloudflare Workers, serving the website and Telegram Mini App.
- `backend-go/` — Go/Gin API and Telegram bot deployed to Vercel project `search` (manual production releases).
- `backend-go/api/worker.ts` — required TypeScript transport for Vercel Queue; the application/job logic runs in the Go binary.
- MongoDB — existing live catalogue, bot settings, users, invite and job collections. No database deletion or data migration was performed in this source cleanup.

Frontend API calls use `GO_API_URL` (default `https://search-searchbot0.vercel.app`). Do not reintroduce Python/Flask fallback routing.

## Verification

Backend: `cd backend-go && go test -race -count=1 ./... && go vet ./... && go build ./cmd/api`.

Frontend: `cd web && npm install --no-audit --no-fund && npm run typecheck && npm test && npm run build:cloudflare`.

Go `legacy_*` files are **active compatibility code and tests** preserving classic Telegram UI. Retired Python sources remain available in Git history if needed for comparison. Production release and live Telegram behavior checks are separate from passing CI.
