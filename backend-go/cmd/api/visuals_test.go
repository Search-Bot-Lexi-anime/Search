package main

import (
	"testing"
)

func TestNormalizeVisualGalleryDeduplicatesAndCaps(t *testing.T) {
	items := []any{
		"https://example.com/one.jpg",
		map[string]any{"url": "https://example.com/one.jpg", "label": "duplicate"},
		map[string]any{"image_url": "https://example.com/two.jpg", "label": "Two"},
	}
	for i := 3; i <= 12; i++ {
		items = append(items, "https://example.com/"+string(rune('a'+i))+".jpg")
	}
	visuals, err := normalizeVisualGallery(items)
	if err != nil { t.Fatal(err) }
	if len(visuals) != 12 { t.Fatalf("got %d unique visuals, want 12", len(visuals)) }
	if visuals[0]["label"] != "Anime Visual" { t.Fatalf("default label=%v", visuals[0]["label"]) }
}

func TestNormalizeVisualGalleryRequiresTenSafeURLs(t *testing.T) {
	if _, err := normalizeVisualGallery("not-a-list"); err != errVisualGalleryList {
		t.Fatalf("expected list validation error, got %v", err)
	}
	items := []any{"https://example.com/a.jpg", "javascript:alert(1)"}
	visuals, err := normalizeVisualGallery(items)
	if err != errVisualGalleryMinimum || len(visuals) != 1 {
		t.Fatalf("expected minimum validation with one accepted URL, visuals=%d err=%v", len(visuals), err)
	}
}

func TestNormalizeVisualGalleryAcceptsExactlyTen(t *testing.T) {
	items := make([]any, 10)
	for i := range items { items[i] = "https://example.com/"+string(rune('a'+i))+".jpg" }
	visuals, err := normalizeVisualGallery(items)
	if err != nil || len(visuals) != 10 { t.Fatalf("visuals=%d err=%v", len(visuals), err) }
}
