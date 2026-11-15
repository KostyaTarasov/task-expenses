package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/debt"
	"github.com/KostyaTarasov/task-expenses/internal/app/gift"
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
	f.fake.find(t, "sendMessage", "7", link)
	f.fake.reset()
	f.message(5, 7, "/gift", false)
	f.fake.find(t, "sendMessage", "7", link)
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
