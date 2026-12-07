import type { MetadataRoute } from "next";
const siteUrl = process.env.NEXT_PUBLIC_SITE_URL;
export default function sitemap(): MetadataRoute.Sitemap { return siteUrl ? [{ url: siteUrl, lastModified: new Date(), changeFrequency: "weekly", priority: 1 }] : []; }
