package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

type telegramAPIResponse struct {
	OK bool `json:"ok"`
	Description string `json:"description"`
	Result struct { InviteLink string `json:"invite_link"` } `json:"result"`
}

type inviteRequest struct {
	AnimeID string `json:"anime_id" binding:"required"`
	SeasonNo int `json:"season_no"`
}

type inviteSeason struct {
	SeasonNo int `bson:"season_no"`
	ChannelID int64 `bson:"telegram_channel_id"`
}

func telegramUserID(raw, token string) string {
	if raw == "" || token == "" { return "" }
	values, err := url.ParseQuery(raw); if err != nil { return "" }
	supplied := values.Get("hash"); values.Del("hash")
	authDate, err := strconv.ParseInt(values.Get("auth_date"), 10, 64)
	now := time.Now().Unix()
	if err != nil || supplied == "" || authDate > now+60 || now-authDate > 86400 { return "" }
	keys := make([]string, 0, len(values)); for key := range values { keys = append(keys, key) }; sortStrings(keys)
	lines := make([]string, 0, len(keys)); for _, key := range keys { for _, value := range values[key] { lines = append(lines, key+"="+value) } }
	secretMAC := hmac.New(sha256.New, []byte("WebAppData")); secretMAC.Write([]byte(token))
	checkMAC := hmac.New(sha256.New, secretMAC.Sum(nil)); checkMAC.Write([]byte(strings.Join(lines, "\n")))
	expected := hex.EncodeToString(checkMAC.Sum(nil))
	if !hmac.Equal([]byte(expected), []byte(strings.ToLower(supplied))) { return "" }
	var user struct { ID json.Number `json:"id"` }
	if json.Unmarshal([]byte(values.Get("user")), &user) != nil { return "" }
	id := user.ID.String(); if _, err := strconv.ParseInt(id, 10, 64); err != nil { return "" }
	return id
}

func callTelegram(ctx context.Context, token, method string, payload any, target any) error {
 return callTelegramWithClient(ctx, &http.Client{Timeout:12*time.Second}, token, method, payload, target)
}

func callTelegramWithClient(ctx context.Context, client *http.Client, token, method string, payload any, target any) (callErr error) {
 defer func(){ callErr = redactTelegramError(callErr, token) }()
	if token == "" { return errors.New("BOT_TOKEN is not configured") }
	body, err := json.Marshal(payload); if err != nil { return err }
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.telegram.org/bot"+token+"/"+method, bytes.NewReader(body)); if err != nil { return err }
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req); if err != nil { return err }; defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20)); if err != nil { return err }
	// Telegram methods return heterogeneous result values: boolean for
	// setWebhook/setChatMenuButton, objects for getMe/getWebhookInfo and
	// arrays for some other calls. Validate the envelope independently.
	var result struct {
		OK bool `json:"ok"`
		Description string `json:"description"`
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(data, &result); err != nil { return fmt.Errorf("Telegram returned an invalid response (HTTP %d)", resp.StatusCode) }
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || !result.OK { if result.Description != "" { return errors.New(result.Description) }; return fmt.Errorf("Telegram API failed (HTTP %d)", resp.StatusCode) }
	if target != nil { return json.Unmarshal(data, target) }
	return nil
}

func (s *apiServer) inviteRateLimit(ctx context.Context, db *mongo.Database, identity string) (bool, int, error) {
	now := time.Now().UTC()
	window := now.Unix()/60
	bucket := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s:%d", identity, window))))
	expires := time.Unix((window+2)*60, 0).UTC()
	coll := db.Collection("web_invite_rate_limits")
	_, _ = coll.Indexes().CreateOne(ctx, mongo.IndexModel{Keys:bson.D{{Key:"expires_at",Value:1}}, Options:options.Index().SetExpireAfterSeconds(0).SetName("web_invite_rate_limit_ttl")})
	var doc struct { Count int64 `bson:"count"` }
	err := coll.FindOneAndUpdate(ctx, bson.M{"_id":bucket}, bson.M{
		"$inc":bson.M{"count":1},
		"$setOnInsert":bson.M{"expires_at":expires},
	}, options.FindOneAndUpdate().SetUpsert(true).SetReturnDocument(options.After)).Decode(&doc)
	if err != nil { return false, 1, err }
	retry := int(math.Max(1, float64((window+1)*60-now.Unix())))
	return doc.Count <= 30, retry, nil
}

func (s *apiServer) createChannelLink(c *gin.Context) {
	db, ok := s.requireDatabase(c); if !ok { return }
	var input inviteRequest
	if err := c.ShouldBindJSON(&input); err != nil { c.JSON(http.StatusBadRequest, gin.H{"error":"Request body must include anime_id and a valid season_no"}); return }
	input.AnimeID = strings.TrimSpace(input.AnimeID)
	if len(input.AnimeID) > 100 || input.AnimeID == "" { c.JSON(http.StatusBadRequest, gin.H{"error":"Anime ID is required"}); return }
	if input.SeasonNo == 0 { input.SeasonNo = 1 }
	if input.SeasonNo < 1 || input.SeasonNo > 30 { c.JSON(http.StatusBadRequest, gin.H{"error":"Season number must be between 1 and 30"}); return }
	uid := telegramUserID(c.GetHeader("X-Telegram-Init-Data"), s.botToken)
	identity := "telegram:"+uid
	if strings.HasSuffix(identity, ":") {
		ip := strings.TrimSpace(c.ClientIP()); if ip == "" { ip = "unknown" }
		if parsed := net.ParseIP(ip); parsed == nil { ip = "unknown" }
		identity = "ip:"+ip
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second); defer cancel()
	allowed, retry, err := s.inviteRateLimit(ctx, db, identity)
	if err != nil { c.JSON(http.StatusServiceUnavailable, gin.H{"error":"Invite service is temporarily unavailable"}); return }
	if !allowed { c.Header("Retry-After", strconv.Itoa(retry)); c.JSON(http.StatusTooManyRequests, gin.H{"error":"Too many invite requests. Please wait before trying again.","retry_after":retry}); return }

	var anime struct { AnimeID string `bson:"anime_id"`; Seasons []inviteSeason `bson:"seasons"`; Genres any `bson:"genres"` }
	err = db.Collection("web_anime_catalog").FindOne(ctx, bson.M{"anime_id":input.AnimeID}, options.FindOne().SetProjection(bson.M{"seasons":1,"anime_id":1,"genres":1})).Decode(&anime)
	if errors.Is(err, mongo.ErrNoDocuments) { c.JSON(http.StatusNotFound, gin.H{"error":"Anime not found"}); return }
	if err != nil { c.JSON(http.StatusServiceUnavailable, gin.H{"error":"Catalogue lookup failed"}); return }
	var channelID int64
	for _, season := range anime.Seasons { if season.SeasonNo == input.SeasonNo { channelID = season.ChannelID; break } }
	if channelID == 0 { c.JSON(http.StatusNotFound, gin.H{"error":"Channel is not configured for this anime"}); return }

	now := time.Now().UTC()
	revokeAt := now.Add(65*time.Second)
	payload := map[string]any{"chat_id":channelID,"name":fmt.Sprintf("Lexi_%s_S%d",input.AnimeID[:min(len(input.AnimeID),15)],input.SeasonNo),"expire_date":now.Add(60*time.Second).Unix(),"member_limit":1}
	var telegramResult telegramAPIResponse
	if err := callTelegram(ctx, s.botToken, "createChatInviteLink", payload, &telegramResult); err != nil { c.JSON(http.StatusBadGateway, gin.H{"error":"Invite link could not be generated."}); return }
	link := strings.TrimSpace(telegramResult.Result.InviteLink)
	if !strings.HasPrefix(link, "https://t.me/") { c.JSON(http.StatusBadGateway, gin.H{"error":"Telegram did not return a valid invite URL"}); return }
	record := bson.M{"invite_link":link,"chat_id":channelID,"anime_id":input.AnimeID,"season_no":input.SeasonNo,"created_at":now,"revoke_at":revokeAt,"expires_at":revokeAt.Add(7*24*time.Hour)}
	if _, err := db.Collection("web_active_links").InsertOne(ctx, record); err != nil {
		_ = callTelegram(context.Background(), s.botToken, "revokeChatInviteLink", map[string]any{"chat_id":channelID,"invite_link":link}, nil)
		c.JSON(http.StatusServiceUnavailable, gin.H{"error":"Invite could not be stored safely. Please retry."}); return
	}
	c.Header("Cache-Control","no-store")
	result := gin.H{"invite_link":link,"expires_in":60,"revoke_after":65}
	// Record successful watch-link generation on the server before Telegram
	// switches away from the WebView. Reuse the catalogue lookup above.
	// Preference failures must never invalidate a successfully generated link.
	if uid != "" && validPreferenceID(input.AnimeID) {
		pr, prefErr := s.mutateUserPreference(ctx, db, uid, func(events []preferenceEvent) []preferenceEvent {
			return applyPreferenceAction(events,input.AnimeID,"watch",genresFromAnime(bson.M{"genres":anime.Genres}))
		})
		if prefErr == nil { result["PR"] = pr }
	}
	result["expires_in"] = max(1, int(math.Ceil(time.Until(now.Add(60*time.Second)).Seconds())))
	c.JSON(http.StatusOK, result)
}

func (s *apiServer) revokeDueInvites(ctx context.Context) {
	db := s.database(); if db == nil || s.botToken == "" { return }
	coll := db.Collection("web_active_links")
	now := time.Now().UTC()
	cur, err := coll.Find(ctx, bson.M{"$or":bson.A{bson.M{"revoke_at":bson.M{"$lte":now}},bson.M{"expires_at":bson.M{"$lte":now}}}}, options.Find().SetLimit(100))
	if err != nil { return }; defer cur.Close(ctx)
	for cur.Next(ctx) {
		var item struct { Link string `bson:"invite_link"`; ChatID int64 `bson:"chat_id"` }
		if cur.Decode(&item) != nil || item.Link == "" || item.ChatID == 0 { continue }
		callCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		err := callTelegram(callCtx, s.botToken, "revokeChatInviteLink", map[string]any{"chat_id":item.ChatID,"invite_link":item.Link}, nil)
		cancel()
		if err == nil { _, _ = coll.DeleteOne(ctx, bson.M{"invite_link":item.Link}) }
	}
}

func runInviteRevokeWorker(ctx context.Context, s *apiServer) {
	if db := s.database(); db != nil {
		_, _ = db.Collection("web_active_links").Indexes().CreateOne(ctx, mongo.IndexModel{Keys:bson.D{{Key:"revoke_at",Value:1}}, Options:options.Index().SetName("web_active_links_revoke_at_idx")})
	}
	ticker := time.NewTicker(5*time.Second); defer ticker.Stop()
	for { select { case <-ctx.Done(): return; case <-ticker.C:
		workCtx, cancel := context.WithTimeout(ctx, 20*time.Second); s.revokeDueInvites(workCtx); cancel()
	} }
}
