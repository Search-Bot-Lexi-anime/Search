package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestTelegramWebhookFailsClosedWithoutSecret(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := newRouterWithWebhookDependencies(nil, "Search", "bot-token", "", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/telegram/webhook", strings.NewReader(`{"update_id":1}`)))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d, want %d", w.Code, http.StatusServiceUnavailable)
	}
}

func TestTelegramWebhookRejectsInvalidSecretBeforeDatabaseAccess(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := newRouterWithWebhookDependencies(nil, "Search", "bot-token", "expected-secret", nil)
	w := httptest.NewRecorder()
	q := httptest.NewRequest(http.MethodPost, "/telegram/webhook", strings.NewReader(`{"update_id":1}`))
	q.Header.Set("X-Telegram-Bot-Api-Secret-Token", "wrong-secret")
	r.ServeHTTP(w, q)
	if w.Code != http.StatusForbidden {
		t.Fatalf("status=%d, want %d", w.Code, http.StatusForbidden)
	}
}

func TestTelegramWebhookValidatesUpdateBeforeDatabaseAccess(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := newRouterWithWebhookDependencies(nil, "Search", "bot-token", "expected-secret", nil)
	for _, body := range []string{`{}`, `{"update_id":-1}`, `{"update_id":"not-a-number"}`} {
		w := httptest.NewRecorder()
		q := httptest.NewRequest(http.MethodPost, "/telegram/webhook", strings.NewReader(body))
		q.Header.Set("Content-Type", "application/json")
		q.Header.Set("X-Telegram-Bot-Api-Secret-Token", "expected-secret")
		r.ServeHTTP(w, q)
		if w.Code != http.StatusBadRequest {
			t.Errorf("body=%s status=%d, want %d", body, w.Code, http.StatusBadRequest)
		}
	}
}


func TestTelegramWebhookRejectsUnportedUpdateTypes(t *testing.T) {
	// Message, callback_query, channel_post and other bot updates must not be
	// acknowledged as processed until their legacy handlers have Go parity.
	s := &apiServer{botToken: "bot-token"}
	if err := s.processTelegramUpdate(nil, nil, telegramUpdateEnvelope{}); !errors.Is(err, errUnsupportedTelegramUpdate) {
		t.Fatalf("unsupported update error=%v, want %v", err, errUnsupportedTelegramUpdate)
	}
}

func TestTelegramInviteAlreadyInactiveRecognizesKnownTelegramErrors(t *testing.T) {
	for _, message := range []string{
		"INVITE_HASH_EXPIRED",
		"INVITE_HASH_INVALID",
		"Invite link has expired",
		"Invite link is expired",
		"Invite link already revoked",
	} {
		if !telegramInviteAlreadyInactive(assertError(message)) {
			t.Errorf("expected inactive invite marker in %q", message)
		}
	}
	if telegramInviteAlreadyInactive(nil) {
		t.Fatal("nil error must not be considered an inactive invite")
	}
}

type testError string

func (e testError) Error() string { return string(e) }

func assertError(message string) error { return testError(message) }
