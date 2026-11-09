package telegram

import (
	"encoding/json"
	"testing"

	"github.com/go-telegram/bot/models"
)

func TestRememberUndoEvictsOldestReply(t *testing.T) {
	h := &Handler{}
	for id := 1; id <= undoPerChat+1; id++ {
		h.rememberUndo(1, []int{id}, []int64{int64(id)}, nil)
	}
	if _, ok := h.undoEntry(1, 1, false); ok {
		t.Fatal("oldest reply kept over the limit")
	}
	for id := 2; id <= undoPerChat+1; id++ {
		if _, ok := h.undoEntry(1, id, false); !ok {
			t.Fatalf("reply %d evicted instead of the oldest", id)
		}
	}
}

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
