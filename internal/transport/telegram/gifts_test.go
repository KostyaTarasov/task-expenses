package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/debt"
	"github.com/KostyaTarasov/task-expenses/internal/app/gift"
	"github.com/KostyaTarasov/task-expenses/internal/app/invest"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot/models"
)

type giftFlowRepo struct {
	gift.Repository
	collection   domain.GiftCollection
	contribution domain.GiftContribution
}

func (r *giftFlowRepo) CreateGift(_ context.Context, ownerID int64, _ int, collection domain.GiftCollection) error {
	if ownerID != 7 {
		return domain.ErrGiftNotFound
	}
	r.collection = collection
	return nil
}

func (r *giftFlowRepo) GiftForOwner(_ context.Context, ownerID int64, token string) (domain.GiftOwner, error) {
	if ownerID != 7 || r.collection.Token == "" || (token != "" && r.collection.Token != token) {
		return domain.GiftOwner{}, domain.ErrGiftNotFound
	}
	return domain.GiftOwner{GiftCollection: r.collection}, nil
}

func (r *giftFlowRepo) GiftForGuest(_ context.Context, userID int64, token string) (domain.GiftGuest, error) {
	if r.collection.Token != token {
		return domain.GiftGuest{}, domain.ErrGiftNotFound
	}
	view := domain.GiftGuest{GiftCollection: r.collection, OwnCollection: userID == 7, OrganizerName: "Мария"}
	if userID == 8 {
		view.Contribution = r.contribution
	}
	return view, nil
}

func (r *giftFlowRepo) ClaimGiftContribution(_ context.Context, userID int64, token string, _ int, amount domain.Money) (domain.GiftNotice, error) {
	if userID != 8 || r.collection.Token != token {
		return domain.GiftNotice{}, domain.ErrGiftNotFound
	}
	r.contribution = domain.GiftContribution{ID: 1, Amount: amount}
	return domain.GiftNotice{UserID: 7, Title: r.collection.Title, Currency: r.collection.Currency, Amount: amount}, nil
}

func (r *giftFlowRepo) ConfirmGiftContribution(_ context.Context, ownerID int64, token string, contributionID int64) (domain.GiftNotice, error) {
	if ownerID != 7 || r.collection.Token != token || r.contribution.ID != contributionID {
		return domain.GiftNotice{}, domain.ErrGiftNotFound
	}
	r.contribution.Received = true
	return domain.GiftNotice{UserID: 8, Title: r.collection.Title, Currency: r.collection.Currency, Amount: r.contribution.Amount}, nil
}

func (r *giftFlowRepo) CloseGift(_ context.Context, ownerID int64, token string) error {
	if ownerID != 7 || r.collection.Token == "" || token != r.collection.Token {
		return domain.ErrGiftNotFound
	}
	r.collection.Closed = true
	return nil
}

func TestGiftInviteAndAmountReplyRouteToCollection(t *testing.T) {
	f := newFeedbackBot(t)
	repo := &giftFlowRepo{}
	f.handler.WithDebts(debt.New(f.store, time.UTC)).WithBotUsername("synthetic_gifts_bot").WithGifts(gift.New(repo))
	for _, command := range BotCommands {
		if command.Command == "gift" {
			t.Fatal("/gift should not be suggested in Telegram")
		}
	}
	f.message(1, 7, buttonDebts, false)
	screen := f.fake.find(t, "sendMessage", "7", "Долгов пока нет")
	var keyboard models.InlineKeyboardMarkup
	if err := json.Unmarshal([]byte(screen.form["reply_markup"]), &keyboard); err != nil {
		t.Fatal(err)
	}
	if len(keyboard.InlineKeyboard) == 0 || len(keyboard.InlineKeyboard[0]) == 0 {
		t.Fatal("gift button missing from debts screen")
	}
	first := keyboard.InlineKeyboard[0][0]
	if first.Text != buttonGiftCollections || first.CallbackData != giftCallbackPrefix+"owner" {
		t.Fatalf("gift button = %+v", first)
	}
	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, first.CallbackData)
	f.fake.find(t, "sendMessage", "7", textGiftEmpty)
	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, giftCallbackPrefix+"new")
	f.fake.find(t, "sendMessage", "7", textGiftNamePrompt)

	reply := func(id int, userID int64, text string, prompt telegramCall) {
		t.Helper()
		message := &models.Message{
			ID: id, From: &models.User{ID: userID, FirstName: fmt.Sprintf("User %d", userID)},
			Chat: models.Chat{ID: userID, Type: models.ChatTypePrivate}, Text: text,
			ReplyToMessage: &models.Message{From: &models.User{ID: f.client.ID()}, Text: prompt.form["text"]},
		}
		if raw := prompt.form["entities"]; raw != "" {
			if err := json.Unmarshal([]byte(raw), &message.ReplyToMessage.Entities); err != nil {
				t.Fatal(err)
			}
		}
		f.handler.Handle(t.Context(), f.client, &models.Update{Message: message})
	}
	reply(2, 7, "Подарок другу", f.fake.find(t, "sendMessage", "7", textGiftNamePrompt))
	collection := repo.collection
	if collection.Title != "Подарок другу" || !gift.ValidToken(collection.Token) {
		t.Fatalf("collection = %+v", collection)
	}

	link := f.handler.giftLink(collection.Token)
	card := f.fake.find(t, "sendMessage", "7", textGiftShare)
	if strings.Contains(card.form["text"], link) {
		t.Fatal("gift link duplicated in the card text")
	}
	giftAssertCopyLink(t, card, link)
	if !giftHasButton(giftCardButtons(t, card), buttonGiftInvite) {
		t.Fatal("invite button missing from the open card")
	}
	f.fake.reset()
	f.message(5, 7, "/gift", false)
	giftAssertCopyLink(t, f.fake.find(t, "sendMessage", "7", textGiftShare), link)
	f.message(3, 8, "/start "+giftStartPrefix+collection.Token, false)
	f.fake.find(t, "sendMessage", "8", "Организатор — Мария")
	feedbackAdminClick(f, 8, 8, models.ChatTypePrivate, giftCallbackPrefix+"amount:"+collection.Token)
	prompt := f.fake.find(t, "sendMessage", "8", textGiftAmountPrompt)
	reply(4, 8, "500,25", prompt)
	if repo.contribution.Amount != 500_25 || repo.contribution.Received {
		t.Fatalf("contribution = %+v", repo.contribution)
	}
	f.fake.find(t, "sendMessage", "7", "отметил перевод на")
	f.fake.find(t, "sendMessage", "8", "ждёт подтверждения")
	data := giftCallbackPrefix + "confirm:" + collection.Token + ":1"
	feedbackAdminClick(f, 9, 9, models.ChatTypePrivate, data)
	if repo.contribution.Received {
		t.Fatal("unrelated user confirmed a contribution")
	}
	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, data)
	f.fake.find(t, "sendMessage", "8", "Организатор подтвердил")
	if len(f.chat.asks) != 0 || strings.Contains(prompt.form["text"], collection.Token) {
		t.Fatal("gift messages reached LLM or leaked raw token into the prompt")
	}
}

func giftCardButtons(t *testing.T, call telegramCall) []models.InlineKeyboardButton {
	t.Helper()
	var keyboard models.InlineKeyboardMarkup
	if raw := call.form["reply_markup"]; raw != "" {
		if err := json.Unmarshal([]byte(raw), &keyboard); err != nil {
			t.Fatal(err)
		}
	}
	var buttons []models.InlineKeyboardButton
	for _, row := range keyboard.InlineKeyboard {
		buttons = append(buttons, row...)
	}
	return buttons
}

func giftHasButton(buttons []models.InlineKeyboardButton, text string) bool {
	for _, button := range buttons {
		if button.Text == text {
			return true
		}
	}
	return false
}

func giftAssertCopyLink(t *testing.T, call telegramCall, link string) {
	t.Helper()
	for _, button := range giftCardButtons(t, call) {
		if button.CopyText != nil && button.CopyText.Text == link {
			return
		}
	}
	t.Fatalf("copy link button missing: %s", call.form["reply_markup"])
}

func giftMenuKeyboard(t *testing.T, call telegramCall) [][]models.KeyboardButton {
	t.Helper()
	var keyboard models.ReplyKeyboardMarkup
	if err := json.Unmarshal([]byte(call.form["reply_markup"]), &keyboard); err != nil {
		t.Fatal(err)
	}
	return keyboard.Keyboard
}

func giftCreateCollection(t *testing.T, f *feedbackBot, repo *giftFlowRepo) domain.GiftCollection {
	t.Helper()
	f.message(1, 7, buttonDebts, false)
	screen := f.fake.find(t, "sendMessage", "7", "Долгов пока нет")
	var keyboard models.InlineKeyboardMarkup
	if err := json.Unmarshal([]byte(screen.form["reply_markup"]), &keyboard); err != nil {
		t.Fatal(err)
	}
	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, keyboard.InlineKeyboard[0][0].CallbackData)
	f.fake.find(t, "sendMessage", "7", textGiftEmpty)
	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, giftCallbackPrefix+"new")
	prompt := f.fake.find(t, "sendMessage", "7", textGiftNamePrompt)
	f.handler.Handle(t.Context(), f.client, &models.Update{Message: &models.Message{
		ID: 2, From: &models.User{ID: 7, FirstName: "User 7"},
		Chat: models.Chat{ID: 7, Type: models.ChatTypePrivate}, Text: "Подарок другу",
		ReplyToMessage: &models.Message{From: &models.User{ID: f.client.ID()}, Text: prompt.form["text"]},
	}})
	return repo.collection
}

func giftTestBot(t *testing.T) (*feedbackBot, *giftFlowRepo) {
	t.Helper()
	f := newFeedbackBot(t)
	repo := &giftFlowRepo{}
	f.handler.WithDebts(debt.New(f.store, time.UTC)).WithMenu(invest.New(nil, nil, time.Hour, time.UTC)).WithBotUsername("synthetic_gifts_bot").WithGifts(gift.New(repo))
	return f, repo
}

func TestGiftClosedViewKeepsMenuWithoutRefresh(t *testing.T) {
	f, repo := giftTestBot(t)
	collection := giftCreateCollection(t, f, repo)
	buttons := giftCardButtons(t, f.fake.find(t, "sendMessage", "7", textGiftShare))
	if !giftHasButton(buttons, buttonGiftRefresh) || !giftHasButton(buttons, buttonGiftInvite) {
		t.Fatalf("open card buttons: %+v", buttons)
	}
	f.fake.reset()
	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, giftCallbackPrefix+"close:"+collection.Token)
	buttons = giftCardButtons(t, f.fake.find(t, "sendMessage", "7", textGiftClosed))
	if giftHasButton(buttons, buttonGiftRefresh) || giftHasButton(buttons, buttonGiftInvite) || giftHasButton(buttons, buttonGiftClose) {
		t.Fatalf("closed card buttons: %+v", buttons)
	}
	keyboard := giftMenuKeyboard(t, f.fake.find(t, "sendMessage", "7", textMenuRestored))
	if len(keyboard) == 0 || len(keyboard[0]) == 0 || keyboard[0][0].Text != buttonBudget {
		t.Fatalf("menu keyboard missing after close: %+v", keyboard)
	}
	if len(f.chat.asks) != 0 {
		t.Fatal("gift close reached LLM")
	}
}

func TestGiftInviteFromContactsSendsLinkAndRestoresMenu(t *testing.T) {
	f, repo := giftTestBot(t)
	collection := giftCreateCollection(t, f, repo)
	f.fake.reset()
	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, giftCallbackPrefix+"invite:"+collection.Token)
	picker := f.fake.find(t, "sendMessage", "7", fmt.Sprintf(textGiftInvite, collection.Title))
	var keyboard models.ReplyKeyboardMarkup
	if err := json.Unmarshal([]byte(picker.form["reply_markup"]), &keyboard); err != nil {
		t.Fatal(err)
	}
	requestID := 0
	found := false
	for _, row := range keyboard.Keyboard {
		for _, button := range row {
			if button.Text == buttonPickContact && button.RequestUsers != nil {
				requestID = int(button.RequestUsers.RequestID)
				found = true
			}
		}
	}
	if !found || requestID <= 0 {
		t.Fatalf("contact picker missing: %+v", keyboard.Keyboard)
	}
	f.fake.reset()
	f.handler.Handle(t.Context(), f.client, &models.Update{Message: &models.Message{
		ID: 10, From: &models.User{ID: 7, FirstName: "User 7"},
		Chat:        models.Chat{ID: 7, Type: models.ChatTypePrivate},
		UsersShared: &models.UsersShared{RequestID: requestID, Users: []models.SharedUser{{UserID: 8, FirstName: "Друг"}}},
	}})
	link := f.handler.giftLink(collection.Token)
	f.fake.find(t, "sendMessage", "7", fmt.Sprintf(textGiftInviteSent, collection.Title, link))
	menu := giftMenuKeyboard(t, f.fake.find(t, "sendMessage", "7", textMenuRestored))
	if len(menu) == 0 || len(menu[0]) == 0 || menu[0][0].Text != buttonBudget {
		t.Fatalf("menu keyboard missing after invite: %+v", menu)
	}
	if len(f.chat.asks) != 0 || f.fake.sentTo("8") != 0 {
		t.Fatal("gift invite reached LLM or messaged the contact")
	}
	if _, ok := f.handler.pendingGiftInvite(7); ok {
		t.Fatal("gift invite not consumed")
	}
}

func TestGiftInviteBackRestoresMenu(t *testing.T) {
	f, repo := giftTestBot(t)
	collection := giftCreateCollection(t, f, repo)
	f.fake.reset()
	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, giftCallbackPrefix+"invite:"+collection.Token)
	f.fake.find(t, "sendMessage", "7", fmt.Sprintf(textGiftInvite, collection.Title))
	f.message(3, 7, buttonBack, false)
	keyboard := giftMenuKeyboard(t, f.fake.find(t, "sendMessage", "7", textMenuRestored))
	if len(keyboard) == 0 || keyboard[0][0].Text != buttonBudget {
		t.Fatalf("menu keyboard missing after back: %+v", keyboard)
	}
	if len(f.chat.asks) != 0 {
		t.Fatal("gift picker back reached LLM")
	}
	if _, ok := f.handler.pendingGiftInvite(7); ok {
		t.Fatal("gift invite not forgotten")
	}
}

type giftBrokenRepo struct {
	giftFlowRepo
}

func (r *giftBrokenRepo) CreateGift(context.Context, int64, int, domain.GiftCollection) error {
	return errors.New("repository down")
}

func TestGiftFailureAfterPromptKeepsMenu(t *testing.T) {
	f := newFeedbackBot(t)
	repo := &giftBrokenRepo{}
	f.handler.WithDebts(debt.New(f.store, time.UTC)).WithMenu(invest.New(nil, nil, time.Hour, time.UTC)).WithBotUsername("synthetic_gifts_bot").WithGifts(gift.New(repo))
	f.message(1, 7, buttonDebts, false)
	screen := f.fake.find(t, "sendMessage", "7", "Долгов пока нет")
	var screenButtons models.InlineKeyboardMarkup
	if err := json.Unmarshal([]byte(screen.form["reply_markup"]), &screenButtons); err != nil {
		t.Fatal(err)
	}
	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, screenButtons.InlineKeyboard[0][0].CallbackData)
	f.fake.find(t, "sendMessage", "7", textGiftEmpty)
	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, giftCallbackPrefix+"new")
	prompt := f.fake.find(t, "sendMessage", "7", textGiftNamePrompt)
	f.handler.Handle(t.Context(), f.client, &models.Update{Message: &models.Message{
		ID: 2, From: &models.User{ID: 7, FirstName: "User 7"},
		Chat: models.Chat{ID: 7, Type: models.ChatTypePrivate}, Text: "Подарок другу",
		ReplyToMessage: &models.Message{From: &models.User{ID: f.client.ID()}, Text: prompt.form["text"]},
	}})
	menu := giftMenuKeyboard(t, f.fake.find(t, "sendMessage", "7", textGiftFailed))
	if len(menu) == 0 || len(menu[0]) == 0 || menu[0][0].Text != buttonBudget {
		t.Fatalf("menu keyboard missing after failure: %+v", menu)
	}
	if _, ok := f.handler.pendingGiftPrompt(7); ok {
		t.Fatal("prompt state retained after failure")
	}
	if len(f.chat.asks) != 0 {
		t.Fatal("gift failure reached LLM")
	}
}

func TestGiftPromptAcceptsPlainMessageAndRestoresMenu(t *testing.T) {
	f, repo := giftTestBot(t)
	giftCreateCollection(t, f, repo)
	f.fake.reset()
	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, giftCallbackPrefix+"new")
	f.fake.find(t, "sendMessage", "7", textGiftNamePrompt)
	if _, ok := f.handler.pendingGiftPrompt(7); !ok {
		t.Fatal("prompt state missing")
	}
	f.message(3, 7, "Другой подарок", false)
	if repo.collection.Title != "Другой подарок" {
		t.Fatalf("collection title = %q", repo.collection.Title)
	}
	if _, ok := f.handler.pendingGiftPrompt(7); ok {
		t.Fatal("prompt state retained after plain answer")
	}
	menu := giftMenuKeyboard(t, f.fake.find(t, "sendMessage", "7", textMenuRestored))
	if len(menu) == 0 || len(menu[0]) == 0 || menu[0][0].Text != buttonBudget {
		t.Fatalf("menu keyboard missing after plain answer: %+v", menu)
	}
	if len(f.chat.asks) != 0 {
		t.Fatal("plain gift answer reached LLM")
	}
}

func TestGiftPickerCancelByPlainMessageRestoresMenuKeepsRouting(t *testing.T) {
	f, repo := giftTestBot(t)
	collection := giftCreateCollection(t, f, repo)
	f.fake.reset()
	feedbackAdminClick(f, 7, 7, models.ChatTypePrivate, giftCallbackPrefix+"invite:"+collection.Token)
	f.fake.find(t, "sendMessage", "7", fmt.Sprintf(textGiftInvite, collection.Title))
	f.message(3, 7, "кофе 350", false)
	menu := giftMenuKeyboard(t, f.fake.find(t, "sendMessage", "7", textMenuRestored))
	if len(menu) == 0 || len(menu[0]) == 0 || menu[0][0].Text != buttonBudget {
		t.Fatalf("menu keyboard missing after picker cancel: %+v", menu)
	}
	if _, ok := f.handler.pendingGiftInvite(7); ok {
		t.Fatal("gift invite not forgotten")
	}
	if len(f.chat.asks) == 0 {
		t.Fatal("plain message was swallowed after picker cancel")
	}
}

func TestGiftSendMenuWithoutInvestmentsHasNoKeyboard(t *testing.T) {
	f := newFeedbackBot(t)
	f.handler.sendMenu(t.Context(), f.client, 7)
	call := f.fake.find(t, "sendMessage", "7", textMenuRestored)
	if call.form["reply_markup"] != "" {
		t.Fatalf("menu keyboard attached without investments: %s", call.form["reply_markup"])
	}
}

func TestEnglishGuestClaimsGiftAndRussianOrganizerIsNotified(t *testing.T) {
	f := newFeedbackBot(t)
	f.handler.service = budget.New(f.store, time.UTC).WithLanguage(f.store)
	repo := &giftFlowRepo{collection: domain.GiftCollection{Token: strings.Repeat("A", 22), Title: "Gift", Currency: "USD"}}
	f.handler.WithBotUsername("synthetic_gifts_bot").WithGifts(gift.New(repo))
	if err := f.store.SetLanguage(t.Context(), 8, domain.LanguageEnglish); err != nil {
		t.Fatal(err)
	}
	feedbackAdminClick(f, 8, 8, models.ChatTypePrivate, giftCallbackPrefix+"amount:"+repo.collection.Token)
	prompt := f.fake.find(t, "sendMessage", "8", textGiftAmountPromptEN)
	message := &models.Message{
		ID: 4, From: &models.User{ID: 8, FirstName: "Guest"}, Chat: models.Chat{ID: 8, Type: models.ChatTypePrivate}, Text: "500.25",
		ReplyToMessage: &models.Message{From: &models.User{ID: f.client.ID()}, Text: prompt.form["text"]},
	}
	if err := json.Unmarshal([]byte(prompt.form["entities"]), &message.ReplyToMessage.Entities); err != nil {
		t.Fatal(err)
	}
	f.handler.Handle(t.Context(), f.client, &models.Update{Message: message})
	if repo.contribution.Amount != 500_25 {
		t.Fatalf("contribution = %+v", repo.contribution)
	}
	f.fake.find(t, "sendMessage", "7", "отметил перевод")
	f.fake.find(t, "sendMessage", "8", "is waiting for the organizer")
}
