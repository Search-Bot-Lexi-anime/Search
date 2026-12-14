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

## Cache-first home sync

The home page persists one validated public snapshot (`lexi-anime:home-v1`):
catalogue rows, section IDs, content revision and repository artwork versions.
It renders that snapshot before fetching `GET /api/home-sync?rev=...` once in
the background. A matching revision returns only confirmation; when the
previous server snapshot is available the same response includes changed
rows, deleted IDs and final ordering. Otherwise it returns a full replacement
snapshot. A malformed response or failed request leaves the previous cache
usable. There is no additional loader or forced reload on warm visits.

The backend coalesces verification into a 20-second per-instance public
snapshot; rebuilding reads the catalogue and homepage settings once each and
derives default sections in memory. Admin changes invalidate the local server
snapshot; other instances and out-of-band MongoDB changes are observed on the
next TTL refresh. Asset repository trees are checked server-side at most once
per five minutes on a healthy warm instance (retry after one minute on
failure). File content hashes version poster and banner URLs; unavailable
manifests do not overwrite the last successful asset versions. Changed
repository files use new image cache keys and obsolete keys are removed when
the replacement is fetched. Newly renamed/added files are resolved by an unambiguous exact anime slug
match; ambiguous or unrelated filenames still require a deployed mapping.

The public cache deliberately contains no Telegram authentication, invitation
links, broadcast records or user preference data. The separate UID-local PR
cache and private APIs remain unchanged. No new MongoDB collection or
preference write is introduced. First-time visits still require a network
response; browser storage limits and unavailable GitHub manifests may reduce
cache benefits. Deploy the Go API before the frontend.
