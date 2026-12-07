const name = process.env.CLOUDFLARE_WORKER_NAME || 'search';
if (!name || !/^[a-z0-9][a-z0-9-]*$/.test(name)) throw new Error("Set CLOUDFLARE_WORKER_NAME to the exact existing Cloudflare Worker name.");
for (const key of ["GO_API_URL", "NEXT_PUBLIC_SITE_URL"]) {
  const raw = key === 'NEXT_PUBLIC_SITE_URL' ? (process.env.NEXT_PUBLIC_SITE_URL || process.env.WEB_APP_URL) : process.env[key];
  if (!raw) throw new Error(`Set ${key}${key === 'NEXT_PUBLIC_SITE_URL' ? ' or WEB_APP_URL' : ''} before deployment.`);
  const url = new URL(raw);
  if (url.protocol !== "https:" || url.username || url.password || url.pathname !== "/" || url.search || url.hash) throw new Error(`${key} must be an HTTPS origin without a path or credentials.`);
}
console.log("Cloudflare target and public origins validated.");
