package telegram

import (
	"context"
	"strings"
	"testing"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot/models"
)

func TestWeeklyDigestNotificationAndToggleInTelegram(t *testing.T) {
	f := newFeedbackBot(t)
	ctx := context.Background()
	f.handler.service.WithWeeklyDigest(f.store, NewNotifier(f.client, f.handler.logger), nil, nil)

	notifier := NewNotifier(f.client, f.handler.logger)
	if err := notifier.NotifyWeeklyDigest(ctx, domain.WeeklyDigest{UserID: 7, ExpenseCount: 0, Spent: 0, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if calls := callsOf(f.fake, "sendMessage"); len(calls) != 0 {
		t.Fatalf("empty weekly digest must not send a message: %+v", calls)
	}

	if _, err := f.handler.service.Create(ctx, domain.CreateExpense{
		UserID: 7, Amount: 640_00, Category: domain.Food, Comment: "сыр", SpentAt: f.handler.service.Today(),
	}); err != nil {
		t.Fatal(err)
	}

	f.message(1, 7, "/digest", false)
	sent := f.fake.find(t, "sendMessage", "7", "Итог недели")
	if !strings.Contains(sent.form["text"], "640 ₽") || !strings.Contains(sent.form["reply_markup"], digestOffCallback) {
		t.Fatalf("unexpected /digest message: %+v", sent.form)
	}

	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, digestOffCallback)
	enabled, err := f.handler.service.WeeklyDigestEnabled(ctx, 7)
	if err != nil || enabled {
		t.Fatalf("expected digest disabled after click, got enabled=%v err=%v", enabled, err)
	}
	edits := callsOf(f.fake, "editMessageText")
	if len(edits) == 0 || !strings.Contains(edits[len(edits)-1].form["reply_markup"], digestOnCallback) {
		t.Fatalf("expected toggle button to switch to digest:on: %+v", edits)
	}

	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, digestOnCallback)
	enabled, err = f.handler.service.WeeklyDigestEnabled(ctx, 7)
	if err != nil || !enabled {
		t.Fatalf("expected digest re-enabled after click, got enabled=%v err=%v", enabled, err)
	}
}
