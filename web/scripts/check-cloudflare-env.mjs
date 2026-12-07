const name = process.env.CLOUDFLARE_WORKER_NAME;
if (!name || !/^[a-z0-9][a-z0-9-]*$/.test(name)) throw new Error("Set CLOUDFLARE_WORKER_NAME to the exact existing Cloudflare Worker name.");
for (const key of ["GO_API_URL", "NEXT_PUBLIC_SITE_URL"]) {
  const raw = process.env[key];
  if (!raw) throw new Error(`Set ${key} before deployment.`);
  const url = new URL(raw);
  if (url.protocol !== "https:" || url.username || url.password || url.pathname !== "/" || url.search || url.hash) throw new Error(`${key} must be an HTTPS origin without a path or credentials.`);
}
console.log("Cloudflare target and public origins validated.");
