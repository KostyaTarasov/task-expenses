package telegram

import (
	"context"
	"math"
	"strings"
	"testing"

	"github.com/KostyaTarasov/task-expenses/internal/app/receipt"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestCancelledCollectionButtonsCannotSendToReplacementParticipant(t *testing.T) {
	f := newPhotoBot(t)
	ctx := context.Background()
	old := sharedReceipt(t, f)
	old, err := f.h.receipts.AddCollaborationParticipant(ctx, old.ReceiptID, 42, old.Revision, 7, "Самвел")
	if err != nil {
		t.Fatal(err)
	}
	old, err = f.h.receipts.PublishCollaboration(ctx, old.ReceiptID, 42, old.Revision)
	if err != nil {
		t.Fatal(err)
	}
	staleSend, staleResend := collectionCallback(old, "send"), collectionCallback(old, "resend:1")
	cancelled, err := f.h.receipts.CancelCollaboration(ctx, old.ReceiptID, 42, old.Revision)
	if err != nil {
		t.Fatal(err)
	}
	current, err := f.h.receipts.StartCollaboration(ctx, old.ReceiptID, 42, cancelled.Revision, "items")
	if err != nil {
		t.Fatal(err)
	}
	current, err = f.h.receipts.AddCollaborationParticipant(ctx, current.ReceiptID, 42, current.Revision, 8, "Самвел")
	if err != nil {
		t.Fatal(err)
	}
	draft, err := f.h.receipts.Get(ctx, current.ReceiptID, 42)
	if err != nil {
		t.Fatal(err)
	}
	draft.Input.NeedsReview = false
	if _, err = f.h.receipts.Update(ctx, draft.ID, 42, draft.Revision, draft.Input); err != nil {
		t.Fatal(err)
	}
	f.h.WithReceipts(receipt.New(f.store))
	for _, data := range []string{staleSend, staleResend, receiptCallback(old.ReceiptID, "send")} {
		sharedCallback(f, 42, data)
	}
	current, err = f.h.receipts.Collaboration(ctx, current.ReceiptID, 42)
	if err != nil || current.State != "setup" || f.fake.sentTo("7") != 0 || f.fake.sentTo("8") != 0 {
		t.Fatalf("stale button acted on new collection: %+v %v", current, err)
	}
	sharedCallback(f, 42, collectionCallback(current, "send"))
	sharedCallback(f, 42, staleResend)
	if f.fake.sentTo("7") != 0 || f.fake.sentTo("8") != 1 {
		t.Fatalf("wrong destination or replay: old=%d new=%d", f.fake.sentTo("7"), f.fake.sentTo("8"))
	}
}

func TestSendButtonRequiresCurrentParticipantList(t *testing.T) {
	f := newPhotoBot(t)
	ctx := context.Background()
	view := sharedReceipt(t, f)
	view, err := f.h.receipts.AddCollaborationParticipant(ctx, view.ReceiptID, 42, view.Revision, 7, "Самвел")
	if err != nil {
		t.Fatal(err)
	}
	stale := collectionCallback(view, "send")
	view, err = f.h.receipts.AddCollaborationParticipant(ctx, view.ReceiptID, 42, view.Revision, 8, "Володя")
	if err != nil {
		t.Fatal(err)
	}
	sharedCallback(f, 42, stale)
	if f.fake.sentTo("7") != 0 || f.fake.sentTo("8") != 0 {
		t.Fatal("old participant-list button sent invitations")
	}
	sharedCallback(f, 42, collectionCallback(view, "send"))
	if f.fake.sentTo("7") != 1 || f.fake.sentTo("8") != 1 {
		t.Fatal("current explicit button did not send to selected people")
	}
}

func TestEditedReceiptRefreshesOldSendButtonWithoutSending(t *testing.T) {
	f := newPhotoBot(t)
	ctx := context.Background()
	view := sharedReceipt(t, f)
	view, err := f.h.receipts.AddCollaborationParticipant(ctx, view.ReceiptID, 42, view.Revision, 7, "Самвел")
	if err != nil {
		t.Fatal(err)
	}
	stale := collectionCallback(view, "send")
	draft, err := f.h.receipts.Get(ctx, view.ReceiptID, 42)
	if err != nil {
		t.Fatal(err)
	}
	draft.Input.Total, draft.Input.Items[0].Amount = 4200, 2200
	updated, err := f.h.receipts.Update(ctx, draft.ID, 42, draft.Revision, draft.Input)
	if err != nil {
		t.Fatal(err)
	}
	sharedCallback(f, 42, stale)
	card := f.fake.find(t, "sendMessage", "42", "42 ₽")
	view.Revision = updated.Revision
	if !strings.Contains(card.form["reply_markup"], collectionCallback(view, "send")) || f.fake.sentTo("7") != 0 {
		t.Fatalf("старое действие не показало актуальную карточку: %+v", card.form)
	}
	panel := f.fake.find(t, "sendMessage", "42", textReceiptCardPanel)
	if strings.Contains(panel.form["reply_markup"], buttonReceiptSend) {
		t.Fatalf("кнопка отправки осталась в нижней панели: %s", panel.form["reply_markup"])
	}
	sharedCallback(f, 42, collectionCallback(view, "send"))
	f.fake.find(t, "sendMessage", "7", "42 ₽")
	sharedCallback(f, 42, stale)
	if f.fake.sentTo("7") != 1 {
		t.Fatalf("приглашений: %d", f.fake.sentTo("7"))
	}
}

func TestOldReceiptKeyboardCannotSendAnotherReceipt(t *testing.T) {
	f := newPhotoBot(t)
	ctx := context.Background()
	first, second := sharedReceipt(t, f), sharedReceipt(t, f)
	first, err := f.h.receipts.AddCollaborationParticipant(ctx, first.ReceiptID, 42, first.Revision, 7, "Первый")
	if err != nil {
		t.Fatal(err)
	}
	second, err = f.h.receipts.AddCollaborationParticipant(ctx, second.ReceiptID, 42, second.Revision, 8, "Второй")
	if err != nil {
		t.Fatal(err)
	}
	sharedCallback(f, 42, collectionCallback(first, "open"))
	f.fake.forbidden["42"] = true
	sharedCallback(f, 42, collectionCallback(second, "open"))
	f.fake.forbidden["42"] = false
	for _, label := range []string{buttonReceiptSend, buttonReceiptSendPrevious, buttonReceiptSendViaBot} {
		f.message(1, label, false)
	}
	f.fake.find(t, "sendMessage", "42", textReceiptSendOnCard)
	if f.fake.sentTo("7") != 0 || f.fake.sentTo("8") != 0 {
		t.Fatal("старая нижняя клавиатура отправила приглашение")
	}
	sharedCallback(f, 42, collectionCallback(first, "send"))
	if f.fake.sentTo("7") != 1 || f.fake.sentTo("8") != 0 {
		t.Fatal("кнопка на карточке отправила приглашение не тому участнику")
	}
}

func TestBoundReceiptCallbacksFitTelegram(t *testing.T) {
	view := domain.ReceiptCollaborationView{ReceiptID: strings.Repeat("a", 32), CallbackVersion: math.MaxInt64, Revision: math.MaxInt64}
	for _, action := range []string{"add:9223372036854775807", "send", "resend:9", "contacts", "open", "debt:9"} {
		if value := collectionCallback(view, action); len(value) > 64 || value == "" {
			t.Fatalf("invalid callback %q: %s", action, value)
		}
	}
}
