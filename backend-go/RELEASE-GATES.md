# Go bot release gates

The shared frontend is deployed only on Cloudflare; its code and required public variables are documented in `web/CLOUDFLARE.md`. The `search` Vercel project contains the existing backend secrets. Do not copy secrets into the frontend or the empty duplicate project.

This increment implements legacy start caption/media/buttons/About flows, result-button settings, Telegram share chat picker, fixed-link editing and post replacement, bounded archive/visual-refresh jobs, and retries that do not advance the broadcast recipient cursor before delivery. It preserves all existing Python files and production data.

## Durable processing

`GO_QUEUE_ENABLED=1` is a non-secret Vercel-only switch. The native `lexi-go-jobs` topic carries signed wake-ups; MongoDB job records remain the progress source of truth. Native callbacks are authenticated with a server-side MAC and acknowledge leased messages only after durable progress and continuation publishing. A protected daily cron remains a recovery path, not the normal job cadence. No process-lifetime worker ticker is started on Vercel.

Validate `TestNativeQueueProbe` in a preview using the existing Vercel build credentials. It publishes only a signed probe and must emit `queue_probe_processed` at runtime. Do not enable the production worker or change the Telegram webhook based solely on compilation or a successful enqueue.

Delivery is at-least-once. A crash after Telegram accepts an outbound message but before MongoDB checkpoints it can repeat that message. No exactly-once delivery guarantee is claimed.

## Required before webhook cutover

1. Race tests, vet and compilation must pass on the exact release commit.
2. Verify actual MongoDB reads and readiness from the deployed runtime, and verify native queue delivery/acknowledgement.
3. Test `/start`, private owner settings, search/copy, callbacks, invite handling and a controlled owner-only share/broadcast/export. Never test mass broadcasting against real users.
4. Record the current webhook URL, allowed updates and secret configuration through the secure hosting environment. Preserve pending updates and a working rollback deployment.
5. Check shared Cloudflare frontend authentication, saved-title sync and the actual Telegram WebView.

## Known verification limits

A successful local Workers-runtime browser test is not a live Cloudflare deployment test. MongoDB mock tests are not production write-workflow tests. Image exports enforce bounded size/pixel limits and currently support JPEG, PNG, GIF, BMP, TIFF and WebP; unsupported images are recorded in an export manifest, not silently claimed as exported. Replaced source posts are retained for rollback. Python cleanup must wait for production feature parity.
