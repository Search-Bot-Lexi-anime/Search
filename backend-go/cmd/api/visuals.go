package main

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
)

func normalizeVisualGallery(raw any) ([]bson.M, error) {
	items, ok := raw.([]any)
	if !ok {
		return nil, errVisualGalleryList
	}
	visuals := make([]bson.M, 0, 40)
	seen := make(map[string]struct{}, 40)
	for _, value := range items {
		var item map[string]any
		switch v := value.(type) {
		case string:
			item = map[string]any{"url": v, "label": "Anime Visual"}
		case map[string]any:
			item = v
		case bson.M:
			item = map[string]any(v)
		default:
			continue
		}
		url := strings.TrimSpace(adminStr(item, nil, "url", ""))
		if url == "" {
			url = strings.TrimSpace(adminStr(item, nil, "image_url", ""))
		}
		if !adminURL(url) || url == "" {
			continue
		}
		if _, exists := seen[url]; exists {
			continue
		}
		seen[url] = struct{}{}
		label := adminStr(item, nil, "label", "Anime Visual")
		source := adminStr(item, nil, "source", "catalog-visual")
		if len(label) > 120 { label = label[:120] }
		if len(source) > 80 { source = source[:80] }
		visuals = append(visuals, bson.M{"url": url, "label": label, "source": source})
		if len(visuals) == 40 { break }
	}
	if len(visuals) < 10 {
		return visuals, errVisualGalleryMinimum
	}
	return visuals, nil
}

var (
	errVisualGalleryList = &visualGalleryError{"gallery must be a list"}
	errVisualGalleryMinimum = &visualGalleryError{"At least 10 unique image URLs are required"}
)

type visualGalleryError struct { message string }
func (e *visualGalleryError) Error() string { return e.message }

func (s *apiServer) updateCatalogVisuals(c *gin.Context) {
	if !s.isOwner(c) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Owner authentication required"})
		return
	}
	var payload map[string]any
	if err := c.ShouldBindJSON(&payload); err != nil || payload == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Request body must be a JSON object"})
		return
	}
	visuals, err := normalizeVisualGallery(payload["gallery"])
	if err != nil {
		status := http.StatusUnprocessableEntity
		if err == errVisualGalleryList { status = http.StatusBadRequest }
		c.JSON(status, gin.H{"error": err.Error(), "visual_count": len(visuals)})
		return
	}
	db, ok := s.requireDatabase(c)
	if !ok { return }
	ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
	defer cancel()
	result, err := db.Collection("web_anime_catalog").UpdateOne(ctx,
		bson.M{"anime_id": c.Param("anime_id"), "is_hub": bson.M{"$ne": true}},
		bson.M{"$set": bson.M{"gallery": visuals, "visuals_updated_at": time.Now().UTC()}},
	)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Could not update catalogue visuals"})
		return
	}
	if result.MatchedCount == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Anime not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "anime_id": c.Param("anime_id"), "visual_count": len(visuals)})
}

var _ = mongo.ErrNoDocuments
