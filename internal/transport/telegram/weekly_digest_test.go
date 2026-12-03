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
		Zone:               "Asia/Tbilisi",
	}, true, true, domain.DefaultLanguage())
	if !strings.Contains(text, "Подписки в этом месяце: <b>699 ₽</b> (2 записи).") {
		t.Fatalf("expected monthly subscriptions in digest text, got:\n%s", text)
	}
	if !strings.Contains(text, "через 3 дн.") {
		t.Fatalf("expected 3-day credit warning in digest text, got:\n%s", text)
	}
	if strings.Contains(text, "Тбилиси") || strings.Contains(text, "UTC") || strings.Contains(text, "Asia/Tbilisi") {
		t.Fatalf("timezone must not appear in digest text, got:\n%s", text)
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
	adv := advanceMaturityCard(dep, domain.DefaultLanguage())
	if !strings.Contains(adv, "Скоро заканчивается вклад «Яндекс Банк» — 19.10.2026") || !strings.Contains(adv, "100 536,98 ₽") {
		t.Fatalf("unexpected advance maturity card:\n%s", adv)
	}

	creditsText := formatCredits([]domain.Credit{
		{ID: 1, UserID: 7, Name: "Ипотека", Amount: 35000_00, DueDay: 18, Active: true},
	}, time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC), domain.DefaultLanguage())
	if !strings.Contains(creditsText, "Ближайший платёж через 3 дня: <b>Ипотека</b>") {
		t.Fatalf("expected 3-day advance credit warning in formatCredits, got:\n%s", creditsText)
	}
}

func TestWeeklyDigestNotificationAndToggleInTelegram(t *testing.T) {
	f := newFeedbackBot(t)
	ctx := context.Background()
	notifier := NewNotifier(f.client, f.handler.logger)
	f.handler.service.WithWeeklyDigest(f.store, notifier, nil, nil)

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
	if err != nil || !enabled {
		t.Fatalf("expected digest enabled immediately after click, got enabled=%v err=%v", enabled, err)
	}
	enabledCard := f.fake.find(t, "editMessageText", "7", textDigestStatusOn)
	if strings.Contains(enabledCard.form["text"], "UTC") || strings.Contains(enabledCard.form["reply_markup"], "zone") || !strings.Contains(enabledCard.form["reply_markup"], digestOffCallback) {
		t.Fatalf("unexpected enabled digest card: %+v", enabledCard.form)
	}

	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, digestOffCallback)
	enabled, err = f.handler.service.NotificationsEnabled(ctx, 7)
	if err != nil || enabled {
		t.Fatalf("expected digest disabled after click, got enabled=%v err=%v", enabled, err)
	}

	f.fake.calls = nil
	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, digestOnCallback)
	enabled, err = f.handler.service.NotificationsEnabled(ctx, 7)
	if err != nil || !enabled {
		t.Fatalf("expected re-enable on click, got enabled=%v err=%v", enabled, err)
	}
	f.fake.find(t, "editMessageText", "7", textDigestStatusOn)

	if err := notifier.NotifyEntryReminder(ctx, 7); err != nil {
		t.Fatal(err)
	}
	reminder := f.fake.find(t, "sendMessage", "7", textEntryReminder)
	if !strings.Contains(reminder.form["reply_markup"], notificationOffCallback) {
		t.Fatalf("expected reminder to have the off button: %+v", reminder.form)
	}
	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, notificationOffCallback)
	enabled, err = f.handler.service.NotificationsEnabled(ctx, 7)
	if err != nil || enabled {
		t.Fatalf("expected digest disabled after reminder off click, got enabled=%v err=%v", enabled, err)
	}
}

func TestFormatWeeklyDigestUsesSelectedCurrency(t *testing.T) {
	digest := domain.WeeklyDigest{
		Currency: "GEL", Spent: 10_00, ExpenseCount: 2, DailyAverage: 143, PrevWeekSpent: 550,
		Categories: []domain.CategoryAmount{{Category: "еда", Amount: 10_00}}, SubscriptionsSpent: 220, SubscriptionsCount: 1,
	}
	text := formatWeeklyDigest(digest, true, false, domain.DefaultLanguage())
	if strings.Count(text, "₾") != 5 || strings.Contains(text, "₽") {
		t.Fatalf("digest = %s", text)
	}
}

func TestHelpNotificationsToggleImmediately(t *testing.T) {
	f := newFeedbackBot(t)
	ctx := context.Background()
	f.handler.service.WithWeeklyDigest(f.store, NewNotifier(f.client, f.handler.logger), nil, nil)

	board := f.handler.helpKeyboard(ctx, "home", 7)
	// `buttonHelpNotifications`/`buttonNotificationsOff` в нижней постоянной панели; по умолчанию выключено → 🔕.
	if len(board.Keyboard) != 5 || len(board.Keyboard[2]) != 2 || board.Keyboard[2][1].Text != buttonNotificationsOff || board.Keyboard[len(board.Keyboard)-1][0].Text != buttonBack {
		t.Fatalf("unexpected help keyboard: %+v", board.Keyboard)
	}
	for _, row := range board.Keyboard {
		for _, btn := range row {
			if strings.Contains(btn.Text, "Итог недели") {
				t.Fatalf("help still contains weekly digest button: %+v", board.Keyboard)
			}
		}
	}

	// По умолчанию выключены: нажатие сразу включает в БД, смайл в нижней панели меняется на 🔔.
	f.message(1, 7, buttonNotificationsOff, false)
	on := f.fake.find(t, "sendMessage", "7", textDigestTurnedOn)
	if !strings.Contains(on.form["reply_markup"], buttonHelpNotifications) || strings.Contains(on.form["reply_markup"], buttonNotificationsOff) {
		t.Fatalf("expected 🔔 button re-sent: %+v", on.form)
	}
	enabled, err := f.handler.service.NotificationsEnabled(ctx, 7)
	if err != nil || !enabled {
		t.Fatalf("expected notifications enabled, got enabled=%v err=%v", enabled, err)
	}

	// Повторное нажатие отключает, смайл в нижней панели меняется на 🔕.
	f.message(2, 7, buttonHelpNotifications, false)
	off := f.fake.find(t, "sendMessage", "7", textDigestTurnedOff)
	if !strings.Contains(off.form["reply_markup"], buttonNotificationsOff) {
		t.Fatalf("expected 🔕 button re-sent: %+v", off.form)
	}
	enabled, err = f.handler.service.NotificationsEnabled(ctx, 7)
	if err != nil || enabled {
		t.Fatalf("expected notifications disabled, got enabled=%v err=%v", enabled, err)
	}

	// Третье нажатие снова включает.
	f.message(3, 7, buttonNotificationsOff, false)
	f.fake.find(t, "sendMessage", "7", textDigestTurnedOn)
	enabled, err = f.handler.service.NotificationsEnabled(ctx, 7)
	if err != nil || !enabled {
		t.Fatalf("expected re-enabled notifications, got enabled=%v err=%v", enabled, err)
	}
}
