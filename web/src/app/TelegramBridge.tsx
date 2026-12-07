 "use client";

import { useEffect } from "react";

export function TelegramBridge() {
  useEffect(() => {
    // Cache only images. Never cache Telegram invite links, API responses or user data.
    if (!("serviceWorker" in navigator) || !window.isSecureContext) return;
    void navigator.serviceWorker.register("/sw.js",{scope:"/"}).catch(() => {
      // Browsers and Telegram WebViews without service-worker support keep normal image loading.
    });
  }, []);
  useEffect(() => {
    const tg = window.Telegram?.WebApp;
    if (!tg) return;
    tg.ready();
    tg.expand();
    const apply = () => {
      const root = document.documentElement;
      const theme = tg.themeParams || {};
      if (theme.bg_color) root.style.setProperty("--tg-bg-color", theme.bg_color);
      if (theme.text_color) root.style.setProperty("--tg-text-color", theme.text_color);
      if (theme.button_color) root.style.setProperty("--tg-button-color", theme.button_color);
      if (theme.button_text_color) root.style.setProperty("--tg-button-text-color", theme.button_text_color);
      root.style.setProperty("--tg-viewport-height", `${tg.viewportHeight || window.innerHeight}px`);
      root.style.setProperty("--tg-viewport-stable-height", `${tg.viewportStableHeight || tg.viewportHeight || window.innerHeight}px`);
      const safe = tg.safeAreaInset;
      const content = tg.contentSafeAreaInset;
      root.style.setProperty("--tg-safe-top", `${safe?.top || 0}px`);
      root.style.setProperty("--tg-safe-right", `${safe?.right || 0}px`);
      root.style.setProperty("--tg-safe-bottom", `${safe?.bottom || 0}px`);
      root.style.setProperty("--tg-safe-left", `${safe?.left || 0}px`);
      root.style.setProperty("--tg-content-safe-top", `${content?.top || 0}px`);
      root.style.setProperty("--tg-content-safe-bottom", `${content?.bottom || 0}px`);
      root.dataset.telegram = "true";
      root.dataset.telegramPlatform = tg.platform || "unknown";
      root.dataset.telegramColorScheme = tg.colorScheme || "dark";
    };
    apply();
    tg.onEvent("themeChanged", apply);
    tg.onEvent("viewportChanged", apply);
    tg.onEvent("safeAreaChanged", apply);
    tg.onEvent("contentSafeAreaChanged", apply);
    return () => {
      tg.offEvent("themeChanged", apply);
      tg.offEvent("viewportChanged", apply);
      tg.offEvent("safeAreaChanged", apply);
      tg.offEvent("contentSafeAreaChanged", apply);
    };
  }, []);
  return null;
}
