package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

func lookupPreferenceGenres(ctx context.Context, db *mongo.Database, ids []string) (map[string][]string, error) {
	lookup := map[string][]string{}
	if len(ids) == 0 {
		return lookup, nil
	}
	cur, err := db.Collection("web_anime_catalog").Find(ctx, bson.M{"anime_id": bson.M{"$in": ids}, "is_hub": bson.M{"$ne": true}}, options.Find().SetProjection(bson.M{"_id": 0, "anime_id": 1, "genres": 1}))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	for cur.Next(ctx) {
		var row bson.M
		if err := cur.Decode(&row); err != nil {
			return nil, err
		}
		if id, ok := row["anime_id"].(string); ok {
			lookup[id] = genresFromAnime(row)
		}
	}
	return lookup, cur.Err()
}

// Read-only migration for users that have no initialized PR yet. "|" means
// initialized but empty, so old saves never reappear after an intentional unsave.
// Never write or delete the legacy collection during a request.
func legacySavedEvents(ctx context.Context, db *mongo.Database, uid string) ([]preferenceEvent, error) {
	var legacy struct {
		IDs []string `bson:"anime_ids"`
	}
	err := db.Collection("web_user_saved").FindOne(ctx, bson.M{"_id": uid}, options.FindOne().SetProjection(bson.M{"anime_ids": 1})).Decode(&legacy)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	ids := []string{}
	seen := map[string]bool{}
	for i := len(legacy.IDs) - 1; i >= 0 && len(ids) < preferenceHistoryLimit; i-- {
		id := strings.TrimSpace(legacy.IDs[i])
		if validPreferenceID(id) && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	lookup, err := lookupPreferenceGenres(ctx, db, ids)
	if err != nil {
		return nil, err
	}
	events := []preferenceEvent{}
	for _, id := range ids {
		if genres, ok := lookup[id]; ok {
			events = append(events, preferenceEvent{ID: id, Saved: true, Genres: genres})
		}
	}
	return events, nil
}

// Read-only handoff for devices upgrading from the previous server-side PR.
func (s *apiServer) legacyDevicePreference(ctx context.Context, db *mongo.Database, uid string) (string, error) {
	raw, err := s.readUserPreference(ctx, db, uid)
	if err != nil {
		return "", err
	}
	if raw != "" {
		return encodePreference(parsePreference(raw)), nil
	}
	events, err := legacySavedEvents(ctx, db, uid)
	if err != nil {
		return "", err
	}
	if len(events) == 0 {
		return "", nil
	}
	return encodePreference(events), nil
}

func (s *apiServer) getSavedTitles(c *gin.Context) {
	uid := telegramUserID(c.GetHeader("X-Telegram-Init-Data"), s.botToken)
	if uid == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Telegram authentication required"})
		return
	}
	db, ok := s.requireDatabase(c)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	raw, err := s.legacyDevicePreference(ctx, db, uid)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Legacy preferences are temporarily unavailable"})
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, preferenceResponse(raw))
}

// Reject writes from stale clients without touching MongoDB. Current clients
// only make a one-time authenticated GET when the device has no local PR yet.
func (s *apiServer) devicePreferenceOnly(c *gin.Context) {
	if telegramUserID(c.GetHeader("X-Telegram-Init-Data"), s.botToken) == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Telegram authentication required"})
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusGone, gin.H{"error": "Preferences are now stored on your device. Reopen the web app to update."})
}
