package main

import (
	"errors"
	"go.mongodb.org/mongo-driver/bson"
	"net/url"
	"os"
	"strings"
	"time"
)

// Vercel instances use durable triggers, not process-lifetime tickers. In
// particular, a preview must not consume production jobs on startup.
func inProcessWorkersEnabled() bool { return strings.TrimSpace(os.Getenv("VERCEL")) == "" }

type redactedTelegramError struct {
	message string
	cause   error
}

func (e *redactedTelegramError) Error() string { return e.message }
func (e *redactedTelegramError) Unwrap() error { return e.cause }

// http.Client errors include the request URL, which contains the bot token.
// Keep errors.Is semantics without leaking that URL to logs, APIs or MongoDB.
func redactTelegramError(err error, token string) error {
	if err == nil {
		return nil
	}
	message := err.Error()
	var transportError *url.Error
	if errors.As(err, &transportError) {
		message = "Telegram transport request failed"
	}
	if token != "" {
		message = strings.ReplaceAll(message, token, "[redacted]")
		message = strings.ReplaceAll(message, url.QueryEscape(token), "[redacted]")
	}
	return &redactedTelegramError{message: message, cause: err}
}

// The atomic update must exclude completion that raced with the earlier read.
func telegramReclaimFilter(updateID int64, now time.Time) bson.M {
	return bson.M{"_id": updateID, "status": bson.M{"$ne": "processed"}, "$or": bson.A{
		bson.M{"status": "failed"}, bson.M{"lease_until": bson.M{"$lte": now}}, bson.M{"lease_until": bson.M{"$exists": false}},
	}}
}
