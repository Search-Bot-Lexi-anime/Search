type TelegramInsets = { top: number; right: number; bottom: number; left: number };
type TelegramWebApp = {
  ready(): void; expand(): void; platform?: string; colorScheme?: "light" | "dark";
  initData?: string; initDataUnsafe?: { user?: { id?: number; first_name?: string; last_name?: string; username?: string; photo_url?: string } };
  themeParams?: Record<string, string>; viewportHeight?: number; viewportStableHeight?: number;
  safeAreaInset?: TelegramInsets; contentSafeAreaInset?: TelegramInsets;
  BackButton?: { show(): void; hide(): void; onClick(callback: () => void): void; offClick?(callback: () => void): void };
  openTelegramLink?(url: string): void; openLink?(url: string): void;
  onEvent(event: string, callback: () => void): void;
  offEvent(event: string, callback: () => void): void;
};
declare global { interface Window { Telegram?: { WebApp?: TelegramWebApp } } }
export {};
