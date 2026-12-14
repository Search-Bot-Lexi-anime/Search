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

## Compact user preferences

The bot and web use the same `users` document keyed by the Telegram UID
(`_id: "user:<UID>"`, numeric `UID`, scalar string `PR`). No separate
web-user or recommendation collection is written. For example,
`action:2,romance:1|#a~b~0.1;b~w~0` has unique ranked genre names and a compact
newest-first suffix of at most ten anime IDs; each suffix entry uses a saved /
watched flag and references the genre positions rather than repeating names.
The suffix is needed to remove the oldest title's contribution and deduplicate
save/watch events. The empty initialized value is `|`. An empty string or
missing PR imports legacy saved titles once. The prior PR encoding is readable
and converted when accessed. The old `web_user_saved` and `all_users` data stay
intact as migration sources; no production data is deleted by application
requests. The existing optional `active:false` broadcast suppression marker
is preserved for blocked recipients, not used for recommendations.

Personalized picks are computed from the loaded catalogue on the client, using
only genres; no personalized recommendation records are persisted. The watch
event is recorded after successful watch-link generation (actual playback in
Telegram cannot be observed). Anonymous browser preferences stay on-device
until a signed Telegram account is used; unrelated anonymous data is not
merged into an authenticated user's preferences.
