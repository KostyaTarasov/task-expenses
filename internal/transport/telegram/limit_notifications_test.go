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

func TestCategoryLimitNoticeUsesLimitCurrency(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status domain.CategoryLimitStatus
		want   string
	}{
		{name: "рубли", status: domain.CategoryLimitStatus{Category: domain.Food, Limit: 100000, Spent: 80000, SpentRUB: 80000, Level: 80}, want: "Потрачено: 800 ₽ из 1 000 ₽.\nОсталось: 200 ₽."},
		{name: "лари", status: domain.CategoryLimitStatus{Category: domain.Food, Currency: "GEL", Limit: 140000, Spent: 150050, SpentRUB: 4951650, Level: 100}, want: "Потрачено: 1 500,50 ₾ (≈ 49 516,50 ₽) из 1 400 ₾.\nПревышение: 100,50 ₾."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := newDebtBot(t)
			notifier := NewNotifier(client.client, slog.New(slog.NewTextHandler(io.Discard, nil)))
			message := domain.CategoryLimitNotification{UserID: 7, Month: domain.Date{Time: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)}, CategoryLimitStatus: tc.status}
			if err := notifier.NotifyCategoryLimit(context.Background(), message); err != nil {
				t.Fatal(err)
			}
			client.fake.mu.Lock()
			defer client.fake.mu.Unlock()
			if len(client.fake.calls) == 0 || !strings.Contains(client.fake.calls[len(client.fake.calls)-1].form["text"], tc.want) {
				t.Fatalf("calls = %+v", client.fake.calls)
			}
		})
	}
}

func TestDashboardShowsLimitCurrency(t *testing.T) {
	dash := domain.DailyDashboard{Limits: []domain.DashboardLimit{
		{Category: domain.Food, Spent: 120000, SpentRUB: 3960000, Limit: 140000, Currency: "GEL", Percent: 85},
		{Category: domain.Cafes, Spent: 0, SpentRUB: 0, Limit: 30000, Currency: "USD", Percent: 0},
		{Category: domain.Transport, Spent: 100000, SpentRUB: 100000, Limit: 500000, Currency: "RUB", Percent: 20},
	}}
	text := formatDashboardText(dash)
	for _, want := range []string{
		"1 200 ₾ (≈ 39 600 ₽) / 1 400 ₾ (85%)",
		"0 $ / 300 $ (0%)",
		"1 000 ₽ / 5 000 ₽ (20%)",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("text = %q, want %q", text, want)
		}
	}
	data, err := dashboardChatData(dash, "")
	if err != nil || !strings.Contains(data, "1 200 ₾ (≈ 39 600 ₽) / 1 400 ₾ (85%)") || !strings.Contains(data, "0 $ / 300 $ (0%)") {
		t.Fatalf("data = %s, %v", data, err)
	}
}
