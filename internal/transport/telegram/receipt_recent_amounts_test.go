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
	if !strings.Contains(empty.form["reply_markup"], buttonPickContact) || !strings.Contains(empty.form["reply_markup"], `"request_users"`) || !strings.Contains(empty.form["reply_markup"], buttonBack) {
		t.Fatalf("кнопки выбора потеряны при пустом списке: %s", empty.form["reply_markup"])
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
	if !strings.Contains(markup, `"keyboard"`) || strings.Contains(markup, `"inline_keyboard"`) {
		t.Fatalf("список не показан нижней панелью: %s", markup)
	}
	for _, want := range []string{`"text":"Вася"`, `"text":"Вася · 2"`, `"text":"Вася · 3"`, buttonPickContact, buttonBack} {
		if !strings.Contains(markup, want) {
			t.Fatalf("в нижней панели нет %s: %s", want, markup)
		}
	}
	if !strings.Contains(list.form["text"], `href="tg://user?id=7"`) {
		t.Fatalf("профиль без приватности не показан: %s", list.form["text"])
	}
	if !strings.Contains(list.form["text"], `href="https://t.me/vasya_public"`) {
		t.Fatalf("профиль по публичному имени не показан: %s", list.form["text"])
	}
	if strings.Contains(list.form["text"], "tg://user?id=8") || strings.Contains(list.form["text"], "tg://user?id=9") {
		t.Fatalf("ссылка по id показана там, где Telegram её запрещает: %s", list.form["text"])
	}

	f.h.Handle(ctx, f.b, &models.Update{Message: &models.Message{ID: 100, From: &models.User{ID: 42}, Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate}, Text: buttonBack}})
	choose := f.fake.find(t, "sendMessage", "42", "«Недавние» покажет")
	if !strings.Contains(choose.form["reply_markup"], buttonRecentPartners) || !strings.Contains(choose.form["reply_markup"], buttonPickContact) {
		t.Fatalf("назад не вернул к выбору: %s", choose.form["reply_markup"])
	}

	f.h.Handle(ctx, f.b, &models.Update{Message: &models.Message{ID: 101, From: &models.User{ID: 42}, Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate}, Text: buttonRecentPartners}})
	f.fake.find(t, "sendMessage", "42", "Кого добавить в чек")

	f.h.Handle(ctx, f.b, &models.Update{Message: &models.Message{ID: 102, From: &models.User{ID: 42}, Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate}, Text: "Вася · 2"}})
	f.fake.find(t, "sendMessage", "42", "Участник добавлен")
	if _, ok := f.h.pendingReceiptPick(42); ok {
		t.Fatal("состояние выбора не очищено после добавления")
	}
}
