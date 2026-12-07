package main

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/bson"
)

func TestVisualSimilarityRanksExactAndNearTitles(t *testing.T) {
	if got:=visualSimilarity("Demon Slayer","Demon Slayer");got!=100{t.Fatalf("exact score=%d",got)}
	if got:=visualSimilarity("Demon Slayr","Demon Slayer");got<85{t.Fatalf("near-match score=%d",got)}
	if got:=visualSimilarity("Demon Slayer","Korean Drama");got>40{t.Fatalf("unrelated score=%d",got)}
}
func TestVisualAliasesIncludesCatalogueAliases(t *testing.T) {
	aliases:=visualAliases(bson.M{"title":"Primary","anilist_query":"Romanized","alt_titles":bson.A{"Alias"}})
	if len(aliases)<3{t.Fatalf("aliases=%v",aliases)}
	if bestVisualMatch(aliases,"Alias","Original")!=100{t.Fatal("alternate title was not matched")}
}

func TestVisualFallbackHelpers(t *testing.T) {
 if got:=pickVisualURL(map[string]string{"large":"https://cdn.example/poster.jpg","original":"https://cdn.example/original.jpg"},"original","large");got!="https://cdn.example/original.jpg"{t.Fatalf("unexpected image choice %q",got)}
 if got:=visualPortraitURL("https://cdn.example/poster.jpg");got==""||!strings.Contains(got,"fit=cover")||!strings.Contains(got,"h=1600"){t.Fatalf("portrait delivery URL not configured: %q",got)}
 if got:=visualPortraitURL("javascript:alert(1)");got!=""{t.Fatalf("unsafe URL accepted: %q",got)}
}

type visualRoundTripFunc func(*http.Request) (*http.Response, error)

func (fn visualRoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

func TestDiscoverFallbackVisualsRequiresVerifiedTitle(t *testing.T) {
	client := &visualHTTPClient{client: &http.Client{Transport: visualRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		body := `{"data":[]}`
		if req.URL.Host == "kitsu.io" {
			body = `{"data":[{"attributes":{"canonicalTitle":"Demon Slayer","titles":{"en":"Demon Slayer"},"posterImage":{"original":"https://cdn.example/demon-slayer.jpg"},"coverImage":{"original":"https://cdn.example/demon-slayer-cover.jpg"}}}]}`
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})}}
	verified := discoverFallbackVisuals(context.Background(), client, []string{"Demon Slayer"}, "Demon Slayer")
	if verified.Source != "kitsu" || verified.Poster != "https://cdn.example/demon-slayer.jpg" || verified.Banner != "https://cdn.example/demon-slayer-cover.jpg" {
		t.Fatalf("verified fallback was not selected: %#v", verified)
	}
	if len(verified.Gallery) != 2 || verified.Mobile == "" {
		t.Fatalf("verified fallback gallery/mobile image missing: %#v", verified)
	}

	mismatchClient := &visualHTTPClient{client: &http.Client{Transport: visualRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		body := `{"data":[]}`
		if req.URL.Host == "kitsu.io" {
			body = `{"data":[{"attributes":{"canonicalTitle":"Unrelated Korean Drama","titles":{"en":"Unrelated Korean Drama"},"posterImage":{"original":"https://cdn.example/wrong.jpg"}}}]}`
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})}}
	mismatch := discoverFallbackVisuals(context.Background(), mismatchClient, []string{"Demon Slayer"}, "Demon Slayer")
	if len(mismatch.Gallery) != 0 || mismatch.Poster != "" || mismatch.Banner != "" {
		t.Fatalf("unrelated artwork was accepted: %#v", mismatch)
	}
}
