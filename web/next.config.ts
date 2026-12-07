import type { NextConfig } from "next";

const nextConfig: NextConfig = {
  poweredByHeader: false,
  reactStrictMode: true,
  async rewrites() {
    const legacyApi = (process.env.LEGACY_API_URL || "").replace(/\/+$/, "");
    const goApi = (process.env.GO_API_URL || "").replace(/\/+$/, "");
    const rules: { source: string; destination: string }[] = [];
    // Route only explicitly ported endpoints to Go; all other API traffic stays on Python.
    if (goApi) {
      rules.push({ source: "/api/get-channel-link", destination: goApi + "/api/get-channel-link" });
      rules.push({ source: "/api/saved", destination: goApi + "/api/saved" });
      rules.push({ source: "/api/anime/:anime_id", destination: goApi + "/api/anime/:anime_id" });
      rules.push({ source: "/api/admin/catalog/:anime_id/visuals", destination: goApi + "/api/admin/catalog/:anime_id/visuals" });
      rules.push({ source: "/api/admin/catalog/:anime_id/refresh-visuals", destination: goApi + "/api/admin/catalog/:anime_id/refresh-visuals" });
    }
    if (legacyApi) rules.push({ source: "/api/:path*", destination: legacyApi + "/api/:path*" });
    return rules;
  },
};

export default nextConfig;
