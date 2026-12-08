package main

import (
	"testing"
)

func validFixedArtworkPayload() map[string]any {
	return map[string]any{
		"title": "Example Anime",
		"poster_url": "https://images.example/poster.jpg",
		"poster_source": "Crunchyroll",
		"banner_url": "https://images.example/desktop.jpg",
		"banner_source": "TMDB",
		"mobile_banner_url": "https://images.example/mobile.jpg",
		"mobile_banner_source": "Crunchyroll",
	}
}

func TestBuildAdminCatalogDocumentRequiresBannerArtworkAndSources(t *testing.T) {
	required := []string{
		"banner_url", "banner_source",
		"mobile_banner_url", "mobile_banner_source",
	}
	for _, field := range required {
		t.Run(field, func(t *testing.T) {
			payload := validFixedArtworkPayload()
			delete(payload, field)
			if _, err := buildAdminCatalogDocument(payload, nil); err == nil {
				t.Fatalf("expected %s to be required", field)
			}
		})
	}
	if _, err := buildAdminCatalogDocument(validFixedArtworkPayload(), nil); err != nil {
		t.Fatalf("complete fixed artwork payload should be accepted: %v", err)
	}
}

func TestAdminPosterFieldsAreRepositoryOwned(t *testing.T) {
 doc, err := buildAdminCatalogDocument(validFixedArtworkPayload(), nil)
 if err != nil { t.Fatal(err) }
 if doc["poster_url"] != "" || doc["poster_source"] != "Posters repository" { t.Fatalf("external poster URL should not be retained: %#v", doc) }
}

func TestAdminGalleryRequiresSourceAttribution(t *testing.T) {
	_, err := adminGallery([]any{
		map[string]any{"url": "https://images.example/gallery.jpg", "label": "Key visual"},
	})
	if err == nil {
		t.Fatal("gallery image without source attribution should be rejected")
	}

	items, err := adminGallery([]any{
		map[string]any{"url": "https://images.example/gallery.jpg", "label": "Key visual", "source": "Crunchyroll"},
	})
	if err != nil {
		t.Fatalf("gallery image with source attribution should be accepted: %v", err)
	}
	if len(items) != 1 || items[0]["source"] != "Crunchyroll" {
		t.Fatalf("gallery source attribution was not preserved: %#v", items)
	}
}
