package main

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// One shared users document per Telegram UID. PR is a single scalar string:
// "action:2,romance:1|#a~b~0.1;b~w~0". The prefix contains unique genre
// scores, ordered by priority. The bounded suffix records the last 10 unique
// anime IDs (newest first), saved/watched flags and base-36 genre references
// into the prefix. Counts alone cannot deduplicate or expire the oldest anime.
// Old PR strings with genre names in the suffix remain readable.
type preferenceEvent struct {
	ID      string
	Saved   bool
	Watched bool
	Genres  []string
}

const preferenceHistoryLimit = 10
const preferenceGenreLimit = 20

func validPreferenceID(id string) bool {
	return id != "" && len(id) <= 100 && !strings.ContainsAny(id, "~;|#")
}
func genreToken(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	for _, r := range raw {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			if b.Len() == 40 {
				break
			}
		}
	}
	return b.String()
}
func preferenceGenres(values []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, raw := range values {
		g := genreToken(raw)
		if g != "" && !seen[g] {
			seen[g] = true
			out = append(out, g)
			if len(out) == preferenceGenreLimit {
				break
			}
		}
	}
	return out
}
func genresFromAnime(row bson.M) []string {
	values := []string{}
	switch v := row["genres"].(type) {
	case bson.A:
		for _, x := range v {
			if s, ok := x.(string); ok {
				values = append(values, s)
			}
		}
	case []string:
		values = v
	}
	return preferenceGenres(values)
}
func parsePreference(raw string) []preferenceEvent {
	parts := strings.SplitN(raw, "|", 2)
	if len(parts) != 2 {
		return nil
	}
	suffix := parts[1]
	compact := strings.HasPrefix(suffix, "#")
	names := []string{}
	if compact {
		suffix = strings.TrimPrefix(suffix, "#")
		for _, pair := range strings.Split(parts[0], ",") {
			name, _, ok := strings.Cut(pair, ":")
			if ok {
				names = append(names, name)
			}
		}
	}
	result := []preferenceEvent{}
	seen := map[string]bool{}
	for _, token := range strings.Split(suffix, ";") {
		fields := strings.SplitN(token, "~", 3)
		if len(fields) != 3 {
			continue
		}
		id := fields[0]
		if !validPreferenceID(id) || seen[id] {
			continue
		}
		saved := fields[1] == "s" || fields[1] == "b"
		watched := fields[1] == "w" || fields[1] == "b"
		if !saved && !watched {
			continue
		}
		genres := []string{}
		for _, g := range strings.Split(fields[2], ".") {
			if compact {
				index, err := strconv.ParseInt(g, 36, 32)
				if err != nil || index < 0 || index >= int64(len(names)) {
					continue
				}
				g = names[index]
			}
			if g != "" && g == genreToken(g) {
				genres = append(genres, g)
			}
		}
		seen[id] = true
		result = append(result, preferenceEvent{ID: id, Saved: saved, Watched: watched, Genres: preferenceGenres(genres)})
		if len(result) == preferenceHistoryLimit {
			break
		}
	}
	return result
}
func encodePreference(events []preferenceEvent) string {
	scores := map[string]int{}
	seenIDs := map[string]bool{}
	valid := []preferenceEvent{}
	for _, event := range events {
		if !validPreferenceID(event.ID) || seenIDs[event.ID] || (!event.Saved && !event.Watched) {
			continue
		}
		seenIDs[event.ID] = true
		event.Genres = preferenceGenres(event.Genres)
		for _, g := range event.Genres {
			scores[g]++
		}
		valid = append(valid, event)
		if len(valid) == preferenceHistoryLimit {
			break
		}
	}
	names := make([]string, 0, len(scores))
	for g := range scores {
		names = append(names, g)
	}
	sort.Slice(names, func(i, j int) bool {
		if scores[names[i]] != scores[names[j]] {
			return scores[names[i]] > scores[names[j]]
		}
		return names[i] < names[j]
	})
	pairs := []string{}
	refs := map[string]string{}
	for i, g := range names {
		pairs = append(pairs, g+":"+strconv.Itoa(scores[g]))
		refs[g] = strconv.FormatInt(int64(i), 36)
	}
	encoded := []string{}
	for _, event := range valid {
		flag := "w"
		if event.Saved {
			flag = "s"
		}
		if event.Saved && event.Watched {
			flag = "b"
		}
		indices := []string{}
		for _, g := range event.Genres {
			indices = append(indices, refs[g])
		}
		encoded = append(encoded, event.ID+"~"+flag+"~"+strings.Join(indices, "."))
	}
	if len(encoded) == 0 {
		return "|"
	}
	return strings.Join(pairs, ",") + "|#" + strings.Join(encoded, ";")
}
func touchPreference(events []preferenceEvent, id string, saved bool, genres []string, watch ...bool) []preferenceEvent {
	watched := !saved
	if len(watch) > 0 {
		watched = watch[0]
	}
	for _, e := range events {
		if e.ID == id {
			saved = saved || e.Saved
			watched = watched || e.Watched
			break
		}
	}
	next := []preferenceEvent{{ID: id, Saved: saved, Watched: watched, Genres: genres}}
	for _, e := range events {
		if e.ID != id {
			next = append(next, e)
		}
		if len(next) == preferenceHistoryLimit {
			break
		}
	}
	return next
}
func applyPreferenceAction(events []preferenceEvent, id, action string, genres []string) []preferenceEvent {
	if action == "unsave" {
		next := []preferenceEvent{}
		for _, e := range events {
			if e.ID == id {
				e.Saved = false
			}
			if e.Saved || e.Watched {
				next = append(next, e)
			}
		}
		return next
	}
	return touchPreference(events, id, action == "save", genres, action == "watch")
}
func preferenceSaved(events []preferenceEvent) []string {
	ids := []string{}
	for _, e := range events {
		if e.Saved {
			ids = append(ids, e.ID)
		}
	}
	return ids
}
func (s *apiServer) readUserPreference(ctx context.Context, db *mongo.Database, uid string) (string, error) {
	var doc struct {
		PR string `bson:"PR"`
	}
	err := db.Collection("users").FindOne(ctx, bson.M{"_id": "user:" + uid}, options.FindOne().SetProjection(bson.M{"PR": 1})).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return "", nil
	}
	return doc.PR, err
}
func (s *apiServer) mutateUserPreference(ctx context.Context, db *mongo.Database, uid string, mutate func([]preferenceEvent) []preferenceEvent) (string, error) {
	number, err := strconv.ParseInt(uid, 10, 64)
	if err != nil || number <= 0 {
		return "", errors.New("Invalid Telegram UID")
	}
	// All operations share the same CAS loop. A simultaneous watch/save cannot
	// overwrite a newer history or resurrect an evicted anime from an old list.
	for retry := 0; retry < 5; retry++ {
		raw, err := s.readUserPreference(ctx, db, uid)
		if err != nil {
			return "", err
		}
		events := parsePreference(raw)
		if raw == "" {
			events, err = legacySavedEvents(ctx, db, uid)
			if err != nil {
				return "", err
			}
		}
		next := encodePreference(mutate(events))
		if raw == next {
			return next, nil
		}
		filter := bson.M{"_id": "user:" + uid, "PR": raw}
		if raw == "" {
			delete(filter, "PR")
			filter["$or"] = bson.A{bson.M{"PR": ""}, bson.M{"PR": bson.M{"$exists": false}}}
		}
		result, err := db.Collection("users").UpdateOne(ctx, filter, bson.M{"$set": bson.M{"UID": number, "PR": next}}, options.Update().SetUpsert(raw == ""))
		if mongo.IsDuplicateKeyError(err) && raw == "" {
			continue
		}
		if err != nil {
			return "", err
		}
		if result.MatchedCount > 0 || result.UpsertedCount > 0 {
			return next, nil
		}
	}
	return "", errors.New("Preference update conflicted; retry")
}
func preferenceResponse(pr string) gin.H {
	return gin.H{"ok": true, "PR": pr, "anime_ids": preferenceSaved(parsePreference(pr))}
}
func (s *apiServer) recordPreference(c *gin.Context) {
	uid := telegramUserID(c.GetHeader("X-Telegram-Init-Data"), s.botToken)
	if uid == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Telegram authentication required"})
		return
	}
	var request struct {
		AnimeID string `json:"anime_id"`
		Action  string `json:"action"`
	}
	if c.ShouldBindJSON(&request) != nil || (request.Action != "watch" && request.Action != "save" && request.Action != "unsave") || !validPreferenceID(request.AnimeID) {
		c.JSON(400, gin.H{"error": "Invalid anime activity"})
		return
	}
	db, ok := s.requireDatabase(c)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 6*time.Second)
	defer cancel()
	var genres []string
	if request.Action != "unsave" {
		var anime bson.M
		err := db.Collection("web_anime_catalog").FindOne(ctx, bson.M{"anime_id": request.AnimeID, "is_hub": bson.M{"$ne": true}}, options.FindOne().SetProjection(bson.M{"_id": 0, "genres": 1})).Decode(&anime)
		if errors.Is(err, mongo.ErrNoDocuments) {
			c.JSON(404, gin.H{"error": "Anime not found"})
			return
		}
		if err != nil {
			c.JSON(503, gin.H{"error": "Catalogue unavailable"})
			return
		}
		genres = genresFromAnime(anime)
	}
	pr, err := s.mutateUserPreference(ctx, db, uid, func(events []preferenceEvent) []preferenceEvent {
		return applyPreferenceAction(events, request.AnimeID, request.Action, genres)
	})
	if err != nil {
		c.JSON(503, gin.H{"error": "Could not record preference"})
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(200, preferenceResponse(pr))
}
