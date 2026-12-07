package main

import (
	"context"
	"crypto/hmac"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

type telegramUpdateEnvelope struct {
	UpdateID        *int64                    `json:"update_id"`
	Message *tgMessage `json:"message,omitempty"`
	EditedMessage *tgMessage `json:"edited_message,omitempty"`
	ChannelPost *tgMessage `json:"channel_post,omitempty"`
	CallbackQuery *tgCallback `json:"callback_query,omitempty"`
	ChatJoinRequest *telegramJoinRequestEvent `json:"chat_join_request,omitempty"`
	ChatMember      *telegramChatMemberEvent  `json:"chat_member,omitempty"`
}

type telegramJoinRequestEvent struct {
	Chat       telegramEventChat  `json:"chat"`
	InviteLink *telegramInviteRef `json:"invite_link,omitempty"`
}

type telegramChatMemberEvent struct {
	Chat          telegramEventChat  `json:"chat"`
	NewChatMember struct {
		Status string `json:"status"`
	} `json:"new_chat_member"`
	InviteLink *telegramInviteRef `json:"invite_link,omitempty"`
}

type telegramEventChat struct {
	ID int64 `json:"id"`
}

type telegramInviteRef struct {
	InviteLink string `json:"invite_link"`
}

var errUnsupportedTelegramUpdate = errors.New("Telegram update type is not yet supported by the Go bot")

func (s *apiServer) telegramWebhook(c *gin.Context) {
	if strings.TrimSpace(s.webhookSecret) == "" {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Telegram webhook secret is not configured"})
		return
	}
	provided := c.GetHeader("X-Telegram-Bot-Api-Secret-Token")
	if !hmac.Equal([]byte(provided), []byte(s.webhookSecret)) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Unauthorized"})
		return
	}

	var update telegramUpdateEnvelope
	if err := c.ShouldBindJSON(&update); err != nil || update.UpdateID == nil || *update.UpdateID < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "A valid Telegram update_id is required"})
		return
	}
	db, ok := s.requireDatabase(c)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 18*time.Second)
	defer cancel()

	updateID := *update.UpdateID
	claimed, err := claimTelegramUpdate(ctx, db.Collection("telegram_webhook_updates"), updateID)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Telegram update could not be claimed safely"})
		return
	}
	if !claimed {
		var existing struct {
			Status string `bson:"status"`
		}
		err := db.Collection("telegram_webhook_updates").FindOne(ctx, bson.M{"_id": updateID}).Decode(&existing)
		if err == nil && existing.Status == "processed" {
			c.JSON(http.StatusOK, gin.H{"ok": true, "duplicate": true})
			return
		}
		c.Header("Retry-After", "5")
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Telegram update is already being processed"})
		return
	}

	if err := s.processTelegramUpdate(ctx, db, update); err != nil {
		_, _ = db.Collection("telegram_webhook_updates").UpdateOne(ctx, bson.M{"_id": updateID}, bson.M{
			"$set": bson.M{"status": "failed", "last_error": truncateWebhookError(err.Error()), "lease_until": time.Now().UTC()},
		})
		if errors.Is(err, errUnsupportedTelegramUpdate) {
			c.JSON(http.StatusNotImplemented, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusBadGateway, gin.H{"error": "Telegram update processing failed"})
		return
	}

	_, err = db.Collection("telegram_webhook_updates").UpdateOne(ctx, bson.M{"_id": updateID}, bson.M{
		"$set": bson.M{"status": "processed", "processed_at": time.Now().UTC()},
		"$unset": bson.M{"lease_until": "", "last_error": ""},
	})
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Telegram update completion could not be persisted"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "processed": true})
}

func claimTelegramUpdate(ctx context.Context, coll *mongo.Collection, updateID int64) (bool, error) {
	now := time.Now().UTC()
	_, _ = coll.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys: bson.D{{Key: "created_at", Value: 1}},
		Options: options.Index().SetExpireAfterSeconds(7 * 24 * 60 * 60).SetName("telegram_webhook_updates_ttl"),
	})
	created, err := coll.UpdateOne(ctx, bson.M{"_id": updateID}, bson.M{
		"$setOnInsert": bson.M{"status": "processing", "created_at": now, "lease_until": now.Add(90 * time.Second)},
	}, options.Update().SetUpsert(true))
	if err != nil {
		return false, err
	}
	if created.UpsertedCount == 1 {
		return true, nil
	}

	var existing struct {
		Status    string    `bson:"status"`
		LeaseUntil time.Time `bson:"lease_until"`
	}
	if err := coll.FindOne(ctx, bson.M{"_id": updateID}).Decode(&existing); err != nil {
		return false, err
	}
	if existing.Status == "processed" || (existing.Status == "processing" && existing.LeaseUntil.After(now)) {
		return false, nil
	}
	result, err := coll.UpdateOne(ctx, bson.M{
		"_id": updateID,
		"$or": bson.A{
			bson.M{"status": "failed"},
			bson.M{"lease_until": bson.M{"$lte": now}},
			bson.M{"lease_until": bson.M{"$exists": false}},
		},
	}, bson.M{"$set": bson.M{
		"status": "processing", "lease_until": now.Add(90 * time.Second), "last_error": nil,
	}})
	if err != nil {
		return false, err
	}
	return result.ModifiedCount == 1, nil
}

func (s *apiServer) processTelegramUpdate(ctx context.Context, db *mongo.Database, update telegramUpdateEnvelope) error {
	var chatID int64
	var inviteLink string
	switch {
	case update.Message != nil || update.EditedMessage != nil || update.ChannelPost != nil:
		message:=update.Message; if message==nil { message=update.EditedMessage }; if message==nil { message=update.ChannelPost }
		return s.processBotMessage(ctx,db,*message)
	case update.CallbackQuery != nil:
		return s.processBotCallback(ctx,db,*update.CallbackQuery)
	case update.ChatJoinRequest != nil:
		chatID = update.ChatJoinRequest.Chat.ID
		if update.ChatJoinRequest.InviteLink != nil {
			inviteLink = strings.TrimSpace(update.ChatJoinRequest.InviteLink.InviteLink)
		}
	case update.ChatMember != nil:
		status := update.ChatMember.NewChatMember.Status
		if status != "member" && status != "administrator" && status != "creator" {
			return nil
		}
		chatID = update.ChatMember.Chat.ID
		if update.ChatMember.InviteLink != nil {
			inviteLink = strings.TrimSpace(update.ChatMember.InviteLink.InviteLink)
		}
	default:
		return errUnsupportedTelegramUpdate
	}
	if chatID == 0 || inviteLink == "" {
		return nil
	}

	links := db.Collection("web_active_links")
	var record struct {
		ChatID int64  `bson:"chat_id"`
		Link   string `bson:"invite_link"`
	}
	err := links.FindOne(ctx, bson.M{"invite_link": inviteLink}).Decode(&record)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil // Only revoke invite links created and tracked by this application.
	}
	if err != nil {
		return fmt.Errorf("lookup tracked invite: %w", err)
	}
	if record.ChatID != 0 {
		chatID = record.ChatID
	}
	if record.Link == "" {
		record.Link = inviteLink
	}
	err = callTelegram(ctx, s.botToken, "revokeChatInviteLink", map[string]any{
		"chat_id": chatID, "invite_link": record.Link,
	}, nil)
	if err != nil && !telegramInviteAlreadyInactive(err) {
		return fmt.Errorf("revoke tracked invite: %w", err)
	}
	if _, err := links.DeleteOne(ctx, bson.M{"invite_link": record.Link}); err != nil {
		return fmt.Errorf("remove revoked invite record: %w", err)
	}
	return nil
}

func telegramInviteAlreadyInactive(err error) bool {
	if err == nil {
		return false
	}
	description := strings.ToLower(err.Error())
	for _, marker := range []string{"invite_hash_expired", "invite_hash_invalid", "invite link has expired", "invite link is expired", "already revoked"} {
		if strings.Contains(description, marker) {
			return true
		}
	}
	return false
}

func truncateWebhookError(value string) string {
	if len(value) > 500 {
		return value[:500]
	}
	return value
}
