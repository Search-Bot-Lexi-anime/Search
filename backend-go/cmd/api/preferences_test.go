package main

import (
	"context"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
	"strings"
	"testing"
)

func TestSingleStringPreferenceRoundTripAndTenUnique(t *testing.T) {
	events := []preferenceEvent{}
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"} {
		events = touchPreference(events, id, id == "j", []string{"Romance", "Action"})
	}
	events = touchPreference(events, "a", true, []string{"Romance", "Action"})
	if len(events) != 10 || events[0].ID != "a" {
		t.Fatalf("repeat must move to top without duplicate: %#v", events)
	}
	events = touchPreference(events, "k", false, []string{"Comedy"})
	if len(events) != 10 || events[0].ID != "k" {
		t.Fatalf("must cap at ten events: %#v", events)
	}
	for _, e := range events {
		if e.ID == "b" {
			t.Fatal("oldest entry was not evicted")
		}
	}
	raw := encodePreference(events)
	if strings.Contains(raw, "[") || strings.Contains(raw, "{") {
		t.Fatal("PR must remain one scalar string")
	}
	if !strings.Contains(raw, "romance:9") || !strings.Contains(raw, "action:9") || !strings.Contains(raw, "comedy:1") {
		t.Fatalf("wrong genre scores: %q", raw)
	}
	decoded := parsePreference(raw)
	if len(decoded) != 10 || decoded[1].ID != "a" || !decoded[1].Saved {
		t.Fatalf("PR history roundtrip failed: %#v", decoded)
	}
	if len(preferenceSaved(decoded)) != 2 {
		t.Fatal("saved flags lost")
	}
}
func TestPreferenceRepeatDoesNotDoubleCount(t *testing.T) {
	events := touchPreference(nil, "my-anime", true, []string{"Action", "Action", "Romance"})
	events = touchPreference(events, "my-anime", true, []string{"Action", "Romance"})
	raw := encodePreference(events)
	if len(events) != 1 || !strings.HasPrefix(raw, "action:1,romance:1|") {
		t.Fatalf("duplicate counts in %q", raw)
	}
}
func TestPreferenceIDsAreBoundedAndSafe(t *testing.T) {
	events := []preferenceEvent{{ID: "hi|bad", Saved: true, Genres: []string{"Action"}}}
	if strings.Contains(encodePreference(events), "hi|bad") {
		t.Fatal("unsafe delimiter accepted")
	}
}

func TestWatchThenSavePreservesOnePreferenceRecord(t *testing.T) {
	events := touchPreference(nil, "one-piece", false, []string{"Adventure"})
	events = touchPreference(events, "one-piece", true, []string{"Adventure"})
	raw := encodePreference(events)
	if len(events) != 1 || !strings.Contains(raw, "adventure:1|#one-piece~b~0") {
		t.Fatal(raw)
	}
	decoded := parsePreference(raw)
	if len(decoded) != 1 || !decoded[0].Saved || !decoded[0].Watched {
		t.Fatalf("watched and saved flag lost: %#v", decoded)
	}
	decoded[0].Saved = false
	if got := encodePreference(decoded); !strings.Contains(got, "adventure:1|#one-piece~w~0") {
		t.Fatal("Unsave erased watch history: " + got)
	}
}

func TestPreferenceCompactMigrationAndWatchSaveUnsave(t *testing.T) {
	old := "action:2,romance:1|a~s~action.romance;b~w~action"
	events := parsePreference(old)
	raw := encodePreference(events)
	if raw != "action:2,romance:1|#a~s~0.1;b~w~0" {
		t.Fatal(raw)
	}
	events = applyPreferenceAction(parsePreference(raw), "a", "watch", []string{"Action", "Romance"})
	if raw = encodePreference(events); raw != "action:2,romance:1|#a~b~0.1;b~w~0" {
		t.Fatal(raw)
	}
	events = applyPreferenceAction(events, "a", "unsave", nil)
	if raw = encodePreference(events); raw != "action:2,romance:1|#a~w~0.1;b~w~0" {
		t.Fatal(raw)
	}
	events = applyPreferenceAction(events, "c", "save", []string{"Comedy"})
	events = applyPreferenceAction(events, "c", "unsave", nil)
	if got := encodePreference(events); got != raw {
		t.Fatal(got)
	}
}
func TestPreferenceScoresIgnoreNonGenreCatalogueCategories(t *testing.T) {
	genres := genresFromAnime(bson.M{"genres": bson.A{"Action", "Action", "Sci-Fi"}, "categories": bson.A{"ongoing", "hindi", "movie"}})
	if got := strings.Join(genres, ","); got != "action,scifi" {
		t.Fatal(got)
	}
	if len(genresFromAnime(bson.M{"categories": bson.A{"movie", "hindi"}})) != 0 {
		t.Fatal("non-genre data entered PR")
	}
}
func TestPreferenceCASPreservesConcurrentSave(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("concurrent save before watch", func(mt *mtest.T) {
		ns := mt.DB.Name() + ".users"
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, ns, mtest.FirstBatch, bson.D{{Key: "PR", Value: "|"}}),
			mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 0}, bson.E{Key: "nModified", Value: 0}),
			mtest.CreateCursorResponse(0, ns, mtest.FirstBatch, bson.D{{Key: "PR", Value: "action:1|#a~s~0"}}),
			mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}, bson.E{Key: "nModified", Value: 1}),
		)
		s := &apiServer{}
		raw, err := s.mutateUserPreference(context.Background(), mt.DB, "123", func(events []preferenceEvent) []preferenceEvent {
			return applyPreferenceAction(events, "a", "watch", []string{"Action"})
		})
		if err != nil || raw != "action:1|#a~b~0" {
			mt.Fatal(raw, err)
		}
	})
}
func TestPreferenceEmptyIsInitializedAndNoWriteForUnchanged(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("existing user", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateCursorResponse(0, mt.DB.Name()+".users", mtest.FirstBatch, bson.D{{Key: "PR", Value: "|"}}))
		s := &apiServer{}
		raw, err := s.mutateUserPreference(context.Background(), mt.DB, "123", func(events []preferenceEvent) []preferenceEvent { return events })
		if err != nil || raw != "|" {
			mt.Fatal(raw, err)
		}
		for _, event := range mt.GetAllStartedEvents() {
			if event.CommandName == "update" {
				mt.Fatal("read-only preference caused unnecessary write")
			}
		}
		result := preferenceResponse(raw)
		if result["PR"] != "|" || len(result["anime_ids"].([]string)) != 0 {
			mt.Fatal(result)
		}
	})
}
