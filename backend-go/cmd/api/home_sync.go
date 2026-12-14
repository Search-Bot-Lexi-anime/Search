package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

const homeSnapshotTTL = 20 * time.Second
const homeAssetTTL = 5 * time.Minute

type homeAssets map[string]map[string]string
type homeSnapshot struct {
	Revision string              `json:"revision"`
	Rows     []bson.M            `json:"rows"`
	Sections map[string][]string `json:"sections"`
	Assets   homeAssets          `json:"assets"`
}
type homeCache struct {
	mu                sync.Mutex
	current, previous *homeSnapshot
	expires           time.Time
	assets            homeAssets
	assetExpires      time.Time
}

func (s *apiServer) invalidateHomeAfter(handler gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		// Serialize local admin changes with snapshot reads, including partial
		// failures. Other instances recheck within the short snapshot TTL.
		s.home.mu.Lock()
		defer func() {
			if c.Writer.Status() < 400 || c.Writer.Status() >= 500 {
				s.home.expires = time.Time{}
			}
			s.home.mu.Unlock()
		}()
		handler(c)
	}
}
func homeRevision(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	hash := sha256.Sum256(raw)
	return hex.EncodeToString(hash[:])
}
func homeNumber(v any) float64 {
	switch n := v.(type) {
	case int:
		return float64(n)
	case int32:
		return float64(n)
	case int64:
		return float64(n)
	case float64:
		return n
	case float32:
		return float64(n)
	}
	return 0
}
func homeString(v any) string { s, _ := v.(string); return s }
func homeIDs(v any) []string {
	out := []string{}
	switch a := v.(type) {
	case bson.A:
		for _, v := range a {
			if s, ok := v.(string); ok {
				out = append(out, s)
			}
		}
	case []string:
		out = append(out, a...)
	}
	return out
}

// Produce the same default selections from the already-read rows instead of
// running up to six additional catalogue queries.
func homeSections(rows []bson.M, saved bson.M) map[string][]string {
	keys := []string{"ongoing_ids", "trending_ids", "hero_ids", "new_anime_ids", "top_pick_ids", "movie_ids"}
	result := map[string][]string{}
	for _, key := range keys {
		if v, ok := saved[key]; ok {
			result[key] = homeIDs(v)
			continue
		}
		result[key] = []string{}
		if saved != nil && (key == "ongoing_ids" || key == "trending_ids" || key == "hero_ids") {
			continue
		}
		matches := []bson.M{}
		for _, r := range rows {
			if r["is_hub"] == true {
				continue
			}
			switch key {
			case "ongoing_ids":
				if r["is_ongoing"] != true && r["status"] != "RELEASING" {
					continue
				}
			case "trending_ids":
				if r["is_trending"] != true {
					continue
				}
			case "hero_ids":
				if r["is_featured"] != true {
					continue
				}
			case "movie_ids":
				if r["format"] != "Movie" {
					continue
				}
			}
			matches = append(matches, r)
		}
		if key == "trending_ids" || key == "top_pick_ids" || key == "new_anime_ids" {
			field := "rating"
			if key == "new_anime_ids" {
				field = "year"
			}
			sort.SliceStable(matches, func(i, j int) bool { return homeNumber(matches[i][field]) > homeNumber(matches[j][field]) })
		}
		for _, r := range matches {
			if id := homeString(r["anime_id"]); id != "" {
				result[key] = append(result[key], id)
			}
			if key == "hero_ids" && len(result[key]) == 10 {
				break
			}
		}
	}
	if saved == nil && len(result["hero_ids"]) == 0 {
		ids := result["trending_ids"]
		if len(ids) > 6 {
			ids = ids[:6]
		}
		result["hero_ids"] = ids
	}
	return result
}

var homeAssetClient = &http.Client{Timeout: 2500 * time.Millisecond}

func readAssetTree(ctx context.Context, repo, folder string) (map[string]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/Search-Bot-Lexi-anime/"+repo+"/git/trees/main?recursive=1", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Lexi-Anime-Asset-Revisions")
	res, err := homeAssetClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, errors.New("asset manifest unavailable")
	}
	var tree struct {
		Truncated bool                               `json:"truncated"`
		Tree      []struct{ Path, Type, SHA string } `json:"tree"`
	}
	if err = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&tree); err != nil || tree.Truncated || tree.Tree == nil {
		return nil, errors.New("invalid asset manifest")
	}
	out := map[string]string{}
	for _, entry := range tree.Tree {
		name, ok := strings.CutPrefix(entry.Path, folder+"/")
		if !ok || entry.Type != "blob" || strings.Contains(name, "/") || !validAssetSHA(entry.SHA) {
			continue
		}
		lower := strings.ToLower(name)
		if !strings.HasSuffix(lower, ".webp") && !strings.HasSuffix(lower, ".png") && !strings.HasSuffix(lower, ".jpg") && !strings.HasSuffix(lower, ".jpeg") {
			continue
		}
		out[name] = entry.SHA
	}
	// An empty successful directory can represent deletion of all assets.
	return out, nil
}
func validAssetSHA(s string) bool {
	if len(s) != 40 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// Asset revisions refresh independently and are preserved during GitHub
// outages. A browser never has to issue a separate manifest request.
func (h *homeCache) refreshAssets(ctx context.Context) {
	if time.Now().Before(h.assetExpires) {
		return
	}
	type result struct {
		key   string
		files map[string]string
		err   error
	}
	results := make(chan result, 2)
	for _, spec := range [][2]string{{"Posters", "posters"}, {"Banners", "banners"}} {
		go func(repo, folder string) {
			files, err := readAssetTree(ctx, repo, folder)
			results <- result{folder, files, err}
		}(spec[0], spec[1])
	}
	next := homeAssets{}
	for key, files := range h.assets {
		next[key] = files
	}
	delay := homeAssetTTL
	for i := 0; i < 2; i++ {
		r := <-results
		if r.err == nil {
			next[r.key] = r.files
		} else {
			delay = time.Minute
		}
	}
	h.assets = next
	h.assetExpires = time.Now().Add(delay)
}
func homeProjection() bson.M {
	return bson.M{"_id": 0, "anime_id": 1, "is_hub": 1, "title": 1, "alt_titles": 1,
		"poster_url": 1, "banner_url": 1, "mobile_banner_url": 1, "synopsis": 1, "year": 1,
		"status": 1, "format": 1, "rating": 1, "categories": 1, "genres": 1, "audio": 1,
		"trailer_url": 1, "studio": 1, "seasons.season_no": 1, "seasons.label": 1,
		"details.label": 1, "details.value": 1, "gallery.url": 1, "gallery.label": 1,
		"is_ongoing": 1, "is_trending": 1, "is_featured": 1}
}

func (s *apiServer) loadHome(ctx context.Context, db *mongo.Database) (*homeSnapshot, *homeSnapshot, error) {
	h := &s.home
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.current != nil && time.Now().Before(h.expires) {
		return h.current, h.previous, nil
	}
	// Fetch the two sources concurrently: only two reads regardless of catalogue size.
	type rowsResult struct {
		rows []bson.M
		err  error
	}
	ch := make(chan rowsResult, 1)
	go func() {
		rows := []bson.M{}
		cur, err := db.Collection("web_anime_catalog").Find(ctx, bson.M{}, options.Find().SetProjection(homeProjection()).SetSort(bson.D{{Key: "title", Value: 1}, {Key: "anime_id", Value: 1}}))
		if err == nil {
			defer cur.Close(ctx)
			err = cur.All(ctx, &rows)
		}
		ch <- rowsResult{rows, err}
	}()
	assetDone := make(chan struct{})
	go func() { h.refreshAssets(ctx); close(assetDone) }()
	var saved bson.M
	err := db.Collection("web_catalog_settings").FindOne(ctx, bson.M{"_id": "home_sections"}).Decode(&saved)
	if errors.Is(err, mongo.ErrNoDocuments) {
		err = nil
		saved = nil
	}
	r := <-ch
	<-assetDone
	if err != nil {
		return nil, nil, err
	}
	if r.err != nil {
		return nil, nil, r.err
	}
	if r.rows == nil {
		r.rows = []bson.M{}
	}
	// Deduplicate exactly as the old paginated frontend did.
	seen := map[string]bool{}
	rows := []bson.M{}
	for _, row := range r.rows {
		if id := homeString(row["anime_id"]); id != "" && !seen[id] {
			seen[id] = true
			rows = append(rows, row)
		}
	}
	next := &homeSnapshot{Rows: rows, Sections: homeSections(rows, saved), Assets: h.assets}
	next.Revision = homeRevision(next)
	if next.Revision == "" {
		return nil, nil, errors.New("catalogue snapshot unavailable")
	}
	if h.current == nil || h.current.Revision != next.Revision {
		h.previous = h.current
		h.current = next
	}
	h.expires = time.Now().Add(homeSnapshotTTL)
	return h.current, h.previous, nil
}
func homeSyncResponse(current, previous *homeSnapshot, rev string) gin.H {
	if rev == current.Revision {
		return gin.H{"revision": rev, "unchanged": true}
	}
	response := gin.H{"revision": current.Revision, "rows": current.Rows, "sections": current.Sections, "assets": current.Assets}
	if previous == nil || previous.Revision != rev || rev == "" {
		return response
	}
	old := map[string]string{}
	for _, row := range previous.Rows {
		old[homeString(row["anime_id"])] = homeRevision(row)
	}
	changed := []bson.M{}
	order := []string{}
	for _, row := range current.Rows {
		id := homeString(row["anime_id"])
		order = append(order, id)
		if old[id] != homeRevision(row) {
			changed = append(changed, row)
		}
		delete(old, id)
	}
	deleted := []string{}
	for id := range old {
		deleted = append(deleted, id)
	}
	sort.Strings(deleted)
	response["rows"] = changed
	response["deleted"] = deleted
	response["order"] = order
	response["base"] = rev
	return response
}
func (s *apiServer) syncHome(c *gin.Context) {
	db, ok := s.requireDatabase(c)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()
	current, prev, err := s.loadHome(ctx, db)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Catalogue temporarily unavailable"})
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, homeSyncResponse(current, prev, c.Query("rev")))
}
