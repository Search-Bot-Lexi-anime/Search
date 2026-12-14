package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
)

func TestPreferenceCodecBoundsAndDeduplicatesLegacy(t *testing.T) {
	events := []preferenceEvent{}
	for i := 0; i < 12; i++ {
		events = append(events, preferenceEvent{ID: strconv.Itoa(i), Saved: true, Watched: i == 0, Genres: []string{"Action", "Action", "Romance"}})
		if i == 0 {
			events = append(events, events[0])
		}
	}
	raw := encodePreference(events)
	decoded := parsePreference(raw)
	if len(decoded) != 10 || len(preferenceSaved(decoded)) != 10 || !decoded[0].Watched || !strings.HasPrefix(raw, "action:10,romance:10|#") || strings.ContainsAny(raw, "[{") {
		t.Fatal(raw, decoded)
	}
	if strings.Contains(encodePreference([]preferenceEvent{{ID: "hi|bad", Saved: true, Genres: []string{"Action"}}}), "hi|bad") {
		t.Fatal("unsafe delimiter accepted")
	}
}
func TestPreferenceCompactMigration(t *testing.T) {
	old := "action:2,romance:1|a~s~action.romance;b~w~action"
	if raw := encodePreference(parsePreference(old)); raw != "action:2,romance:1|#a~s~0.1;b~w~0" {
		t.Fatal(raw)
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
func TestLegacyDevicePreferenceReadOnly(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	for _, tc := range []struct{ name, stored, want string }{
		{"existing", "action:2,romance:1|a~s~action.romance;b~w~action", "action:2,romance:1|#a~s~0.1;b~w~0"},
		{"intentionally_empty", "|", "|"},
	} {
		mt.Run(tc.name, func(mt *mtest.T) {
			mt.AddMockResponses(mtest.CreateCursorResponse(0, mt.DB.Name()+".users", mtest.FirstBatch, bson.D{{Key: "PR", Value: tc.stored}}))
			raw, err := (&apiServer{}).legacyDevicePreference(context.Background(), mt.DB, "123")
			if err != nil || raw != tc.want {
				mt.Fatal(raw, err)
			}
			events := mt.GetAllStartedEvents()
			if len(events) != 1 || events[0].CommandName != "find" {
				mt.Fatal("migration must only read user PR", events)
			}
		})
	}
	mt.Run("legacy_saved", func(mt *mtest.T) {
		ns := mt.DB.Name()
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, ns+".users", mtest.FirstBatch),
			mtest.CreateCursorResponse(0, ns+".web_user_saved", mtest.FirstBatch, bson.D{{Key: "anime_ids", Value: bson.A{"a", "a", "b"}}}),
			mtest.CreateCursorResponse(0, ns+".web_anime_catalog", mtest.FirstBatch, bson.D{{Key: "anime_id", Value: "a"}, {Key: "genres", Value: bson.A{"Action"}}}, bson.D{{Key: "anime_id", Value: "b"}, {Key: "genres", Value: bson.A{"Romance"}}}),
		)
		raw, err := (&apiServer{}).legacyDevicePreference(context.Background(), mt.DB, "123")
		if err != nil || raw != "action:1,romance:1|#b~s~1;a~s~0" {
			mt.Fatal(raw, err)
		}
		events := mt.GetAllStartedEvents()
		if len(events) != 3 {
			mt.Fatal(events)
		}
		for _, event := range events {
			if event.CommandName != "find" {
				mt.Fatal("unexpected write", event.CommandName)
			}
		}
	})
	mt.Run("new_user", func(mt *mtest.T) {
		ns := mt.DB.Name()
		mt.AddMockResponses(mtest.CreateCursorResponse(0, ns+".users", mtest.FirstBatch), mtest.CreateCursorResponse(0, ns+".web_user_saved", mtest.FirstBatch))
		raw, err := (&apiServer{}).legacyDevicePreference(context.Background(), mt.DB, "123")
		if err != nil || raw != "" {
			mt.Fatal(raw, err)
		}
		for _, event := range mt.GetAllStartedEvents() {
			if event.CommandName != "find" {
				mt.Fatal(event.CommandName)
			}
		}
	})
}
func TestStalePreferenceWritesDoNotRequireDatabase(t *testing.T) {
	token := "test-bot-token"
	values := url.Values{"auth_date": {strconv.FormatInt(time.Now().Unix(), 10)}, "user": {`{"id":123456789}`}}
	secretMAC := hmac.New(sha256.New, []byte("WebAppData"))
	secretMAC.Write([]byte(token))
	checkMAC := hmac.New(sha256.New, secretMAC.Sum(nil))
	checkMAC.Write([]byte("auth_date=" + values.Get("auth_date") + "\nuser=" + values.Get("user")))
	values.Set("hash", hex.EncodeToString(checkMAC.Sum(nil)))
	s := &apiServer{botToken: token}
	router := gin.New()
	router.PUT("/api/saved", s.devicePreferenceOnly)
	router.POST("/api/activity", s.devicePreferenceOnly)
	for _, ep := range []struct{ method, path string }{{"PUT", "/api/saved"}, {"POST", "/api/activity"}} {
		req := httptest.NewRequest(ep.method, ep.path, strings.NewReader("{}"))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Fatal(w.Code)
		}
		req = httptest.NewRequest(ep.method, ep.path, strings.NewReader("{}"))
		req.Header.Set("X-Telegram-Init-Data", values.Encode())
		w = httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusGone {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}
