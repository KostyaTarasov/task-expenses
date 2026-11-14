package telegram

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/KostyaTarasov/task-expenses/internal/app/profile"
	"github.com/go-telegram/bot/models"
)

type deletedProfile struct {
	ids []int64
}

func (d *deletedProfile) DeleteProfile(_ context.Context, userID int64) error {
	d.ids = append(d.ids, userID)
	return nil
}

func TestDeleteMeRequiresPrivateConfirmation(t *testing.T) {
	f := newFeedbackBot(t)
	store := &deletedProfile{}
	f.handler.WithProfile(profile.New(store))
	f.message(1, 7, "/delete_me", false)
	prompt := f.fake.find(t, "sendMessage", "7", textProfileDeleteConfirm)
	var markup models.InlineKeyboardMarkup
	if err := json.Unmarshal([]byte(prompt.form["reply_markup"]), &markup); err != nil {
		t.Fatal(err)
	}
	if len(markup.InlineKeyboard) != 1 || len(markup.InlineKeyboard[0]) != 2 {
		t.Fatalf("unexpected confirmation buttons: %+v", markup)
	}
	buttons := markup.InlineKeyboard[0]
	feedbackAdminClick(f, 8, 8, models.ChatTypePrivate, buttons[0].CallbackData)
	feedbackAdminClick(f, 7, -10, models.ChatTypeGroup, buttons[0].CallbackData)
	if len(store.ids) != 0 {
		t.Fatalf("deleted without valid confirmation: %v", store.ids)
	}
	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, buttons[0].CallbackData)
	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, buttons[0].CallbackData)
	f.fake.find(t, "sendMessage", "7", textProfileDeleted)
	if len(store.ids) != 1 || store.ids[0] != 7 || len(f.chat.asks) != 0 {
		t.Fatalf("deleted=%v model calls=%v", store.ids, f.chat.asks)
	}
}
