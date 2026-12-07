export type AnimeSeason = { season_no: number; label?: string };
export type AnimeSummary = {
  anime_id: string; title: string; alt_titles?: string[]; title_english?: string;
  title_romaji?: string; title_japanese?: string; title_hindi?: string;
  poster_url?: string; banner_url?: string; synopsis?: string; year?: number;
  status?: string; categories?: string[]; genres?: string[]; seasons?: AnimeSeason[];
};
export type AnimeSearchResponse = {
  query: string; results: AnimeSummary[]; total: number; engine: string; has_more: boolean;
};
export type TelegramInviteRequest = { anime_id: string; season_no: number };
export type ApiError = { error: string; retry_after?: number };

export type SavedTitlesRequest = { anime_ids: string[] };
export type SavedTitlesResponse = { anime_ids: string[] };
