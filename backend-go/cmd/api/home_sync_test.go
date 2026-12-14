package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
)

func testHomeSnapshot(rows []bson.M, settings bson.M, assets homeAssets) *homeSnapshot {
	s := &homeSnapshot{Rows: rows, Sections: homeSections(rows, settings), Assets: assets}
	s.Revision = homeRevision(s)
	return s
}
func TestHomeSyncDeltaAndStableVersion(t *testing.T) {
	a := bson.M{"anime_id": "a", "title": "A", "rating": 8.0}
	b := bson.M{"anime_id": "b", "title": "B"}
	old := testHomeSnapshot([]bson.M{a, b}, nil, homeAssets{"posters": {"A.webp": strings.Repeat("a", 40)}})
	repeat := testHomeSnapshot([]bson.M{{"rating": 8.0, "title": "A", "anime_id": "a"}, b}, nil, old.Assets)
	if old.Revision != repeat.Revision {
		t.Fatal("map ordering changed stable revision")
	}
	if reply := homeSyncResponse(repeat, old, old.Revision); reply["unchanged"] != true || len(reply) != 2 {
		t.Fatal(reply)
	}
	current := testHomeSnapshot([]bson.M{{"anime_id": "a", "title": "Edited", "rating": 8.0}, {"anime_id": "c", "title": "New"}}, bson.M{"hero_ids": bson.A{"c"}}, homeAssets{"posters": {"A.webp": strings.Repeat("b", 40)}})
	diff := homeSyncResponse(current, old, old.Revision)
	if diff["base"] != old.Revision || !reflect.DeepEqual(diff["deleted"], []string{"b"}) || !reflect.DeepEqual(diff["order"], []string{"a", "c"}) || len(diff["rows"].([]bson.M)) != 2 {
		t.Fatal(diff)
	}
	if diff["sections"].(map[string][]string)["hero_ids"][0] != "c" || diff["assets"].(homeAssets)["posters"]["A.webp"] != strings.Repeat("b", 40) {
		t.Fatal(diff)
	}
	full := homeSyncResponse(current, nil, old.Revision)
	if _, ok := full["base"]; ok || len(full["rows"].([]bson.M)) != 2 {
		t.Fatal(full)
	}
}
func TestHomeSyncSectionDefaultsParity(t *testing.T) {
	rows := []bson.M{
		{"anime_id": "a", "title": "A", "rating": 8.0, "year": 2020, "is_ongoing": true, "is_trending": true},
		{"anime_id": "b", "title": "B", "rating": 9.0, "year": 2025, "status": "RELEASING", "is_trending": true, "format": "Movie"},
		{"anime_id": "hub", "title": "Hub", "rating": 99, "is_hub": true, "is_featured": true},
	}
	got := homeSections(rows, nil)
	want := map[string][]string{"ongoing_ids": {"a", "b"}, "trending_ids": {"b", "a"}, "hero_ids": {"b", "a"}, "new_anime_ids": {"b", "a"}, "top_pick_ids": {"b", "a"}, "movie_ids": {"b"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatal(got, want)
	}
	saved := homeSections(rows, bson.M{"hero_ids": bson.A{"a"}, "top_pick_ids": bson.A{}})
	if !reflect.DeepEqual(saved["hero_ids"], []string{"a"}) || len(saved["top_pick_ids"]) != 0 || len(saved["ongoing_ids"]) != 0 || !reflect.DeepEqual(saved["movie_ids"], []string{"b"}) {
		t.Fatal(saved)
	}
	for _, forbidden := range []string{"chat_id", "seasons.telegram_channel_id", "UID", "PR"} {
		if _, ok := homeProjection()[forbidden]; ok {
			t.Fatal("private field included", forbidden)
		}
	}
}
func TestHomeCacheWarmReadAndAdminInvalidation(t *testing.T) {
	s := &apiServer{}
	snapshot := testHomeSnapshot([]bson.M{}, nil, homeAssets{})
	s.home.current = snapshot
	s.home.expires = time.Now().Add(time.Minute)
	// A warm snapshot needs zero database calls; nil DB would panic if read.
	for i := 0; i < 20; i++ {
		current, _, err := s.loadHome(context.Background(), nil)
		if current != snapshot || err != nil {
			t.Fatal(current, err)
		}
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.PUT("/admin", s.invalidateHomeAfter(func(c *gin.Context) { c.Status(200) }))
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("PUT", "/admin", nil))
	if !s.home.expires.IsZero() {
		t.Fatal("successful admin change did not invalidate")
	}
}
func TestHomeAssetManifestFailureRetainsLastGoodVersion(t *testing.T) {
	oldClient := homeAssetClient
	defer func() { homeAssetClient = oldClient }()
	hash := strings.Repeat("a", 40)
	homeAssetClient = &http.Client{Transport: safetyRoundTripper(func(r *http.Request) (*http.Response, error) {
		if strings.Contains(r.URL.Path, "/Banners/") {
			return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader("{}")), Header: http.Header{}}, nil
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"truncated":false,"tree":[{"path":"posters/A.webp","type":"blob","sha":"` + hash + `"},{"path":"posters/a.txt","type":"blob","sha":"` + hash + `"}]}`)), Header: http.Header{}}, nil
	})}
	h := homeCache{assets: homeAssets{"banners": {"B.webp": strings.Repeat("b", 40)}}}
	h.refreshAssets(context.Background())
	if len(h.assets["posters"]) != 1 || h.assets["posters"]["A.webp"] != hash || h.assets["banners"]["B.webp"] != strings.Repeat("b", 40) {
		t.Fatal(h.assets)
	}
}
func BenchmarkHomeSyncUnchanged(b *testing.B) {
	rows := []bson.M{}
	for i := 0; i < 152; i++ {
		rows = append(rows, bson.M{"anime_id": string(rune(1000 + i)), "title": "Anime", "synopsis": strings.Repeat("synopsis ", 60)})
	}
	snapshot := testHomeSnapshot(rows, nil, homeAssets{})
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = homeSyncResponse(snapshot, nil, snapshot.Revision)
	}
}

func TestHomeColdSnapshotTwoReadsThenZero(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("two independent reads", func(mt *mtest.T) {
		// Both synthetic cursors contain the same fixture because the two reads
		// execute concurrently. FindOne uses the first settings document, while
		// the catalogue reader ignores documents without an anime_id.
		docs := []bson.D{
			{{Key: "hero_ids", Value: bson.A{"a"}}, {Key: "top_pick_ids", Value: bson.A{"a"}}},
			{{Key: "anime_id", Value: "a"}, {Key: "title", Value: "Anime A"}, {Key: "rating", Value: 8}},
			{{Key: "anime_id", Value: "b"}, {Key: "title", Value: "Anime B"}},
		}
		ns := mt.DB.Name() + ".mock"
		mt.AddMockResponses(mtest.CreateCursorResponse(0, ns, mtest.FirstBatch, docs...), mtest.CreateCursorResponse(0, ns, mtest.FirstBatch, docs...))
		s := &apiServer{}
		s.home.assetExpires = time.Now().Add(time.Hour)
		s.home.assets = homeAssets{}
		actual, previous, err := s.loadHome(context.Background(), mt.DB)
		if err != nil || previous != nil || len(actual.Rows) != 2 || actual.Sections["hero_ids"][0] != "a" {
			mt.Fatal(actual, previous, err)
		}
		calls := mt.GetAllStartedEvents()
		if len(calls) != 2 {
			mt.Fatal("expected two reads", calls)
		}
		for _, call := range calls {
			if call.CommandName != "find" {
				mt.Fatal(call.CommandName)
			}
		}
		for i := 0; i < 10; i++ {
			again, _, err := s.loadHome(context.Background(), mt.DB)
			if again != actual || err != nil {
				mt.Fatal(again, err)
			}
		}
		if len(mt.GetAllStartedEvents()) != 2 {
			mt.Fatal("warm cache read MongoDB")
		}
	})
}
