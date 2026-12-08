import { handleCallback } from '@vercel/queue';

// Vercel Queue calls this private Node transport. All actual job processing,
// Telegram calls, database updates and retries remain in the authenticated Go API.
// Do not spawn build-time Go binaries: they are not guaranteed to be bundled in
// the separate Node function's runtime filesystem.
export async function POST(request: Request): Promise<Response> {
  const oidc = request.headers.get("x-vercel-oidc-token") || process.env.VERCEL_OIDC_TOKEN || "";
  const callback = handleCallback(async (message: unknown, metadata) => {
    // Preview functions must never drain the production job collections.
    if (process.env.VERCEL_ENV !== 'production') {
      console.info('queue_preview_noop', metadata.messageId);
      return;
    }
    const secret = process.env.CRON_SECRET;
    if (!secret) throw new Error('Go queue worker authentication is unavailable');
    const base = new URL('https://search-searchbot0.vercel.app');
    if (base.protocol !== 'https:' || base.username || base.password ||
        base.pathname !== '/' || base.search || base.hash) {
      throw new Error('Go queue worker origin is invalid');
    }
    const payload = JSON.stringify(message);
    if (Buffer.byteLength(payload) > 65536) throw new Error("Queue payload is too large");
    const endpoint = new URL('/internal/queue-batch', base);
    const response = await fetch(endpoint, {
      method: 'POST',
      body: payload,
      headers: { Authorization: 'Bearer ' + secret, Accept: 'application/json', 'Content-Type': 'application/json', ...(oidc ? { 'X-Vercel-Oidc-Token': oidc } : {}) },
      cache: 'no-store',
      signal: AbortSignal.timeout(45000),
    });
    if (!response.ok) throw new Error('Go queue batch could not be processed');
    console.info('go_worker_http_batch_processed', metadata.messageId);
  }, { visibilityTimeoutSeconds: 90 });
  return callback(request);
}
