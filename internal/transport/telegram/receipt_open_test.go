package telegram

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/receipt"
)

type ownerCardStore struct {
	*memory.Repository
}

func (s *ownerCardStore) UpdateReceiptOwnerMessage(ctx context.Context, id string, owner int64, render func(context.Context, int) (int, error)) error {
	_, err := render(ctx, 1259)
	return err
}

func TestReceiptOpenFromListSendsFreshCard(t *testing.T) {
	f := newPhotoBot(t)
	view := sharedReceipt(t, f)
	f.h.WithReceipts(receipt.New(&ownerCardStore{Repository: f.store}).WithAccounts(budget.New(f.store, time.UTC)))
	f.fake.reset()

	sharedCallback(f, 42, collectionCallback(view, "open"))

	card := f.fake.find(t, "sendMessage", "42", textReceiptCardNeedsPeople)
	if strings.Contains(card.form["reply_markup"], buttonReceiptSend) {
		t.Fatal("пустой состав не готов к отправке")
	}
}

func TestReceiptReturnFromMiniAppRestoresActions(t *testing.T) {
	f := newPhotoBot(t)
	view := sharedReceipt(t, f)
	view, err := f.h.receipts.AddCollaborationParticipant(context.Background(), view.ReceiptID, 42, view.Revision, 7, "Имран")
	if err != nil {
		t.Fatal(err)
	}
	f.h.WithReceipts(receipt.New(&ownerCardStore{Repository: f.store}).WithAccounts(f.h.service))
	f.message(1, "/start receipt_"+view.ReceiptID, false)

	card := f.fake.find(t, "sendMessage", "42", textReceiptCardSetup)
	if !strings.Contains(card.form["reply_markup"], collectionCallback(view, "send")) {
		t.Fatalf("нет актуальной кнопки отправки на карточке: %s", card.form["reply_markup"])
	}
	if !strings.Contains(card.form["text"], "Имран</a> — "+textReceiptCardNotSent) || strings.Contains(card.form["text"], textReceiptCardWaiting) {
		t.Fatalf("неверный статус в черновике: %s", card.form["text"])
	}
	last := f.fake.calls[len(f.fake.calls)-1]
	if last.method != "sendMessage" || last.form["text"] != card.form["text"] {
		t.Fatalf("сводка должна быть последним сообщением после возврата: %+v", last)
	}
	panel := f.fake.find(t, "sendMessage", "42", textReceiptCardPanel)
	for _, want := range []string{`"is_persistent":true`, buttonReceiptCardRecent, buttonReceiptCardContacts, buttonBack} {
		if !strings.Contains(panel.form["reply_markup"], want) {
			t.Fatalf("в нижней панели нет %s: %s", want, panel.form["reply_markup"])
		}
	}
	if !hasMenuButtonCall(f, "https://panel.example/app?receipt="+view.ReceiptID) || !hasMenuButtonCall(f, buttonReceiptCardEdit) || hasMenuButtonCall(f, PanelButton) {
		t.Fatal("боковая кнопка не осталась на редакторе открытого чека")
	}

	f.fake.reset()
	f.message(2, buttonBack, false)
	f.fake.find(t, "sendMessage", "42", textMenuRestored)
	if !hasMenuButtonCall(f, PanelButton) || hasMenuButtonCall(f, buttonReceiptCardEdit) {
		t.Fatal("выход из чека не вернул веб-панель")
	}
}

func TestReceiptSaveFromMiniAppRefreshesSendButton(t *testing.T) {
	f := newPhotoBot(t)
	ctx := context.Background()
	view := sharedReceipt(t, f)
	view, err := f.h.receipts.AddCollaborationParticipant(ctx, view.ReceiptID, 42, view.Revision, 7, "Имран")
	if err != nil {
		t.Fatal(err)
	}
	sharedCallback(f, 42, collectionCallback(view, "open"))
	f.fake.reset()

	service := receipt.New(&ownerCardStore{Repository: f.store}).WithAccounts(f.h.service)
	apiHandler := New(nil, f.h.service, f.h.logger).WithPanel(f.h.auth, f.h.panel).WithReceipts(service)
	service.WithOwnerUpdated(apiHandler.ReceiptOwnerUpdater(f.b))
	draft, err := service.Get(ctx, view.ReceiptID, 42)
	if err != nil {
		t.Fatal(err)
	}
	draft.Input.Total = 4000
	draft, err = service.Update(ctx, draft.ID, 42, draft.Revision, draft.Input)
	if err != nil {
		t.Fatal(err)
	}
	service.NotifyOwnerUpdated(ctx, 42, draft.ID)
	incomplete := f.fake.find(t, "editMessageText", "42", "позиции со включёнными сборами и скидкой дают")
	if strings.Contains(incomplete.form["reply_markup"], buttonReceiptSend) || !strings.Contains(incomplete.form["reply_markup"], buttonReceiptCardEdit) {
		t.Fatalf("до исправления итога должен быть доступен редактор: %+v", incomplete.form)
	}
	f.fake.reset()
	draft.Input.Total = 3000
	draft.Input.Place = "Кафе"
	updated, err := service.Update(ctx, draft.ID, 42, draft.Revision, draft.Input)
	if err != nil {
		t.Fatal(err)
	}
	service.NotifyOwnerUpdated(ctx, 42, draft.ID)

	card := f.fake.find(t, "editMessageText", "42", "Кафе")
	view.Revision = updated.Revision
	if !strings.Contains(card.form["reply_markup"], collectionCallback(view, "send")) {
		t.Fatalf("после сохранения в карточке осталась старая кнопка: %s", card.form["reply_markup"])
	}
	if f.fake.sentTo("42") != 0 || hasMenuButtonCall(f, PanelButton) || hasMenuButtonCall(f, buttonReceiptCardEdit) {
		t.Fatal("сохранение перезаписало клавиатуру или боковую кнопку")
	}
}

func TestReceiptDeleteFromMiniAppRestoresMenu(t *testing.T) {
	f := newPhotoBot(t)
	ctx := context.Background()
	view := sharedReceipt(t, f)
	sharedCallback(f, 42, collectionCallback(view, "open"))
	f.message(1, buttonReceiptCardRecent, false)

	if err := f.h.receipts.Delete(ctx, view.ReceiptID, 42, view.Revision); err != nil {
		t.Fatal(err)
	}
	f.fake.reset()

	apiHandler := New(nil, f.h.service, f.h.logger).WithPanel(f.h.auth, f.h.panel)
	apiHandler.ReceiptDeletedNotifier(f.b)(ctx, 42)

	wantKeyboard, err := json.Marshal(menuKeyboard())
	if err != nil {
		t.Fatal(err)
	}
	msg := f.fake.find(t, "sendMessage", "42", textReceiptDeleted)
	if msg.form["reply_markup"] != string(wantKeyboard) {
		t.Fatalf("клавиатура после удаления = %s", msg.form["reply_markup"])
	}
	if !hasMenuButtonCall(f, PanelButton) || hasMenuButtonCall(f, buttonReceiptCardEdit) {
		t.Fatal("после удаления не вернулась боковая кнопка панели")
	}

	f.fake.reset()
	f.message(2, buttonBack, false)
	f.fake.find(t, "sendMessage", "42", textReceiptCardPanelExpired)
	if _, ok := f.h.pendingReceiptPick(42); ok {
		t.Fatal("состояние удалённого чека осталось в боте")
	}
}
