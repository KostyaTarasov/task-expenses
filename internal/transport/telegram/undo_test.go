package telegram

import (
	"encoding/json"
	"testing"

	"github.com/go-telegram/bot/models"
)

func TestReactionSurvivesInboxQueue(t *testing.T) {
	update := &models.Update{ID: 5, MessageReaction: &models.MessageReactionUpdated{
		Chat: models.Chat{ID: 1, Type: models.ChatTypePrivate}, MessageID: 3, User: &models.User{ID: 1},
		NewReaction: []models.ReactionType{{Type: models.ReactionTypeTypeEmoji, ReactionTypeEmoji: &models.ReactionTypeEmoji{Type: models.ReactionTypeTypeEmoji, Emoji: undoReaction}}},
	}}
	raw, err := json.Marshal(update)
	if err != nil {
		t.Fatal(err)
	}
	var queued models.Update
	if err := json.Unmarshal(raw, &queued); err != nil {
		t.Fatal(err)
	}
	if user, _ := inboxRoute(&queued); user != 1 || !addedReaction(queued.MessageReaction, undoReaction) {
		t.Fatalf("reaction lost in queue: %s", raw)
	}
}
