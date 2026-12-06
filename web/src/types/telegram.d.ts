type TelegramInsets = { top: number; right: number; bottom: number; left: number };
type TelegramWebApp = {
  ready(): void; expand(): void; platform?: string; colorScheme?: "light" | "dark";
  themeParams?: Record<string, string>; viewportHeight?: number; viewportStableHeight?: number;
  safeAreaInset?: TelegramInsets; contentSafeAreaInset?: TelegramInsets;
  onEvent(event: string, callback: () => void): void;
  offEvent(event: string, callback: () => void): void;
};
declare global { interface Window { Telegram?: { WebApp?: TelegramWebApp } } }
export {};
