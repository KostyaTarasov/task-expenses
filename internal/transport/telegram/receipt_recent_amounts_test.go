package telegram

import (
	"context"
	"strings"
	"testing"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot/models"
)

func TestReceiptRecentPartnersInAmountsMode(t *testing.T) {
	f := newPhotoBot(t)
	ctx := context.Background()
	draft, err := f.h.receipts.Create(ctx, 42, domain.ReceiptInput{Currency: "RUB", Total: 3000, Items: []domain.ReceiptItem{{ID: "a", Name: "Суп", Amount: 1000}, {ID: "b", Name: "Рыба", Amount: 2000}}, Participants: []string{"Я"}})
	if err != nil {
		t.Fatal(err)
	}
	view, err := f.h.receipts.StartCollaboration(ctx, draft.ID, 42, draft.Revision, domain.ReceiptModeAmounts)
	if err != nil {
		t.Fatal(err)
	}
	if view.Mode != domain.ReceiptModeAmounts || view.State != domain.ReceiptStateSetup || !view.Owner {
		t.Fatalf("unexpected view: %+v", view)
	}

	sharedCallback(f, 42, collectionCallback(view, "recent"))
	empty := f.fake.find(t, "sendMessage", "42", textReceiptRecentEmpty)
	if !strings.Contains(empty.form["reply_markup"], buttonReceiptCardContacts) {
		t.Fatalf("contacts button missing: %s", empty.form["reply_markup"])
	}
	if strings.Contains(empty.form["reply_markup"], "Вася") {
		t.Fatalf("unexpected partner in empty list: %s", empty.form["reply_markup"])
	}

	f.fake.privateForwards = map[string]bool{"9": true}
	f.fake.usernames = map[string]string{"8": "vasya_public"}
	for i, userID := range []int64{7, 8, 9} {
		debt, err := f.h.debts.Create(ctx, domain.CreateDebt{UserID: 42, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: domain.Money(500000 + int64(i))})
		if err != nil {
			t.Fatal(err)
		}
		token, _, err := f.h.debts.CreateInvite(ctx, debt.ID, 42)
		if err != nil {
			t.Fatal(err)
		}
		f.h.Handle(ctx, f.b, &models.Update{Message: &models.Message{ID: i*2 + 1, From: &models.User{ID: userID}, Chat: models.Chat{ID: userID, Type: models.ChatTypePrivate}, Text: "/start debt_" + token}})
		f.h.Handle(ctx, f.b, &models.Update{CallbackQuery: &models.CallbackQuery{ID: "cb", From: models.User{ID: userID}, Data: callback(cbDebtAccept, debt.ID, false), Message: models.MaybeInaccessibleMessage{Message: &models.Message{ID: i*2 + 2, Chat: models.Chat{ID: userID, Type: models.ChatTypePrivate}}}}})
	}

	f.fake.reset()
	sharedCallback(f, 42, collectionCallback(view, "recent"))
	list := f.fake.find(t, "sendMessage", "42", "Кого добавить в чек")
	markup := list.form["reply_markup"]
	if strings.Count(markup, `"text":"Вася"`) != 3 || strings.Contains(markup, "Вася · 2") {
		t.Fatalf("недавние партнеры с одинаковыми именами показаны с номерами: %s", markup)
	}
	if !strings.Contains(markup, buttonReceiptCardContacts) {
		t.Fatalf("кнопка контактов потеряна: %s", markup)
	}
	if !strings.Contains(markup, `"url":"tg://user?id=7"`) {
		t.Fatalf("профиль без приватности не показан: %s", markup)
	}
	if !strings.Contains(markup, `"url":"https://t.me/vasya_public"`) {
		t.Fatalf("профиль по публичному имени не показан: %s", markup)
	}
	if strings.Contains(markup, "tg://user?id=8") || strings.Contains(markup, "tg://user?id=9") {
		t.Fatalf("ссылка по id показана там, где Telegram её запрещает: %s", markup)
	}
}
