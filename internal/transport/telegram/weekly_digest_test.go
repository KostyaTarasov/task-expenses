package telegram

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot/models"
)

func TestDigestSubscriptionsAndAdvanceWarningsFormatting(t *testing.T) {
	from := domain.Date{Time: time.Date(2026, 11, 9, 0, 0, 0, 0, time.UTC)}
	to := domain.Date{Time: time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)}
	text := formatWeeklyDigest(domain.WeeklyDigest{
		UserID:             7,
		From:               from,
		To:                 to,
		Spent:              2500_00,
		ExpenseCount:       4,
		TopCategory:        domain.Food,
		TopAmount:          1800_00,
		SubscriptionsSpent: 699_00,
		SubscriptionsCount: 2,
		ActionText:         "Скоро платёж по кредиту «Ипотека» — 35000.00 ₽ (18.11, через 3 дн.).",
		Enabled:            true,
	}, true, false)
	if !strings.Contains(text, "Подписки в этом месяце: <b>699 ₽</b> (2 записи).") {
		t.Fatalf("expected monthly subscriptions in digest text, got:\n%s", text)
	}
	if !strings.Contains(text, "через 3 дн.") {
		t.Fatalf("expected 3-day credit warning in digest text, got:\n%s", text)
	}

	days := 14
	dep := domain.Deposit{
		ID:        1,
		UserID:    7,
		Bank:      "Яндекс Банк",
		Principal: 100000_00,
		Currency:  "RUB",
		RateBP:    1400,
		OpenedAt:  domain.Date{Time: time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)},
		TermDays:  &days,
		Payout:    domain.PayoutAtEnd,
	}
	adv := advanceMaturityCard(dep)
	if !strings.Contains(adv, "Скоро заканчивается вклад «Яндекс Банк» — 19.10.2026") || !strings.Contains(adv, "100 536,98 ₽") {
		t.Fatalf("unexpected advance maturity card:\n%s", adv)
	}

	creditsText := formatCredits([]domain.Credit{
		{ID: 1, UserID: 7, Name: "Ипотека", Amount: 35000_00, DueDay: 18, Active: true},
	}, time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC))
	if !strings.Contains(creditsText, "Ближайший платёж через 3 дня: <b>Ипотека</b>") {
		t.Fatalf("expected 3-day advance credit warning in formatCredits, got:\n%s", creditsText)
	}
}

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
	if !strings.Contains(sent.form["text"], "640 ₽") || !strings.Contains(sent.form["text"], textDigestStatusOff) || !strings.Contains(sent.form["reply_markup"], digestOnCallback) {
		t.Fatalf("unexpected /digest message: %+v", sent.form)
	}

	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, digestOnCallback)
	enabled, err := f.handler.service.NotificationsEnabled(ctx, 7)
	if err != nil || enabled {
		t.Fatalf("notifications enabled before choosing a timezone: enabled=%v err=%v", enabled, err)
	}
	f.fake.find(t, "sendMessage", "7", textNotificationZonePrompt)
	f.handler.Handle(ctx, f.client, &models.Update{Message: &models.Message{
		ID: 2, Chat: models.Chat{ID: 7, Type: models.ChatTypePrivate}, From: &models.User{ID: 7}, Text: "Asia/Tbilisi",
		ReplyToMessage: &models.Message{From: &models.User{ID: f.client.ID()}, Text: textNotificationZonePrompt},
	}})
	enabled, err = f.handler.service.NotificationsEnabled(ctx, 7)
	if err != nil || !enabled {
		t.Fatalf("expected digest enabled after click, got enabled=%v err=%v", enabled, err)
	}
	confirmation := f.fake.find(t, "sendMessage", "7", "Автоматические уведомления включены")
	if !strings.Contains(confirmation.form["reply_markup"], notificationOffCallback) {
		t.Fatalf("expected confirmation to have the off button: %+v", confirmation.form)
	}

	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, notificationOffCallback)
	enabled, err = f.handler.service.NotificationsEnabled(ctx, 7)
	if err != nil || enabled {
		t.Fatalf("expected digest disabled after click, got enabled=%v err=%v", enabled, err)
	}
}
