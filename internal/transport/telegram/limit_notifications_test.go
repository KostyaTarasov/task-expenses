package telegram

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestCategoryLimitNoticeOnlyTargetsItsPositiveOwnerID(t *testing.T) {
	client := newDebtBot(t)
	notifier := NewNotifier(client.client, slog.New(slog.NewTextHandler(io.Discard, nil)))
	message := domain.CategoryLimitNotification{UserID: 7, Month: domain.Date{Time: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)}, CategoryLimitStatus: domain.CategoryLimitStatus{Category: domain.Food, Limit: 100000, Spent: 80000, Remaining: 20000, Level: 80}}
	if err := notifier.NotifyCategoryLimit(context.Background(), message); err != nil {
		t.Fatal(err)
	}
	for _, userID := range []int64{0, -100123} {
		message.UserID = userID
		if err := notifier.NotifyCategoryLimit(context.Background(), message); err == nil {
			t.Fatal("non-private recipient was accepted")
		}
	}
	client.fake.mu.Lock()
	defer client.fake.mu.Unlock()
	count := 0
	for _, call := range client.fake.calls {
		if call.method != "sendMessage" {
			continue
		}
		count++
		if call.form["chat_id"] != "7" || !strings.Contains(call.form["text"], "личный лимит") || !strings.Contains(call.form["text"], "11.2026") {
			t.Fatalf("message=%+v", call)
		}
	}
	if count != 1 {
		t.Fatalf("sent %d messages", count)
	}
}
