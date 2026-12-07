import type { NextConfig } from "next";

const nextConfig: NextConfig = {
  poweredByHeader: false,
  reactStrictMode: true,
  async rewrites() {
    // Website and Telegram Mini App share one frontend and one API proxy.
    // This origin is server-only; secrets must never enter the client bundle.
    const api = (process.env.GO_API_URL || process.env.LEGACY_API_URL || "https://search-searchbot0.vercel.app").trim().replace(/\/+$/, "");
    const origin = new URL(api);
    const local = ["localhost", "127.0.0.1", "[::1]"].includes(origin.hostname);
    if (origin.username || origin.password || origin.search || origin.hash || origin.pathname !== "/" ||
        (origin.protocol !== "https:" && !(local && origin.protocol === "http:"))) {
      throw new Error("GO_API_URL/LEGACY_API_URL must be an HTTPS origin without credentials, path or query");
    }
    return [{ source: "/api/:path*", destination: `${origin.origin}/api/:path*` }];
  },
};
export default nextConfig;
