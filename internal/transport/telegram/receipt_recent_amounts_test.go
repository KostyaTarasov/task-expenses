package telegram

import (
	"context"
	"strings"
	"testing"
	"time"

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
	if strings.Contains(empty.form["reply_markup"], buttonPickContact) || !strings.Contains(empty.form["reply_markup"], buttonBack) {
		t.Fatalf("в пустом списке лишние или недостающие кнопки: %s", empty.form["reply_markup"])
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
	if got := list.form["link_preview_options"]; got != `{"is_disabled":true}` {
		t.Fatalf("предпросмотр ссылок должен быть отключён: %s", got)
	}
	markup := list.form["reply_markup"]
	if !strings.Contains(markup, `"keyboard"`) || strings.Contains(markup, `"inline_keyboard"`) {
		t.Fatalf("список не показан нижней панелью: %s", markup)
	}
	for _, want := range []string{`"text":"Вася"`, `"text":"Вася · 2"`, `"text":"Вася · 3"`, buttonBack} {
		if !strings.Contains(markup, want) {
			t.Fatalf("в нижней панели нет %s: %s", want, markup)
		}
	}
	if strings.Contains(markup, buttonPickContact) {
		t.Fatalf("в списке недавних есть лишняя кнопка контактов: %s", markup)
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
	f.fake.find(t, "sendMessage", "42", textReceiptParticipantAdded)
	card := f.fake.find(t, "sendMessage", "42", textReceiptAmountsSendHint)
	if !strings.Contains(card.form["text"], textReceiptCardNotSent) || !strings.Contains(card.form["reply_markup"], buttonReceiptSend) {
		t.Fatalf("после выбора недавнего должна появиться сводка с дальнейшим действием: %+v", card.form)
	}
	if _, ok := f.h.pendingReceiptPick(42); ok {
		t.Fatal("состояние выбора не очищено после добавления")
	}

	f.fake.reset()
	sharedCallback(f, 42, collectionCallback(view, "recent"))
	f.fake.find(t, "sendMessage", "42", "Кого добавить в чек")
	sharedCallback(f, 42, collectionCallback(view, "open"))
	if _, ok := f.h.pendingReceiptPick(42); !ok {
		t.Fatal("callback на карточке сбросил выбор участников")
	}

	f.h.forgetReceiptPick(42)
	f.h.Handle(ctx, f.b, &models.Update{Message: &models.Message{ID: 103, From: &models.User{ID: 42}, Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate}, Text: buttonPickContact}})
	stale := f.fake.find(t, "sendMessage", "42", textReceiptPickExpired)
	if !strings.Contains(stale.form["reply_markup"], buttonBudget) {
		t.Fatalf("после устаревшей клавиатуры нет меню: %s", stale.form["reply_markup"])
	}

	sharedCallback(f, 42, collectionCallback(view, "recent"))
	f.h.Handle(ctx, f.b, &models.Update{Message: &models.Message{ID: 104, From: &models.User{ID: 42}, Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate}, Text: buttonBack}})
	pick, ok := f.h.pendingReceiptPick(42)
	if !ok || pick.listing {
		t.Fatalf("«Назад» не вернул к шагу выбора: %+v %v", pick, ok)
	}
	f.h.Handle(ctx, f.b, &models.Update{Message: &models.Message{ID: 105, From: &models.User{ID: 42}, Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate}, Text: buttonBack}})
	if _, ok := f.h.pendingReceiptPick(42); ok {
		t.Fatal("«Назад» с первого шага не закрыл выбор")
	}
	f.fake.find(t, "sendMessage", "42", textMenuRestored)

	sharedCallback(f, 42, collectionCallback(view, "recent"))
	pick, ok = f.h.pendingReceiptPick(42)
	if !ok || len(pick.partners) < 2 {
		t.Fatalf("нет второго недавнего участника: %+v %v", pick, ok)
	}
	wantID := pick.partners[1].UserID
	f.h.Handle(ctx, f.b, &models.Update{Message: &models.Message{ID: 106, From: &models.User{ID: 42}, Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate}, Text: pick.labels[1]}})
	recipients, err := f.h.receipts.Recipients(ctx, draft.ID, 42)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, person := range recipients {
		if person.UserID == wantID {
			found = true
		}
	}
	if !found {
		t.Fatalf("второй тёзка не добавлен: id=%d, получатели=%+v", wantID, recipients)
	}

	requestID, err := f.h.receipts.ContactRequest(ctx, draft.ID, 42)
	if err != nil {
		t.Fatal(err)
	}
	f.fake.reset()
	f.h.Handle(ctx, f.b, &models.Update{Message: &models.Message{ID: 107, From: &models.User{ID: 42}, Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate}, UsersShared: &models.UsersShared{RequestID: int(requestID), Users: []models.SharedUser{{UserID: 55, FirstName: "Новый"}}}}})
	added := f.fake.find(t, "sendMessage", "42", textReceiptParticipantsAdded)
	if !strings.Contains(added.form["reply_markup"], buttonReceiptCardRecent) || hasMenuButtonCall(f, PanelButton) {
		t.Fatal("выбор из контактов закрыл действия чека")
	}

	f.fake.reset()
	f.h.Handle(ctx, f.b, textUpdate(42, buttonReceiptCardRecent))
	pick, ok = f.h.pendingReceiptPick(42)
	if !ok || !pick.card || !pick.listing {
		t.Fatal("после контактов не открылся список недавних")
	}
	label := ""
	for i, partner := range pick.partners {
		if partner.UserID != wantID {
			label = pick.labels[i]
			break
		}
	}
	if label == "" {
		t.Fatal("в списке нет ещё одного участника")
	}
	f.h.Handle(ctx, f.b, textUpdate(42, label))
	added = f.fake.find(t, "sendMessage", "42", textReceiptParticipantAdded)
	if !strings.Contains(added.form["reply_markup"], buttonReceiptCardContacts) || hasMenuButtonCall(f, PanelButton) {
		t.Fatal("выбор из недавних закрыл действия чека")
	}

	if got := receiptContactLimit(domain.ReceiptCollaborationView{Participants: make([]domain.ReceiptParticipantView, 9)}); got != 1 {
		t.Fatalf("свободно одно место, а лимит=%d", got)
	}
	if got := receiptContactLimit(domain.ReceiptCollaborationView{Participants: make([]domain.ReceiptParticipantView, 1)}); got != 9 {
		t.Fatalf("свободно девять мест, а лимит=%d", got)
	}
}

func TestReceiptCardPanelFromList(t *testing.T) {
	f := newPhotoBot(t)
	ctx := context.Background()
	draft, err := f.h.receipts.Create(ctx, 42, domain.ReceiptInput{Currency: "RUB", Total: 2000, Items: []domain.ReceiptItem{{ID: "a", Name: "Суп", Amount: 2000}}, Participants: []string{"Я"}})
	if err != nil {
		t.Fatal(err)
	}
	view, err := f.h.receipts.StartCollaboration(ctx, draft.ID, 42, draft.Revision, domain.ReceiptModeAmounts)
	if err != nil {
		t.Fatal(err)
	}
	view, err = f.h.receipts.AddCollaborationParticipant(ctx, draft.ID, 42, view.Revision, 77, "Петя")
	if err != nil {
		t.Fatal(err)
	}

	f.fake.reset()
	sharedCallback(f, 42, collectionCallback(view, "open"))
	panel := f.fake.find(t, "sendMessage", "42", textReceiptCardPanel)
	if !strings.Contains(panel.form["reply_markup"], `"is_persistent":true`) {
		t.Fatalf("панель чека не закреплена: %s", panel.form["reply_markup"])
	}
	for _, want := range []string{buttonReceiptCardRecent, buttonReceiptCardContacts, buttonBack, `"request_users"`} {
		if !strings.Contains(panel.form["reply_markup"], want) {
			t.Fatalf("в панели чека нет %s: %s", want, panel.form["reply_markup"])
		}
	}
	if strings.Contains(panel.form["reply_markup"], buttonReceiptSend) {
		t.Fatalf("кнопка отправки осталась в нижней панели: %s", panel.form["reply_markup"])
	}
	if strings.Contains(panel.form["reply_markup"], buttonReceiptCardEdit) {
		t.Fatalf("reply-кнопка редактора не должна открывать Mini App без initData: %s", panel.form["reply_markup"])
	}
	if !hasMenuButtonCall(f, "https://panel.example/app?receipt="+view.ReceiptID) || !hasMenuButtonCall(f, buttonReceiptCardEdit) {
		t.Fatal("кнопка меню не ведёт в редактор чека")
	}
	card := f.fake.find(t, "sendMessage", "42", textReceiptCardSetup)
	if !strings.Contains(card.form["reply_markup"], collectionCallback(view, "send")) {
		t.Fatalf("в карточке нет кнопки отправки: %s", card.form["reply_markup"])
	}
	if strings.Contains(card.form["reply_markup"], collectionCallback(view, "recent")) || strings.Contains(card.form["reply_markup"], buttonReceiptCardEdit) {
		t.Fatalf("дубли действий остались в сообщении карточки: %s", card.form["reply_markup"])
	}
	pick, ok := f.h.pendingReceiptPick(42)
	if !ok || !pick.card || pick.listing {
		t.Fatalf("панель чека не запомнена: %+v %v", pick, ok)
	}
	f.h.receiptPicksMu.Lock()
	pick.until = time.Now().Add(-time.Minute)
	f.h.receiptPicks[42] = pick
	f.h.receiptPicksMu.Unlock()

	f.fake.reset()
	f.h.Handle(ctx, f.b, textUpdate(42, buttonReceiptCardRecent))
	f.fake.find(t, "sendMessage", "42", textReceiptRecentEmpty)
	pick, ok = f.h.pendingReceiptPick(42)
	if !ok || !pick.card || !pick.listing {
		t.Fatalf("недавние из панели чека потеряли состояние: %+v %v", pick, ok)
	}

	f.fake.reset()
	f.h.Handle(ctx, f.b, textUpdate(42, buttonBack))
	back := f.fake.find(t, "sendMessage", "42", textReceiptCardPanel)
	if !strings.Contains(back.form["reply_markup"], buttonReceiptCardContacts) {
		t.Fatalf("«Назад» не вернул панель чека: %s", back.form["reply_markup"])
	}

	f.fake.reset()
	f.h.Handle(ctx, f.b, textUpdate(42, buttonBack))
	f.fake.find(t, "sendMessage", "42", textMenuRestored)
	if !hasMenuButtonCall(f, PanelButton) {
		t.Fatal("кнопка меню не вернулась на веб-панель")
	}
	if _, ok := f.h.pendingReceiptPick(42); ok {
		t.Fatal("«Назад» из панели чека не закрыл состояние")
	}

	f.fake.reset()
	sharedCallback(f, 42, collectionCallback(view, "open"))
	sharedCallback(f, 42, collectionCallback(view, "send"))
	f.fake.find(t, "sendMessage", "42", "Отправлено новых приглашений")
	if !hasMenuButtonCall(f, PanelButton) {
		t.Fatal("кнопка меню не вернулась на веб-панель")
	}
	if _, ok := f.h.pendingReceiptPick(42); ok {
		t.Fatal("после отправки состояние панели чека не закрыто")
	}

	f.fake.reset()
	sharedCallback(f, 42, collectionCallback(view, "open"))
	if got := f.fake.sentTo("42"); got != 1 {
		t.Fatalf("панель чека показана для чека не в настройке: %d сообщений", got)
	}
}

func TestReceiptCardPanelMenuButtonRestoredOnOtherSection(t *testing.T) {
	f := newPhotoBot(t)
	ctx := context.Background()
	draft, err := f.h.receipts.Create(ctx, 42, domain.ReceiptInput{Currency: "RUB", Total: 1000, Items: []domain.ReceiptItem{{ID: "a", Name: "Суп", Amount: 1000}}, Participants: []string{"Я"}})
	if err != nil {
		t.Fatal(err)
	}
	view, err := f.h.receipts.StartCollaboration(ctx, draft.ID, 42, draft.Revision, domain.ReceiptModeAmounts)
	if err != nil {
		t.Fatal(err)
	}

	sharedCallback(f, 42, collectionCallback(view, "open"))
	if !hasMenuButtonCall(f, buttonReceiptCardEdit) {
		t.Fatal("открытие чека не поставило кнопку редактора")
	}
	f.fake.reset()
	f.message(43, buttonReceipts, false)
	if !hasMenuButtonCall(f, PanelButton) {
		t.Fatal("уход в другой раздел оставил кнопку редактора чека")
	}
	if _, ok := f.h.pendingReceiptPick(42); ok {
		t.Fatal("уход в другой раздел не закрыл панель чека")
	}

	f.fake.reset()
	sharedCallback(f, 42, collectionCallback(view, "open"))
	f.fake.reset()
	f.message(44, buttonHelp, false)
	if !hasMenuButtonCall(f, PanelButton) {
		t.Fatal("уход в помощь оставил кнопку редактора чека")
	}
}

func hasMenuButtonCall(f *photoBot, text string) bool {
	f.fake.mu.Lock()
	defer f.fake.mu.Unlock()
	for _, call := range f.fake.calls {
		if call.method == "setChatMenuButton" && strings.Contains(call.form["menu_button"], text) {
			return true
		}
	}
	return false
}

func textUpdate(userID int64, text string) *models.Update {
	return &models.Update{Message: &models.Message{ID: 200, From: &models.User{ID: userID}, Chat: models.Chat{ID: userID, Type: models.ChatTypePrivate}, Text: text}}
}

func TestReceiptRecentPickInChatAfterPanelChange(t *testing.T) {
	f := newPhotoBot(t)
	ctx := context.Background()
	draft, err := f.h.receipts.Create(ctx, 42, domain.ReceiptInput{Currency: "RUB", Total: 3000, Items: []domain.ReceiptItem{{ID: "a", Name: "Суп", Amount: 3000}}, Participants: []string{"Я"}})
	if err != nil {
		t.Fatal(err)
	}
	view, err := f.h.receipts.StartCollaboration(ctx, draft.ID, 42, draft.Revision, domain.ReceiptModeAmounts)
	if err != nil {
		t.Fatal(err)
	}
	for i, person := range []struct {
		id   int64
		name string
	}{{7, "Аня"}, {8, "Боря"}} {
		debt, err := f.h.debts.Create(ctx, domain.CreateDebt{UserID: 42, Direction: domain.OwedToMe, Counterparty: person.name, Amount: domain.Money(1000 + int64(i))})
		if err != nil {
			t.Fatal(err)
		}
		token, _, err := f.h.debts.CreateInvite(ctx, debt.ID, 42)
		if err != nil {
			t.Fatal(err)
		}
		f.h.Handle(ctx, f.b, &models.Update{Message: &models.Message{ID: i*2 + 1, From: &models.User{ID: person.id}, Chat: models.Chat{ID: person.id, Type: models.ChatTypePrivate}, Text: "/start debt_" + token}})
		f.h.Handle(ctx, f.b, &models.Update{CallbackQuery: &models.CallbackQuery{ID: "cb", From: models.User{ID: person.id}, Data: callback(cbDebtAccept, debt.ID, false), Message: models.MaybeInaccessibleMessage{Message: &models.Message{ID: i*2 + 2, Chat: models.Chat{ID: person.id, Type: models.ChatTypePrivate}}}}})
	}

	sharedCallback(f, 42, collectionCallback(view, "recent"))
	pick, ok := f.h.pendingReceiptPick(42)
	if !ok || len(pick.partners) != 2 {
		t.Fatalf("в чате нет двух недавних: %+v %v", pick, ok)
	}
	labels := map[int64]string{}
	for i, partner := range pick.partners {
		labels[partner.UserID] = pick.labels[i]
	}
	if _, err := f.h.receipts.AddCollaborationParticipant(ctx, draft.ID, 42, view.Revision, 7, "Аня"); err != nil {
		t.Fatal(err)
	}

	f.fake.reset()
	f.h.Handle(ctx, f.b, textUpdate(42, labels[7]))
	f.fake.find(t, "sendMessage", "42", textReceiptParticipantExists)
	sharedCallback(f, 42, collectionCallback(view, "recent"))
	f.fake.reset()
	f.h.Handle(ctx, f.b, textUpdate(42, labels[8]))
	f.fake.find(t, "sendMessage", "42", textReceiptParticipantAdded)
	recipients, err := f.h.receipts.Recipients(ctx, draft.ID, 42)
	if err != nil || len(recipients) != 2 {
		t.Fatalf("после выбора в панели и в чате ожидались двое без дублей: %+v %v", recipients, err)
	}

	f.fake.reset()
	sharedCallback(f, 42, collectionCallback(view, "recent"))
	empty := f.fake.find(t, "sendMessage", "42", textReceiptRecentEmpty)
	if strings.Contains(empty.form["reply_markup"], labels[7]) || strings.Contains(empty.form["reply_markup"], labels[8]) {
		t.Fatalf("в чате предложены уже добавленные: %s", empty.form["reply_markup"])
	}
}
