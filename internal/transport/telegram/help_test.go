package telegram

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/app/auth"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/feedback"
	"github.com/go-telegram/bot/models"
)

func TestHelpWorksWithoutDatabaseOrModelIncludingAdminCounter(t *testing.T) {
	f := newFeedbackBot(t)
	f.handler.service = budget.New(nil, time.UTC)
	f.handler.feedback = feedback.New(nil)
	f.handler.auth = auth.New(nil, map[int64]struct{}{7: {}})
	for i, text := range []string{buttonHelp, "/help", "/help@family_bot", "Помощь ❔"} {
		f.message(i+1, 7, text, false)
	}
	for page := range helpPages {
		f.handler.Handle(context.Background(), f.client, &models.Update{CallbackQuery: &models.CallbackQuery{ID: page, Data: "help:" + page, From: models.User{ID: 7}, Message: models.MaybeInaccessibleMessage{Message: &models.Message{Chat: models.Chat{ID: 7, Type: models.ChatTypePrivate}}}}})
	}
	f.fake.find(t, "sendMessage", "7", "Как пользоваться ботом")
	f.fake.find(t, "sendMessage", "7", "Долги и совместные чеки")
	if len(f.chat.asks) != 0 {
		t.Fatal("help called model")
	}
}

func TestHelpPreservesFeedbackDraftAndDoesNotSaveHelpAsFeedback(t *testing.T) {
	f := newFeedbackBot(t)
	f.message(1, 7, buttonFeedback, false)
	f.message(2, 7, "Текст до помощи", false)
	f.message(3, 7, buttonHelp, false)
	intake, err := f.service.Intake(context.Background(), 7)
	if err != nil || !intake.Active {
		t.Fatalf("help closed feedback: %+v %v", intake, err)
	}
	f.message(4, 7, "Текст после помощи", false)
	f.message(5, 7, buttonFeedbackSend, false)
	list, err := f.service.List(context.Background(), 25, 0, "")
	if err != nil || len(list.Items) != 1 || list.Items[0].Text != "Текст до помощи\nТекст после помощи" {
		t.Fatalf("help changed draft: %+v %v", list, err)
	}
	if len(f.chat.asks) != 0 {
		t.Fatal("help reached model")
	}
}

func TestHelpPagesAreShortAndRequestsAreExplicit(t *testing.T) {
	for page, text := range helpPages {
		if !utf8.ValidString(text) || utf8.RuneCountInString(text) > 700 || !strings.Contains(text, "<b>") {
			t.Fatalf("unreadable help page %s", page)
		}
	}
	for _, text := range []string{"мне нужна помощь с долгом", "/helper", buttonFeedback, "/start", "/helpful"} {
		if helpRequest(text) {
			t.Fatalf("ordinary message swallowed as help: %q", text)
		}
	}
}

func TestHelpInlineLinksOpenTopicsWithoutDatabaseOrModel(t *testing.T) {
	f := newFeedbackBot(t)
	f.handler.service = budget.New(nil, time.UTC)
	f.handler.feedback = feedback.New(nil)
	f.handler.WithBotUsername("family_bot")
	f.message(1, 7, buttonHelp, false)
	home := f.fake.find(t, "sendMessage", "7", "Как пользоваться ботом")
	if !strings.Contains(home.form["text"], "Подробнее по темам") || !strings.Contains(home.form["reply_markup"], `"callback_data":"help:debts"`) || strings.Contains(home.form["reply_markup"], "start=feedback") {
		t.Fatalf("help did not show topic buttons: %+v", home.form)
	}
	invite := f.fake.find(t, "sendMessage", "7", "Есть идея")
	if !strings.Contains(invite.form["reply_markup"], "https://t.me/family_bot?start=feedback") || !strings.Contains(invite.form["reply_markup"], buttonFeedbackInvite) || strings.Contains(invite.form["reply_markup"], `"style":"primary"`) {
		t.Fatalf("feedback invite not separate: %+v", invite.form)
	}
	if actionFor("/start feedback") != actionFeedback {
		t.Fatal("feedback deep link not routed")
	}
	f.message(2, 7, "/start help_debts", false)
	detail := f.fake.find(t, "sendMessage", "7", "Долги и совместные чеки")
	if !strings.Contains(detail.form["reply_markup"], `"callback_data":"help:home"`) {
		t.Fatal("missing back button")
	}
	f.message(3, 7, "/help_invest", false)
	f.fake.find(t, "sendMessage", "7", "Инвестиции и вклады")
	f.handler.WithPanel(f.handler.auth, "https://tratkot.example.com")
	f.message(4, 7, "/help_privacy", false)
	privacy := f.fake.find(t, "sendMessage", "7", "Приватность, выгрузка и удаление")
	if strings.Contains(privacy.form["text"], "Groq") || strings.Contains(privacy.form["text"], "OpenRouter") || !strings.Contains(privacy.form["text"], "сторонними ИИ-сервисами") || !strings.Contains(privacy.form["reply_markup"], "https://tratkot.example.com/privacy") {
		t.Fatalf("privacy page should not name providers and must link policy: %+v", privacy.form)
	}
	if len(f.chat.asks) != 0 {
		t.Fatal("help link called model")
	}
}
