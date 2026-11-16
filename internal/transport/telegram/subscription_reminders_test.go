package telegram

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/subscription"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot/models"
)

type subscriptionFixture struct {
	saved domain.SubscriptionReminder
}

func (s *subscriptionFixture) SaveSubscriptionReminder(_ context.Context, _ string, in domain.SubscriptionReminder) (domain.SubscriptionReminder, error) {
	in.ID, in.Version = 1, s.saved.Version+1
	s.saved = in
	return in, nil
}

func (s *subscriptionFixture) ListSubscriptionReminders(_ context.Context, userID int64) ([]domain.SubscriptionReminder, error) {
	if s.saved.UserID != userID {
		return nil, nil
	}
	return []domain.SubscriptionReminder{s.saved}, nil
}

func (s *subscriptionFixture) DeleteSubscriptionReminder(_ context.Context, userID, id, version int64) (bool, error) {
	if s.saved.UserID != userID || s.saved.ID != id || s.saved.Version != version {
		return false, nil
	}
	s.saved = domain.SubscriptionReminder{}
	return true, nil
}

func (*subscriptionFixture) DueSubscriptionReminders(context.Context, time.Time) ([]domain.SubscriptionReminder, error) {
	return nil, nil
}

func (*subscriptionFixture) FinishSubscriptionReminder(context.Context, int64, int64, time.Time, bool) error {
	return nil
}

func (*subscriptionFixture) ClaimSubscriptionReminder(context.Context, int64, int64, int64, time.Time, time.Time) (bool, error) {
	return false, nil
}

func TestSubscriptionCommandAndDeleteStayScopedAndSkipTheModel(t *testing.T) {
	f := newFeedbackBot(t)
	ctx := context.Background()
	store := &subscriptionFixture{}
	f.handler.service.WithWeeklyDigest(f.store, nil, nil, nil)
	f.handler.WithSubscriptions(subscription.New(store))

	f.message(1, 7, "/subscription", false)
	help := f.fake.find(t, "sendMessage", "7", textSubscriptionHelp)
	if strings.Contains(help.form["text"], "Europe/Moscow") {
		t.Fatalf("help text still asks for IANA zone: %s", help.form["text"])
	}

	first := time.Now().UTC().AddDate(0, 0, 3).Format(domain.DateLayout)
	next := time.Now().UTC().AddDate(0, 0, 4).Format(domain.DateLayout)

	f.message(2, 7, "/subscription "+first+" Turkey VPN", false)
	if store.saved.Name != "Turkey VPN" || store.saved.Zone != "UTC" {
		t.Fatalf("expected default zone and full name, got %+v", store.saved)
	}

	if err := f.handler.service.RememberNotificationZone(ctx, 7, "Asia/Tbilisi"); err != nil {
		t.Fatal(err)
	}
	f.message(3, 7, "/subscription "+first+" Видео Плюс", false)
	if store.saved.Name != "Видео Плюс" || store.saved.Zone != "Asia/Tbilisi" {
		t.Fatalf("expected remembered zone Asia/Tbilisi, got %+v", store.saved)
	}
	f.fake.find(t, "sendMessage", "7", "Сохранил «Видео Плюс» на "+first+" (Тбилиси, UTC+4).")

	f.message(4, 7, "/subscription", false)
	card := f.fake.find(t, "sendMessage", "7", "«Видео Плюс» · "+first+" (Тбилиси, UTC+4)")
	var markup models.InlineKeyboardMarkup
	if err := json.Unmarshal([]byte(card.form["reply_markup"]), &markup); err != nil {
		t.Fatal(err)
	}
	if len(markup.InlineKeyboard) != 1 || len(markup.InlineKeyboard[0]) != 1 {
		t.Fatalf("missing delete button: %+v", markup)
	}
	data := markup.InlineKeyboard[0][0].CallbackData
	feedbackAdminClick(f, 8, 8, models.ChatTypePrivate, data)
	if store.saved.UserID != 7 {
		t.Fatalf("another user changed reminder: %+v", store.saved)
	}

	f.message(5, 7, "/subscription "+next+" Europe/Moscow Видео Плюс", false)
	if store.saved.Zone != "Europe/Moscow" || store.saved.Name != "Видео Плюс" {
		t.Fatalf("explicit zone override failed: %+v", store.saved)
	}
	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, data)
	if store.saved.Version != 3 || store.saved.DueOn.String() != next {
		t.Fatalf("stale button changed reminder: %+v", store.saved)
	}
	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, subscriptionDeletePrefix+"1:3")
	if store.saved.ID != 0 || len(f.chat.asks) != 0 {
		t.Fatalf("delete failed or command reached model: %+v, %v", store.saved, f.chat.asks)
	}
}
