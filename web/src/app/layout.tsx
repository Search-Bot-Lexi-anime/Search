import type { Metadata, Viewport } from "next";
import Script from "next/script";
import { TelegramBridge } from "./TelegramBridge";
import "./globals.css";

const siteUrl = process.env.NEXT_PUBLIC_SITE_URL || process.env.WEB_APP_URL || 'https://search.sharebot33029.workers.dev';
export const metadata: Metadata = {
  metadataBase: siteUrl ? new URL(siteUrl) : undefined,
  title: { default: "Lexi Anime — Discover Your Next Anime", template: "%s | Lexi Anime" },
  description: "Discover anime, explore titles and find Hindi anime information with Lexi Anime.",
  applicationName: "Lexi Anime", robots: { index: true, follow: true },
  openGraph: { type: "website", siteName: "Lexi Anime", title: "Lexi Anime — Discover Your Next Anime", description: "Explore anime titles and discover your next favourite series." },
  twitter: { card: "summary_large_image", title: "Lexi Anime", description: "Discover your next favourite anime." },
};
export const viewport: Viewport = { width: "device-width", initialScale: 1, viewportFit: "cover", themeColor: "#090a0f" };
export default function RootLayout({ children }: Readonly<{ children: React.ReactNode }>) {
  return <html lang="en"><body><Script src="https://telegram.org/js/telegram-web-app.js" strategy="beforeInteractive" /><TelegramBridge />{children}</body></html>;
}
