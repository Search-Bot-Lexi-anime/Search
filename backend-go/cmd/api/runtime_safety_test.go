package main

import (
	"context"
	"errors"
	"go.mongodb.org/mongo-driver/bson"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

type safetyRoundTripper func(*http.Request) (*http.Response, error)

func (f safetyRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestVercelDoesNotStartInProcessWorkers(t *testing.T) {
	for _, v := range []string{"1", "true"} {
		t.Setenv("VERCEL", v)
		if inProcessWorkersEnabled() {
			t.Fatal("Vercel must not start tickers")
		}
	}
	t.Setenv("VERCEL", "")
	if !inProcessWorkersEnabled() {
		t.Fatal("standalone behavior changed")
	}
}
func TestTelegramTransportErrorDoesNotExposeToken(t *testing.T) {
	const token = "123456:TEST_ONLY_SECRET"
	c := &http.Client{Transport: safetyRoundTripper(func(r *http.Request) (*http.Response, error) {
		if !strings.Contains(r.URL.Path, token) {
			t.Fatal("credential URL not exercised")
		}
		return nil, context.DeadlineExceeded
	})}
	err := callTelegramWithClient(context.Background(), c, token, "getMe", map[string]any{}, nil)
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), token) || strings.Contains(err.Error(), "api.telegram.org/bot") {
		t.Fatal("credential leaked")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("error identity lost")
	}
}
func TestTelegramAPIErrorRedactsSecret(t *testing.T) {
	const token = "123456:TEST_ONLY_SECRET"
	c := &http.Client{Transport: safetyRoundTripper(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 400, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"ok":false,"description":"invalid ` + token + `"}`))}, nil
	})}
	err := callTelegramWithClient(context.Background(), c, token, "getMe", map[string]any{}, nil)
	if err == nil || strings.Contains(err.Error(), token) {
		t.Fatal("API error not redacted")
	}
}
func TestTelegramResponseContractIsUnchanged(t *testing.T) {
	c := &http.Client{Transport: safetyRoundTripper(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"ok":true,"result":{"invite_link":"https://t.me/+test"}}`))}, nil
	})}
	var result telegramAPIResponse
	if err := callTelegramWithClient(context.Background(), c, "test-token", "createChatInviteLink", map[string]any{}, &result); err != nil {
		t.Fatal(err)
	}
	if result.Result.InviteLink != "https://t.me/+test" {
		t.Fatal("response contract changed")
	}
}
func TestRedactionHandlesEncodedTokenAndNil(t *testing.T) {
	if redactTelegramError(nil, "secret") != nil {
		t.Fatal("nil changed")
	}
	token := "123456:TEST_ONLY_SECRET"
	if strings.Contains(redactTelegramError(errors.New(url.QueryEscape(token)), token).Error(), url.QueryEscape(token)) {
		t.Fatal("encoded secret leaked")
	}
}
func TestCompletedWebhookCannotBeReclaimed(t *testing.T) {
	f := telegramReclaimFilter(123, time.Now().UTC())
	s, ok := f["status"].(bson.M)
	if !ok || s["$ne"] != "processed" {
		t.Fatal("completed update can be reclaimed")
	}
	if f["_id"] != int64(123) {
		t.Fatal("reclaim not scoped to one update")
	}
}
