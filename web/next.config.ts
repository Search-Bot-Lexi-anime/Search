import type { NextConfig } from "next";

const nextConfig: NextConfig = {
  poweredByHeader: false,
  reactStrictMode: true,
  async rewrites() {
    const legacyApi = (process.env.LEGACY_API_URL || "").replace(/\/+$/, "");
    if (!legacyApi) return [];
    return [{ source: "/api/:path*", destination: legacyApi + "/api/:path*" }];
  },
};

export default nextConfig;
