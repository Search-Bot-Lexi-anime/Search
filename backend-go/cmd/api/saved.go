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

type savedTitlesRequest struct {
	AnimeIDs []string `json:"anime_ids"`
}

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
func (s *apiServer) getSavedTitles(c *gin.Context) {
	uid := telegramUserID(c.GetHeader("X-Telegram-Init-Data"), s.botToken)
	if uid == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Open Lexi Anime inside Telegram to sync saved titles"})
		return
	}
	db, ok := s.requireDatabase(c)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 7*time.Second)
	defer cancel()
	// Register web-only Telegram users for broadcast, even before first activity.
	// Existing users need only an indexed read unless one-time migration is needed.
	raw, err := s.mutateUserPreference(ctx, db, uid, func(events []preferenceEvent) []preferenceEvent { return events })
	if err != nil {
		c.JSON(503, gin.H{"error": "Saved titles are temporarily unavailable"})
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(200, preferenceResponse(raw))
}

// Legacy bulk-list endpoint retained for older clients. The current web UI
// sends individual save/unsave/watch actions instead of resending a stale list.
func (s *apiServer) putSavedTitles(c *gin.Context) {
	uid := telegramUserID(c.GetHeader("X-Telegram-Init-Data"), s.botToken)
	if uid == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Open Lexi Anime inside Telegram to sync saved titles"})
		return
	}
	var input savedTitlesRequest
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(400, gin.H{"error": "anime_ids must be a list"})
		return
	}
	if len(input.AnimeIDs) > preferenceHistoryLimit {
		c.JSON(400, gin.H{"error": "Maximum 10 saved anime in the preference history"})
		return
	}
	ids := []string{}
	seen := map[string]bool{}
	for _, id := range input.AnimeIDs {
		id = strings.TrimSpace(id)
		if validPreferenceID(id) && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	db, ok := s.requireDatabase(c)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 7*time.Second)
	defer cancel()
	genres, err := lookupPreferenceGenres(ctx, db, ids)
	if err != nil {
		c.JSON(503, gin.H{"error": "Could not validate saved titles"})
		return
	}
	raw, err := s.mutateUserPreference(ctx, db, uid, func(events []preferenceEvent) []preferenceEvent {
		next := []preferenceEvent{}
		alreadySaved := map[string]bool{}
		for _, e := range events {
			if _, want := genres[e.ID]; !want {
				e.Saved = false
			}
			if e.Saved {
				alreadySaved[e.ID] = true
			}
			if e.Saved || e.Watched {
				next = append(next, e)
			}
		}
		for _, id := range ids {
			if g, valid := genres[id]; valid && !alreadySaved[id] {
				next = applyPreferenceAction(next, id, "save", g)
			}
		}
		return next
	})
	if err != nil {
		c.JSON(503, gin.H{"error": "Could not save titles"})
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(200, preferenceResponse(raw))
}
