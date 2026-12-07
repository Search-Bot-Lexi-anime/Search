import { handleCallback } from '@vercel/queue';
import { spawn } from 'node:child_process';
import { join } from 'node:path';

// Platform transport only. All job, database, Telegram and authorization logic
// runs in the same reviewed Go binary as the public API. The queue trigger makes
// THIS function private; it must never be attached to the public Go API function.
export async function POST(request: Request): Promise<Response> {
  const token = request.headers.get('x-vercel-oidc-token') || process.env.VERCEL_OIDC_TOKEN;
  const callback = handleCallback(async (message: unknown, metadata) => {
    const input = JSON.stringify({ wake: message, message_id: metadata.messageId });
    if (Buffer.byteLength(input) > 65536) throw new Error('Queue payload exceeds the worker limit');
    await new Promise<void>((resolve, reject) => {
      const child = spawn(join(process.cwd(), 'bin/queue-worker'), ['queue-worker'], {
        env: { ...process.env, VERCEL_OIDC_TOKEN: token || '' },
        stdio: ['pipe', 'pipe', 'pipe'],
        timeout: 45000,
        killSignal: 'SIGKILL',
      });
      let stdout = '';
      // The Go entrypoint emits fixed, non-secret result labels only.
      child.stdout.on('data', (data: Buffer) => { if (stdout.length < 4096) stdout += data.toString(); });
      child.stderr.resume();
      child.once('error', () => reject(new Error('Go worker could not start')));
      child.stdin.on('error', () => { /* close/error reports the worker result */ });
      child.once('close', (code) => {
        if (code !== 0) { reject(new Error('Go worker batch failed; retry required')); return; }
        if (stdout.includes('queue_probe_processed')) console.info('queue_probe_processed', metadata.messageId);
        else console.info('go_worker_batch_processed', metadata.messageId);
        resolve();
      });
      child.stdin.end(input);
    });
  }, { visibilityTimeoutSeconds: 90 });
  return callback(request);
}
