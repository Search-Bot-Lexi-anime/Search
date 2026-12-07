package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"strconv"
	"testing"
	"time"
)

func TestTelegramUserIDAcceptsValidSignedInitData(t *testing.T) {
	token := "test-bot-token"
	values := url.Values{
		"auth_date": {strconv.FormatInt(time.Now().Unix(), 10)},
		"user": {`{"id":123456789,"first_name":"Lexi"}`},
	}
	keys := []string{"auth_date", "user"}
	check := "auth_date=" + values.Get("auth_date") + "\nuser=" + values.Get("user")
	secretMAC := hmac.New(sha256.New, []byte("WebAppData"))
	secretMAC.Write([]byte(token))
	checkMAC := hmac.New(sha256.New, secretMAC.Sum(nil))
	checkMAC.Write([]byte(check))
	values.Set("hash", hex.EncodeToString(checkMAC.Sum(nil)))
	if got := telegramUserID(values.Encode(), token); got != "123456789" {
		t.Fatalf("telegramUserID()=%q, want %q (keys=%v)", got, "123456789", keys)
	}
}

func TestTelegramUserIDRejectsExpiredSignedInitData(t *testing.T) {
	token := "test-bot-token"
	values := url.Values{"auth_date": {"1"}, "user": {`{"id":123456789}`}}
	check := "auth_date=1\nuser=" + values.Get("user")
	secretMAC := hmac.New(sha256.New, []byte("WebAppData"))
	secretMAC.Write([]byte(token))
	checkMAC := hmac.New(sha256.New, secretMAC.Sum(nil))
	checkMAC.Write([]byte(check))
	values.Set("hash", hex.EncodeToString(checkMAC.Sum(nil)))
	if got := telegramUserID(values.Encode(), token); got != "" {
		t.Fatalf("expired initData returned user %q", got)
	}
}
