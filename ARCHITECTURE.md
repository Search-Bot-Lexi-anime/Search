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

## Device-only preferences and users

Telegram registration uses the original `users` document format:
`_id: "user:<Telegram ID>"`, `active` and `created_at`. Broadcast reads the
ID from `_id`; old `all_users` recipients are imported as before. Documents
from the compact-PR release with no `active` value remain eligible; explicitly
blocked users stay excluded.

PR is stored as one scalar string in the browser's persistent localStorage,
namespaced by Telegram UID (separate guest cache). For example,
`action:2,romance:1|#a~b~0.1;b~w~0`. At most ten distinct recent Save/Watch
records are used. The suffix allows correct eviction and duplicate detection;
genre names appear only once. Picks are ranked from the loaded catalogue with
no database requests for preference updates. Watch activity is saved locally
before handing off a successfully generated invite link; actual Telegram
playback cannot be observed.

On a device without a local PR, signed Telegram users can import existing
server PR or older saved titles through a one-time read-only request. Old data
is retained for safe migration; no preference documents are written and no
production data is deleted. Local preferences do not sync across devices and
will reset if device storage is cleared. Existing drawer and poster cache
behavior is unchanged.
