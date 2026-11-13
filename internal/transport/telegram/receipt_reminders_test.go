package telegram

import (
	"context"
	"strings"
	"testing"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestReceiptReminderUsesCurrentButtonsForEachParty(t *testing.T) {
	f := newPhotoBot(t)
	ctx := context.Background()
	view := sharedReceipt(t, f)
	view.Input.Place = "Суп и хлеб"
	view.Mode, view.State = domain.ReceiptModeEqual, domain.ReceiptStateCollecting
	if err := f.h.sendReceiptReminder(ctx, f.b, view, domain.ReceiptRecipient{UserID: 42}); err != nil {
		t.Fatal(err)
	}
	owner := f.fake.find(t, "sendMessage", "42", "Завершить сейчас")
	if !strings.Contains(owner.form["reply_markup"], "?receipt="+view.ReceiptID) {
		t.Fatalf("нет ссылки на чек: %s", owner.form["reply_markup"])
	}
	view.Owner = false
	if err := f.h.sendReceiptReminder(ctx, f.b, view, domain.ReceiptRecipient{UserID: 7, Slot: 1}); err != nil {
		t.Fatal(err)
	}
	guest := f.fake.find(t, "sendMessage", "7", "нужен твой ответ по чеку «Суп и хлеб»")
	if !strings.Contains(guest.form["reply_markup"], collectionCallback(view, "eqyes")) {
		t.Fatalf("нет кнопки для ответа: %s", guest.form["reply_markup"])
	}
}
