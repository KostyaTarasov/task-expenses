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
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot/models"
)

type ownerCardStore struct {
	*memory.Repository
}

func TestPlainStartRecoversPendingReceiptAfterFailedDelivery(t *testing.T) {
	f := newPhotoBot(t)
	ctx := t.Context()
	newReceipt := func(guest int64) domain.ReceiptCollaborationView {
		t.Helper()
		draft, err := f.h.receipts.Create(ctx, 42, domain.ReceiptInput{Currency: "RUB", Total: 3000})
		if err != nil {
			t.Fatal(err)
		}
		view, err := f.h.receipts.StartCollaboration(ctx, draft.ID, 42, draft.Revision, domain.ReceiptModeEqual)
		if err != nil {
			t.Fatal(err)
		}
		view, err = f.h.receipts.AddCollaborationParticipant(ctx, draft.ID, 42, view.Revision, guest, "Гость")
		if err != nil {
			t.Fatal(err)
		}
		return view
	}
	send := func(view domain.ReceiptCollaborationView, guest string) domain.ReceiptCollaborationView {
		t.Helper()
		f.fake.forbidden[guest] = true
		result, err := f.h.ReceiptInvitationSender(f.b)(ctx, view.ReceiptID, 42, view.Revision)
		delete(f.fake.forbidden, guest)
		if err != nil || result.Failed != 1 {
			t.Fatalf("не воспроизвелась недоставка: %+v, %v", result, err)
		}
		return result.View
	}
	start := func(command string) {
		t.Helper()
		f.fake.reset()
		f.h.Handle(ctx, f.b, &models.Update{Message: &models.Message{
			From: &models.User{ID: 7, FirstName: "Гость"}, Chat: models.Chat{ID: 7, Type: models.ChatTypePrivate}, Text: command,
		}})
	}

	first := newReceipt(7)
	start("/start")
	if f.fake.sentTo("7") != 1 {
		t.Fatal("черновик появился до отправки приглашения")
	}
	first = send(first, "7")
	start("/start")
	message := f.fake.find(t, "sendMessage", "7", "Твоя доля — 15 ₽")
	if !strings.Contains(message.form["reply_markup"], collectionCallback(first, "eqyes")) ||
		!strings.Contains(message.form["reply_markup"], collectionCallback(first, "eqno")) {
		t.Fatalf("нет кнопок ответа в карточке: %+v", message.form)
	}
	current, err := f.h.receipts.Collaboration(ctx, first.ReceiptID, 7)
	if err != nil || current.Participants[current.SelfSlot].Status != domain.ReceiptParticipantPending {
		t.Fatalf("Старт изменил статус ответа: %+v, %v", current, err)
	}

	second := send(newReceipt(7), "7")
	other := send(newReceipt(8), "8")
	unsent := newReceipt(7)
	if _, err := f.h.receipts.PublishCollaboration(ctx, unsent.ReceiptID, 42, unsent.Revision); err != nil {
		t.Fatal(err)
	}
	start("/start@family_bot")
	list := f.fake.find(t, "sendMessage", "7", textReceiptPendingOnStart)
	markup := list.form["reply_markup"]
	if !strings.Contains(markup, collectionCallback(first, "open")) || !strings.Contains(markup, collectionCallback(second, "open")) ||
		strings.Contains(markup, other.ReceiptID) || strings.Contains(markup, unsent.ReceiptID) || strings.Contains(markup, "eqyes") {
		t.Fatalf("в списке должны быть только два чека для выбора: %s", markup)
	}

	start("/start " + receiptInviteFor(first, domain.ReceiptRecipient{Slot: 1}, domain.LanguageRussian).start)
	f.fake.find(t, "sendMessage", "7", collectionCallback(first, "eqyes"))
	if f.fake.sentTo("7") != 1 {
		t.Fatal("личная ссылка должна открыть только выбранный чек")
	}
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

	wantKeyboard, err := json.Marshal(menuKeyboard(domain.LanguageRussian))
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
