package telegram

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot/models"
)

func TestDigestSubscriptionsAndAdvanceWarningsFormatting(t *testing.T) {
	now := time.Date(2026, 11, 15, 14, 0, 0, 0, time.UTC)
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
	}, true, true, now)
	if !strings.Contains(text, "Подписки в этом месяце: <b>699 ₽</b> (2 записи).") {
		t.Fatalf("expected monthly subscriptions in digest text, got:\n%s", text)
	}
	if !strings.Contains(text, "через 3 дн.") {
		t.Fatalf("expected 3-day credit warning in digest text, got:\n%s", text)
	}
	if !strings.Contains(text, "Тбилиси, UTC+4") || strings.Contains(text, "Asia/Tbilisi") {
		t.Fatalf("expected human timezone label in digest text, got:\n%s", text)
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
	if err != nil || enabled {
		t.Fatalf("notifications enabled before choosing a timezone: enabled=%v err=%v", enabled, err)
	}
	picker := f.fake.find(t, "editMessageText", "7", "Выбери свой часовой пояс")
	if strings.Contains(picker.form["text"], "Asia/Tbilisi") || !strings.Contains(picker.form["reply_markup"], "Тбилиси, Ереван") {
		t.Fatalf("unexpected preset picker: %+v", picker.form)
	}

	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, digestZoneMoreCallback)
	hoursPicker := f.fake.find(t, "editMessageText", "7", "Сколько у тебя сейчас времени")
	var hoursMarkup models.InlineKeyboardMarkup
	if err := json.Unmarshal([]byte(hoursPicker.form["reply_markup"]), &hoursMarkup); err != nil {
		t.Fatal(err)
	}
	if len(hoursMarkup.InlineKeyboard) != 7 || len(hoursMarkup.InlineKeyboard[0]) != 4 || !strings.HasPrefix(hoursMarkup.InlineKeyboard[0][0].Text, "00:") {
		t.Fatalf("unexpected 24-hour grid: %+v", hoursMarkup.InlineKeyboard)
	}

	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, digestZoneSelectPrefix+"Asia/Tbilisi")
	enabled, err = f.handler.service.NotificationsEnabled(ctx, 7)
	if err != nil || !enabled {
		t.Fatalf("expected digest enabled after button click, got enabled=%v err=%v", enabled, err)
	}
	enabledCard := f.fake.find(t, "editMessageText", "7", "Тбилиси, UTC+4")
	if strings.Contains(enabledCard.form["text"], "Asia/Tbilisi") || !strings.Contains(enabledCard.form["reply_markup"], digestZoneCallback) {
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
		t.Fatalf("expected instant enable when zone is already remembered, got enabled=%v err=%v", enabled, err)
	}
	f.fake.find(t, "editMessageText", "7", "Тбилиси, UTC+4")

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

func TestHelpNotificationsScreenListsEnabledAndDisabledTypes(t *testing.T) {
	f := newFeedbackBot(t)
	ctx := context.Background()
	f.handler.service.WithWeeklyDigest(f.store, NewNotifier(f.client, f.handler.logger), nil, nil)

	rows := f.handler.helpButtons("home", 7)
	if len(rows) != 3 || len(rows[2]) != 2 || rows[2][1].Text != buttonHelpNotifications || rows[2][1].CallbackData != notifShowCallback {
		t.Fatalf("unexpected help rows: %+v", rows)
	}
	for _, row := range rows {
		for _, btn := range row {
			if strings.Contains(btn.Text, "Итог недели") {
				t.Fatalf("help still contains weekly digest button: %+v", rows)
			}
		}
	}

	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, notifShowCallback)
	offCard := f.fake.find(t, "sendMessage", "7", "Уведомления")
	if !strings.Contains(offCard.form["text"], "Сейчас выключены:") ||
		!strings.Contains(offCard.form["text"], "напоминания записать траты") ||
		!strings.Contains(offCard.form["text"], "Нажми <b>«🔔 Включить уведомления»</b>") ||
		!strings.Contains(offCard.form["reply_markup"], notifOnCallback) {
		t.Fatalf("unexpected disabled notifications card: %+v", offCard.form)
	}

	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, notifOnCallback)
	picker := f.fake.find(t, "editMessageText", "7", "Выбери свой часовой пояс")
	if !strings.Contains(picker.form["reply_markup"], notifPrefix+"tz:") {
		t.Fatalf("unexpected notification picker markup: %+v", picker.form)
	}

	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, notifPrefix+"tz:Asia/Tbilisi")
	enabled, err := f.handler.service.NotificationsEnabled(ctx, 7)
	if err != nil || !enabled {
		t.Fatalf("expected notifications enabled, got enabled=%v err=%v", enabled, err)
	}
	onCard := f.fake.find(t, "editMessageText", "7", "Сейчас тебе приходят:")
	if !strings.Contains(onCard.form["text"], "Тбилиси, UTC+4") ||
		!strings.Contains(onCard.form["reply_markup"], notifOffCallback) ||
		!strings.Contains(onCard.form["reply_markup"], notifZoneCallback) {
		t.Fatalf("unexpected enabled notifications card: %+v", onCard.form)
	}

	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, notifOffCallback)
	enabled, err = f.handler.service.NotificationsEnabled(ctx, 7)
	if err != nil || enabled {
		t.Fatalf("expected notifications disabled, got enabled=%v err=%v", enabled, err)
	}
	backOffCard := f.fake.find(t, "editMessageText", "7", "Сейчас выключены:")
	if !strings.Contains(backOffCard.form["reply_markup"], notifOnCallback) {
		t.Fatalf("unexpected re-disabled card: %+v", backOffCard.form)
	}
}
