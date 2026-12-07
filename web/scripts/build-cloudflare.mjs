import { spawnSync } from "node:child_process";

// OpenNext's "build" invokes the project's npm run build internally.
// In the nested call, run Next.js directly to prevent infinite recursion.
// The outer call packages the Next.js build into the Cloudflare Worker.
const nested = process.env.LEXI_NEXT_BUILD_PHASE === "1";
const cmd = process.platform === "win32" ? "npm.cmd" : "npm";
const args = nested
  ? ["run", "build:next"]
  : ["exec", "--", "opennextjs-cloudflare", "build"];
const env = nested ? process.env : { ...process.env, LEXI_NEXT_BUILD_PHASE: "1" };

const result = spawnSync(cmd, args, { stdio: "inherit", env });
if (result.error) {
  console.error("Cloudflare build could not launch:", result.error.message);
  process.exit(1);
}
if (result.signal) {
  console.error("Cloudflare build exited by signal:", result.signal);
  process.exit(1);
}
process.exit(result.status ?? 1);
