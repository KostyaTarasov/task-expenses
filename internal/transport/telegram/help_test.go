package telegram

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/app/auth"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/feedback"
	"github.com/KostyaTarasov/task-expenses/internal/app/widget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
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

func TestHelpReplyKeyboardOpensTopicsAndGoesBack(t *testing.T) {
	f := newFeedbackBot(t)
	f.handler.service = budget.New(f.store, time.UTC)
	f.handler.feedback = feedback.New(f.store)
	f.handler.WithBotUsername("family_bot")
	f.message(1, 7, buttonHelp, false)
	home := f.fake.find(t, "sendMessage", "7", "Как пользоваться ботом")
	if !strings.Contains(home.form["text"], "Подробнее по темам") || !strings.Contains(home.form["text"], "https://t.me/family_bot?start=help_budget") ||
		!strings.Contains(home.form["text"], "https://t.me/family_bot?start=help_debts") || !strings.Contains(home.form["text"], "https://t.me/family_bot?start=feedback") ||
		strings.Contains(home.form["reply_markup"], buttonHelpBudget) || strings.Contains(home.form["reply_markup"], buttonHelpDebts) ||
		!strings.Contains(home.form["reply_markup"], buttonBack) || !strings.Contains(home.form["reply_markup"], buttonHelpCurrency) ||
		strings.Contains(home.form["reply_markup"], "callback_data") {
		t.Fatalf("help did not show text topics and action buttons: %+v", home.form)
	}
	if f.fake.sentTo("7") != 1 {
		t.Fatal("feedback invite must be a link inside help text")
	}
	if actionFor("/start feedback") != actionFeedback {
		t.Fatal("feedback deep link not routed")
	}

	f.message(2, 7, buttonHelpBudget, false)
	detail := f.fake.find(t, "sendMessage", "7", "Расходы и доходы")
	if !strings.Contains(detail.form["reply_markup"], buttonBack) || strings.Contains(detail.form["reply_markup"], "К помощи") || strings.Contains(detail.form["reply_markup"], "callback_data") {
		t.Fatalf("missing standard back button: %+v", detail.form)
	}
	f.message(3, 7, buttonBack, false)
	f.fake.find(t, "sendMessage", "7", "Как пользоваться ботом")
	f.message(4, 7, buttonBack, false)
	f.fake.find(t, "sendMessage", "7", textBack)
	f.fake.reset()
	f.message(5, 7, "/start help_debts", false)
	f.fake.find(t, "sendMessage", "7", "Долги и совместные чеки")
	f.message(6, 7, "/help_invest", false)
	f.fake.find(t, "sendMessage", "7", "Инвестиции и вклады")
	f.handler.WithPanel(f.handler.auth, "https://tratkot.example.com")
	f.message(7, 7, "/help_privacy", false)
	privacy := callsOf(f.fake, "sendMessage")
	if len(privacy) == 0 {
		t.Fatal("privacy page not sent")
	}
	text := privacy[len(privacy)-1].form["text"]
	if strings.Contains(text, "Groq") || strings.Contains(text, "OpenRouter") || !strings.Contains(text, "сторонними ИИ-сервисами") || !strings.Contains(text, "https://tratkot.example.com/privacy") {
		t.Fatalf("privacy page should not name providers and must link policy: %+v", privacy)
	}
	if len(f.chat.asks) != 0 {
		t.Fatal("help link called model")
	}
}

func TestHelpPrivacyUsesEnglishPolicyLink(t *testing.T) {
	f := newFeedbackBot(t)
	f.handler.service = budget.New(f.store, time.UTC).WithLanguage(f.store)
	if err := f.store.SetLanguage(t.Context(), 7, domain.LanguageEnglish); err != nil {
		t.Fatal(err)
	}
	f.handler.WithPanel(f.handler.auth, "https://tratkot.example.com")
	f.message(1, 7, "/help_privacy", false)
	call := f.fake.find(t, "sendMessage", "7", buttonHelpPrivacyPolicyEN)
	if want := `href="https://tratkot.example.com/privacy-en"`; !strings.Contains(call.form["text"], want) {
		t.Fatalf("privacy link missing from %q", call.form["text"])
	}
}

func TestHelpKeyboardOpensNotificationsAndAdminSettings(t *testing.T) {
	f := newFeedbackBot(t)
	f.handler.service.WithWeeklyDigest(f.store, NewNotifier(f.client, f.handler.logger), nil, nil)
	f.handler.WithPanel(auth.New(nil, map[int64]struct{}{7: {}}), "").WithWidgets(widget.New(f.store))

	f.message(1, 7, buttonHelpNotifications, false)
	f.fake.find(t, "sendMessage", "7", "Уведомления")
	f.message(2, 8, buttonHelp, false)
	if strings.Contains(f.fake.find(t, "sendMessage", "8", "Как пользоваться ботом").form["reply_markup"], buttonHelpSettings) {
		t.Fatal("settings shown to non-admin")
	}
	f.message(3, 7, buttonHelp, false)
	home := f.fake.find(t, "sendMessage", "7", "Как пользоваться ботом")
	if !strings.Contains(home.form["reply_markup"], buttonHelpSettings) || strings.Contains(home.form["reply_markup"], buttonHelpWidgets) {
		t.Fatalf("wrong admin help keyboard: %s", home.form["reply_markup"])
	}
	f.message(4, 7, buttonHelpSettings, false)
	settings := f.fake.find(t, "sendMessage", "7", textHelpSettingsHeader)
	if !strings.Contains(settings.form["reply_markup"], buttonHelpWidgets) {
		t.Fatalf("widgets not inside settings: %s", settings.form["reply_markup"])
	}
	f.message(5, 7, buttonHelpWidgets, false)
	f.fake.find(t, "sendMessage", "7", "Живые карточки")
}

func TestHelpLanguageSwitchSavesAndShowsEnglish(t *testing.T) {
	f := newFeedbackBot(t)
	f.handler.service = budget.New(f.store, time.UTC).WithLanguage(f.store)
	f.handler.WithBotUsername("family_bot")
	f.message(1, 7, buttonHelp, false)
	f.fake.find(t, "sendMessage", "7", "Как пользоваться ботом")
	f.message(2, 7, buttonLanguage, false)
	home := f.fake.find(t, "sendMessage", "7", "How to use the bot")
	if !strings.Contains(home.form["reply_markup"], buttonLanguageEN) ||
		!strings.Contains(home.form["reply_markup"], buttonBackEN) ||
		strings.Contains(home.form["reply_markup"], buttonLanguage) ||
		strings.Contains(home.form["reply_markup"], buttonBack) {
		t.Fatalf("help keyboard should be in English: %+v", home.form)
	}
	f.message(3, 7, buttonLanguageEN, false)
	home = f.fake.find(t, "sendMessage", "7", "Как пользоваться ботом")
	if strings.Contains(home.form["reply_markup"], buttonLanguageEN) ||
		strings.Contains(home.form["reply_markup"], buttonBackEN) {
		t.Fatalf("help keyboard should be back in Russian: %+v", home.form)
	}
}

func TestStartWithLanguageDeepLink(t *testing.T) {
	f := newFeedbackBot(t)
	f.handler.service = budget.New(f.store, time.UTC).WithLanguage(f.store)
	f.message(1, 7, "/start en", false)
	f.fake.find(t, "sendMessage", "7", "Where does the money go?")
	lang, err := f.handler.service.Language(context.Background(), 7)
	if err != nil || lang != domain.LanguageEnglish {
		t.Fatalf("language = %q err=%v; want en nil", lang, err)
	}
}

func TestHelpHomeKeyboardPlacesBackLeftOfCurrency(t *testing.T) {
	f := newFeedbackBot(t)
	f.handler.service = budget.New(f.store, time.UTC)
	f.message(1, 7, buttonHelp, false)
	home := f.fake.find(t, "sendMessage", "7", "Как пользоваться ботом")
	var markup models.ReplyKeyboardMarkup
	if err := json.Unmarshal([]byte(home.form["reply_markup"]), &markup); err != nil {
		t.Fatalf("bad keyboard: %v", err)
	}
	if len(markup.Keyboard) < 2 {
		t.Fatalf("short keyboard: %+v", markup.Keyboard)
	}
	if row := markup.Keyboard[1]; len(row) != 2 || row[0].Text != buttonBack || row[1].Text != buttonHelpCurrency {
		t.Fatalf("second row should be back left of currency: %+v", row)
	}
	if first := markup.Keyboard[0]; len(first) != 2 || !strings.Contains(first[0].Text, "Уведомления") || first[1].Text != buttonLanguage {
		t.Fatalf("first row should be notifications and language: %+v", first)
	}
}

func TestHelpCurrencyButtonOpensDefaultCurrencyChoice(t *testing.T) {
	f := newFeedbackBot(t)
	f.message(1, 7, buttonHelpCurrency, false)
	sent := f.fake.find(t, "sendMessage", "7", textInputCurrencyHelp)
	if !strings.Contains(sent.form["reply_markup"], "cur:") {
		t.Fatalf("currency menu not offered: %+v", sent.form)
	}
}
