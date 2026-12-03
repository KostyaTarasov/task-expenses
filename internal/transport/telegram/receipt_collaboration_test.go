package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/auth"
	"github.com/KostyaTarasov/task-expenses/internal/app/invest"
	"github.com/KostyaTarasov/task-expenses/internal/app/receipt"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func sharedReceipt(t *testing.T, f *photoBot) domain.ReceiptCollaborationView {
	t.Helper()
	ctx := context.Background()
	draft, err := f.h.receipts.Create(ctx, 42, domain.ReceiptInput{Currency: "RUB", Total: 3000, Items: []domain.ReceiptItem{{ID: "a", Name: "Суп", Amount: 1000}, {ID: "b", Name: "Рыба", Amount: 2000}}, Participants: []string{"Я"}})
	if err != nil {
		t.Fatal(err)
	}
	view, err := f.h.receipts.StartCollaboration(ctx, draft.ID, 42, draft.Revision, "items")
	if err != nil {
		t.Fatal(err)
	}
	return view
}

func sharedCallback(f *photoBot, user int64, data string) {
	f.h.Handle(context.Background(), f.b, &models.Update{CallbackQuery: &models.CallbackQuery{ID: "receipt-button", From: models.User{ID: user}, Data: data, Message: models.MaybeInaccessibleMessage{Message: &models.Message{ID: 10, Chat: models.Chat{ID: user, Type: models.ChatTypePrivate}}}}})
}

func TestManualReceiptAddsContactBeforeSharingDebt(t *testing.T) {
	f := newPhotoBot(t)
	f.h.debts.WithNotifier(NewNotifier(f.b, f.h.logger))
	ctx := context.Background()
	d, err := f.h.receipts.Create(ctx, 42, domain.ReceiptInput{Currency: "RUB"})
	if err != nil {
		t.Fatal(err)
	}
	view, err := f.h.receipts.StartCollaboration(ctx, d.ID, 42, d.Revision, domain.ReceiptModeManual)
	if err != nil {
		t.Fatal(err)
	}
	f.message(1, "/start receipt_"+d.ID, false)
	panel := f.fake.find(t, "sendMessage", "42", textReceiptCardPanel)
	if strings.Contains(panel.form["reply_markup"], buttonReceiptSend) || !strings.Contains(panel.form["reply_markup"], buttonReceiptContinue) || !strings.Contains(panel.form["reply_markup"], "step=people") {
		t.Fatalf("unexpected draft keyboard: %s", panel.form["reply_markup"])
	}
	request, err := f.h.receipts.ContactRequest(ctx, d.ID, 42)
	if err != nil {
		t.Fatal(err)
	}
	f.h.Handle(ctx, f.b, &models.Update{Message: &models.Message{ID: 2, From: &models.User{ID: 42}, Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate}, UsersShared: &models.UsersShared{RequestID: int(request), Users: []models.SharedUser{{UserID: 7, FirstName: "Самвел"}}}}})
	view, err = f.h.receipts.Collaboration(ctx, d.ID, 42)
	if err != nil || len(view.Input.Participants) != 2 || view.Input.Participants[1] != "Самвел" || f.fake.sentTo("7") != 0 {
		t.Fatalf("picked contact: %+v, %v", view, err)
	}
	in := view.Input
	in.Total = 3000
	in.Items = []domain.ReceiptItem{{ID: "tea", Name: "Чай", Amount: 1000}, {ID: "soup", Name: "Суп", Amount: 2000}}
	in.Allocations = map[string][]int{"tea": {0}, "soup": {1}}
	d, err = f.h.receipts.Update(ctx, d.ID, 42, view.Revision, in)
	if err != nil {
		t.Fatal(err)
	}
	f.fake.reset()
	f.message(3, "/start receipt_"+d.ID, false)
	card := f.fake.find(t, "sendMessage", "42", textReceiptManualReview)
	if !strings.Contains(card.form["text"], "Самвел — 20 ₽") || strings.Contains(card.form["reply_markup"], buttonReceiptSend) {
		t.Fatalf("ручной черновик должен показать доли и предложить сохранить расчёт: %+v", card.form)
	}
	if _, err := f.h.receipts.Commit(ctx, d.ID, 42, d.Revision); err != nil {
		t.Fatal(err)
	}
	f.fake.reset()
	f.message(4, "/start receipt_"+d.ID, false)
	card = f.fake.find(t, "sendMessage", "42", textReceiptManualDraft)
	if !strings.Contains(card.form["text"], "30 ₽") || !strings.Contains(card.form["reply_markup"], collectionCallback(view, "debtall")) || f.fake.sentTo("7") != 0 {
		t.Fatalf("сохранённый расчёт должен показать итог и предложить отправку: %+v", card.form)
	}
	sharedCallback(f, 42, collectionCallback(view, "debtall"))
	if f.fake.sentTo("7") != 1 {
		t.Fatal("saved contact did not receive the debt")
	}
	sharedCallback(f, 42, collectionCallback(view, "forward:1"))
	f.fake.find(t, "sendMessage", "42", textReceiptForwardUnavailable)
	if f.fake.sentTo("7") != 1 {
		t.Fatal("пересылка повторно отправила доставленный долг")
	}
}

func TestMiniAppAddsContactsToCurrentReceipt(t *testing.T) {
	f := newPhotoBot(t)
	ctx := context.Background()
	in := domain.ReceiptInput{
		Total: 3000, Participants: []string{"Я", "Маша"},
		Items:       []domain.ReceiptItem{{ID: "soup", Name: "Суп", Amount: 3000}},
		Allocations: map[string][]int{"soup": {1}},
	}
	d, err := f.h.receipts.Create(ctx, 42, in)
	if err != nil {
		t.Fatal(err)
	}
	view, err := f.h.receipts.StartCollaboration(ctx, d.ID, 42, d.Revision, domain.ReceiptModeManual)
	if err != nil {
		t.Fatal(err)
	}
	prepare := f.h.ReceiptContactPreparer(f.b)
	if _, err := prepare(ctx, d.ID, 7); !errors.Is(err, domain.ErrReceiptNotFound) || len(callsOf(f.fake, "savePreparedKeyboardButton")) != 0 {
		t.Fatalf("чужой запрос: %v", err)
	}
	prepared, err := prepare(ctx, d.ID, 42)
	if err != nil || prepared != "prepared-contacts" {
		t.Fatalf("подготовка окна: %q, %v", prepared, err)
	}
	call := f.fake.find(t, "savePreparedKeyboardButton", "", "")
	var button models.KeyboardButton
	if err := json.Unmarshal([]byte(call.form["button"]), &button); err != nil {
		t.Fatal(err)
	}
	request := button.RequestUsers
	if call.form["user_id"] != "42" || request == nil || request.RequestID >= 0 || request.MaxQuantity != 8 || !request.RequestName || !request.RequestUsername {
		t.Fatalf("кнопка выбора: %+v, %s", request, call.form["user_id"])
	}
	update := &models.Update{Message: &models.Message{
		ID: 2, From: &models.User{ID: 42}, Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate},
		UsersShared: &models.UsersShared{RequestID: int(request.RequestID), Users: []models.SharedUser{
			{UserID: 7, FirstName: "Анна"},
			{UserID: 8, FirstName: "Имран"},
		}},
	}}
	f.h.Handle(ctx, f.b, update)
	f.h.Handle(ctx, f.b, update)
	fresh, err := f.h.receipts.Get(ctx, d.ID, 42)
	wantNames := []string{"Я", "Маша", "Анна", "Имран"}
	if err != nil || fresh.Revision != view.Revision+1 || !slices.Equal(fresh.Input.Participants, wantNames) ||
		len(fresh.Input.Items) != 1 || fresh.Input.Items[0].Name != "Суп" || !slices.Equal(fresh.Input.Allocations["soup"], []int{1}) {
		t.Fatalf("чек после выбора: %+v, %v", fresh, err)
	}
	if f.fake.sentTo("7") != 0 || f.fake.sentTo("8") != 0 {
		t.Fatal("выбор контактов отправил приглашения")
	}
}

func TestManualReceiptRestoresUndeliveredDebtFromCard(t *testing.T) {
	f := newPhotoBot(t)
	f.h.debts.WithNotifier(NewNotifier(f.b, f.h.logger))
	ctx := context.Background()
	d, err := f.h.receipts.Create(ctx, 42, domain.ReceiptInput{Total: 3000, Shares: []domain.Money{3000}})
	if err != nil {
		t.Fatal(err)
	}
	view, err := f.h.receipts.StartCollaboration(ctx, d.ID, 42, d.Revision, domain.ReceiptModeManual)
	if err != nil {
		t.Fatal(err)
	}
	view, err = f.h.receipts.AddCollaborationParticipant(ctx, d.ID, 42, view.Revision, 7, "Самвел")
	if err != nil {
		t.Fatal(err)
	}
	in := view.Input
	in.Shares = []domain.Money{1000, 2000}
	d, err = f.h.receipts.Update(ctx, d.ID, 42, view.Revision, in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.h.receipts.Commit(ctx, d.ID, 42, d.Revision); err != nil {
		t.Fatal(err)
	}
	f.fake.forbidden["7"] = true
	sharedCallback(f, 42, collectionCallback(view, "debtall"))
	f.fake.find(t, "sendMessage", "42", textReceiptPersonalList)
	f.fake.reset()
	f.message(2, "/start receipt_"+d.ID, false)
	forward := collectionCallback(view, "forward:1")
	f.fake.find(t, "sendMessage", "42", forward)
	sharedCallback(f, 8, forward)
	sharedCallback(f, 42, forward)
	message := f.fake.find(t, "sendMessage", "42", textReceiptPersonalList)
	var markup models.InlineKeyboardMarkup
	if err := json.Unmarshal([]byte(message.form["reply_markup"]), &markup); err != nil {
		t.Fatal(err)
	}
	if len(markup.InlineKeyboard) != 1 || len(markup.InlineKeyboard[0]) != 1 {
		t.Fatalf("не восстановилась кнопка пересылки: %+v", markup)
	}
	payload, ok := strings.CutPrefix(receiptForwardQuery(t, markup.InlineKeyboard[0][0]), receiptDebtSharePrefix)
	token, _, _ := strings.Cut(payload, ":")
	if !ok || f.fake.sentTo("7") != 0 || f.fake.sentTo("8") != 0 {
		t.Fatal("восстановление ссылки запустило отправку")
	}
	if _, err := f.h.debts.Claim(ctx, token, 8); !errors.Is(err, domain.ErrInviteNotFound) {
		t.Fatalf("ссылка стала доступна другому пользователю: %v", err)
	}
	if _, err := f.h.debts.Claim(ctx, token, 7); err != nil {
		t.Fatal(err)
	}
}

func TestReceiptForwardingListSurvivesSendTimeout(t *testing.T) {
	f := newPhotoBot(t)
	f.h.WithPanel(nil, "")
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	f.h.showFailedReceiptInvitations(ctx, f.b, 42, []undeliveredReceiptInvite{{name: "Имран", start: receiptInvitePrefix + strings.Repeat("a", 32)}})
	f.fake.find(t, "sendMessage", "42", textReceiptPersonalList+"Имран"+textReceiptForwardTap)

	f.fake.reset()
	f.h.showFailedReceiptInvitations(ctx, f.b, 42, []undeliveredReceiptInvite{{name: "Имран", username: "imran_example", start: receiptInvitePrefix + strings.Repeat("a", 32)}})
	message := f.fake.find(t, "sendMessage", "42", textReceiptPersonalList+"Имран")
	if strings.Contains(message.form["text"], textReceiptForwardTap) {
		t.Fatalf("подсказка про карточку в обычном черновике: %s", message.form["text"])
	}
}

func TestReceiptInvitationResultSeparatesSkippedAndUndelivered(t *testing.T) {
	f := newPhotoBot(t)
	ctx := context.Background()
	view := sharedReceipt(t, f)
	for _, person := range []struct {
		id   int64
		name string
	}{{7, "Первый"}, {8, "Ответил"}, {9, "Недоступен"}} {
		var err error
		view, err = f.h.receipts.AddCollaborationParticipant(ctx, view.ReceiptID, 42, view.Revision, person.id, person.name)
		if err != nil {
			t.Fatal(err)
		}
	}
	f.fake.forbidden["9"] = true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/sendMessage") && r.ParseMultipartForm(1<<20) == nil && r.FormValue("chat_id") == "7" {
			inFlight, err := f.h.receipts.Collaboration(r.Context(), view.ReceiptID, 42)
			if err != nil || !inFlight.Participants[1].Notified || inFlight.Participants[1].InvitationDelivery != "" {
				t.Errorf("попытка отправки не должна считаться доставкой: %+v, %v", inFlight, err)
			}
			if _, err := f.h.receipts.SubmitCollaboration(r.Context(), view.ReceiptID, 8, 1, []string{"b"}, nil); err != nil {
				t.Error(err)
			}
		}
		f.fake.ServeHTTP(w, r)
	}))
	defer server.Close()
	client, err := bot.New("123:test", bot.WithServerURL(server.URL), bot.WithSkipGetMe())
	if err != nil {
		t.Fatal(err)
	}
	result, err := f.h.ReceiptInvitationSender(client)(ctx, view.ReceiptID, 42, view.Revision)
	if err != nil || result.Sent != 1 || result.Failed != 1 || !result.ForwardingMessageSent {
		t.Fatalf("итог доставки: %+v, %v", result, err)
	}
	if f.fake.sentTo("8") != 0 {
		t.Fatal("приглашение ушло уже ответившему участнику")
	}
	message := f.fake.find(t, "sendMessage", "42", textReceiptCardNotDelivered)
	if markup := message.form["reply_markup"]; !strings.Contains(markup, "Переслать · Недоступен") || strings.Contains(markup, "Переслать · Ответил") {
		t.Fatalf("неверные кнопки пересылки: %s", markup)
	}
	for _, call := range callsOf(f.fake, "sendMessage") {
		if strings.Contains(call.form["text"], textReceiptPersonalList) {
			t.Fatal("пересылка продублирована отдельным сообщением")
		}
	}
	for i, want := range []string{domain.ReceiptInvitationSent, "", domain.ReceiptInvitationFailed} {
		if got := result.View.Participants[i+1].InvitationDelivery; got != want {
			t.Fatalf("доставка участнику %d: %q, ожидалось %q", i+1, got, want)
		}
	}
	f.fake.reset()
	f.message(1, "/start receipt_"+view.ReceiptID, false)
	card := f.fake.find(t, "sendMessage", "42", textReceiptCardNotDelivered)
	for _, status := range []string{"Первый</a> — " + textReceiptCardWaiting, "Ответил</a> — " + textReceiptCardAnswered, "Недоступен</a> — " + textReceiptCardNotDelivered} {
		if !strings.Contains(card.form["text"], status) {
			t.Fatalf("в карточке после открытия не найдено %q: %s", status, card.form["text"])
		}
	}
	if !strings.Contains(card.form["reply_markup"], "Переслать · Недоступен") || strings.Contains(card.form["reply_markup"], "Переслать · Первый") {
		t.Fatalf("пересылка должна быть только для недоставленных: %s", card.form["reply_markup"])
	}
	sharedCallback(f, 42, collectionCallback(result.View, "resends"))
	reminders := f.fake.find(t, "sendMessage", "42", "Кому напомнить")
	if !strings.Contains(reminders.form["reply_markup"], "Первый") || strings.Contains(reminders.form["reply_markup"], "Недоступен") {
		t.Fatalf("лишние напоминания: %s", reminders.form["reply_markup"])
	}
}

func TestReceiptOffersPersonalSharingOnlyAfterFailedDelivery(t *testing.T) {
	f := newPhotoBot(t)
	ctx := context.Background()
	view := sharedReceipt(t, f)
	const name = "Анна Александровна Константинопольская"
	view, err := f.h.receipts.AddCollaborationContact(ctx, view.ReceiptID, 42, view.Revision, 7, name, "anna_example")
	if err != nil {
		t.Fatal(err)
	}
	view, err = f.h.receipts.AddCollaborationParticipant(ctx, view.ReceiptID, 42, view.Revision, 8, "Имран")
	if err != nil {
		t.Fatal(err)
	}
	view, err = f.h.receipts.AddCollaborationParticipant(ctx, view.ReceiptID, 42, view.Revision, 9, "Володя")
	if err != nil {
		t.Fatal(err)
	}
	sharedCallback(f, 42, collectionCallback(view, "personal:"+strconv.FormatInt(view.Revision, 36)))
	if _, err := f.h.receipts.Collaboration(ctx, view.ReceiptID, 7); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("outdated sharing button opened the draft to invitees: %v", err)
	}
	f.fake.forbidden["7"], f.fake.forbidden["8"] = true, true
	sharedCallback(f, 42, collectionCallback(view, "send"))
	card := f.fake.find(t, "sendMessage", "42", textReceiptCardNotDelivered)
	var markup models.InlineKeyboardMarkup
	if err := json.Unmarshal([]byte(card.form["reply_markup"]), &markup); err != nil {
		t.Fatal(err)
	}
	var rows [][]models.InlineKeyboardButton
	for _, row := range markup.InlineKeyboard {
		if len(row) == 1 && strings.HasPrefix(row[0].Text, "Переслать · ") {
			rows = append(rows, row)
		}
	}
	if !strings.Contains(card.form["text"], name) || len(rows) != 2 ||
		strings.Contains(card.form["text"], textReceiptForwardTap) ||
		strings.Contains(card.form["reply_markup"], "Переслать · Володя") || f.fake.sentTo("7") != 1 || f.fake.sentTo("8") != 1 || f.fake.sentTo("9") != 1 {
		t.Fatalf("personal invitations: %v, %+v", card.form, markup)
	}
	for i, row := range rows {
		if query := receiptForwardQuery(t, row[0]); !strings.HasPrefix(query, receiptInvitePrefix+view.ReceiptID+"_") || !strings.HasSuffix(query, "_"+strconv.Itoa(i+1)) {
			t.Fatalf("wrong receipt or participant: %s", query)
		}
	}
	calls := callsOf(f.fake, "sendMessage")
	for _, call := range calls {
		if strings.Contains(call.form["text"], textReceiptPersonalList) {
			t.Fatal("пересылка продублирована отдельным сообщением")
		}
	}
	if calls[len(calls)-1].form["text"] != card.form["text"] {
		t.Fatal("sharing instructions are buried under later messages")
	}
	guest, err := f.h.receipts.Collaboration(ctx, view.ReceiptID, 7)
	if err != nil || guest.State != domain.ReceiptStateCollecting {
		t.Fatalf("invitee could not open the receipt: %+v, %v", guest, err)
	}
	if _, err := f.h.receipts.Collaboration(ctx, view.ReceiptID, 10); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("uninvited user opened receipt: %v", err)
	}
}

func TestReceiptInvitationFallbackWhenOwnerCardCannotOpen(t *testing.T) {
	f := newPhotoBot(t)
	f.h.WithPanel(nil, "")
	ctx := t.Context()
	view := sharedReceipt(t, f)
	view, err := f.h.receipts.AddCollaborationParticipant(ctx, view.ReceiptID, 42, view.Revision, 7, "Имран")
	if err != nil {
		t.Fatal(err)
	}
	f.fake.forbidden["7"] = true
	result, err := f.h.ReceiptInvitationSender(f.b)(ctx, view.ReceiptID, 42, view.Revision)
	if err != nil || result.Sent != 0 || result.Failed != 1 || !result.ForwardingMessageSent {
		t.Fatalf("запасная пересылка: %+v, %v", result, err)
	}
	f.fake.find(t, "sendMessage", "42", textReceiptPersonalList+"Имран"+textReceiptForwardTap)
}

func TestReceiptDebtShareStaysBoundToChosenContact(t *testing.T) {
	f, view := committedSharedReceipt(t)
	ctx := context.Background()
	f.fake.forbidden["7"] = true
	sharedCallback(f, 42, collectionCallback(view, "debtall"))
	message := f.fake.find(t, "sendMessage", "42", textReceiptPersonalList)
	var markup models.InlineKeyboardMarkup
	if err := json.Unmarshal([]byte(message.form["reply_markup"]), &markup); err != nil {
		t.Fatal(err)
	}
	rows := markup.InlineKeyboard
	if len(rows) != 1 || len(rows[0]) != 1 {
		t.Fatalf("one-to-one forwarding: %+v", markup)
	}
	query := receiptForwardQuery(t, rows[0][0])
	payload, ok := strings.CutPrefix(query, receiptDebtSharePrefix)
	card := f.h.receiptDebtShareCard(ctx, 42, payload)
	if !ok || card == nil || f.h.receiptDebtShareCard(ctx, 42, payload) == nil || f.h.receiptDebtShareCard(ctx, 9, payload) != nil {
		t.Fatal("owner could not reopen the same invitation or a stranger prepared it")
	}
	content := card.InputMessageContent.(*models.InputTextMessageContent)
	if !strings.Contains(content.MessageText, "Твоя доля — ") || !strings.Contains(content.MessageText, view.Input.Date.Format("02.01.2006")) {
		t.Fatalf("ручное приглашение без суммы или даты: %s", content.MessageText)
	}
	prepare := f.h.ReceiptInvitationPreparer(f.b)
	if _, err := prepare(ctx, 9, query, false); !errors.Is(err, domain.ErrReceiptNotFound) || len(callsOf(f.fake, "savePreparedInlineMessage")) != 0 {
		t.Fatalf("чужой подготовил приглашение: %v", err)
	}
	if id, err := prepare(ctx, 42, query, false); err != nil || id != "prepared-invitation" {
		t.Fatalf("подготовка ручного чека: %q, %v", id, err)
	}
	token, _, _ := strings.Cut(payload, ":")
	if id, err := prepare(ctx, 42, query, true); err != nil || id != "" {
		t.Fatalf("запасная ссылка по долгу чека: %q, %v", id, err)
	}
	f.fake.find(t, "sendMessage", "42", f.h.inviteLink(token))
	if _, err := f.h.debts.Claim(ctx, token, 9); err == nil {
		t.Fatal("uninvited person could claim the debt")
	}
	if _, err := f.h.debts.Claim(ctx, token, 7); err != nil {
		t.Fatalf("chosen contact could not claim the debt: %v", err)
	}
	sharedCallback(f, 42, collectionCallback(view, "debtall"))
	if f.fake.sentTo("7") != 1 || f.fake.sentTo("8") != 1 {
		t.Fatal("reopening an invitation or retrying the batch sent duplicate messages")
	}
}

func TestForwardedEqualReceiptShowsTheSelectedShare(t *testing.T) {
	f := newPhotoBot(t)
	ctx := context.Background()
	if err := f.store.UpsertUser(ctx, 42, "Костя"); err != nil {
		t.Fatal(err)
	}
	draft, err := f.h.receipts.Create(ctx, 42, domain.ReceiptInput{Place: "Кафе <Лист>", Total: 500, Currency: "RUB"})
	if err != nil {
		t.Fatal(err)
	}
	view, err := f.h.receipts.StartCollaboration(ctx, draft.ID, 42, draft.Revision, domain.ReceiptModeEqual)
	if err != nil {
		t.Fatal(err)
	}
	for _, person := range []struct {
		id   int64
		name string
	}{{7, "Имран"}, {8, "Анна"}} {
		view, err = f.h.receipts.AddCollaborationParticipant(ctx, draft.ID, 42, view.Revision, person.id, person.name)
		if err != nil {
			t.Fatal(err)
		}
	}
	view, err = f.h.receipts.PublishCollaboration(ctx, draft.ID, 42, view.Revision)
	if err != nil {
		t.Fatal(err)
	}
	invite := receiptInviteFor(view, domain.ReceiptRecipient{Slot: 2, UserID: 8, Name: "Анна", Username: "anna_example"}, domain.LanguageRussian)
	button := (&Handler{botUsername: f.h.botUsername}).receiptPersonalButton(invite, "Анна")
	chat, err := url.Parse(button.URL)
	if err != nil || !strings.Contains(chat.Query().Get("text"), "Твоя доля — 1,66 ₽") || !strings.Contains(chat.Query().Get("text"), invite.start) {
		t.Fatalf("в личном чате нет суммы или ссылки: %s, %v", button.URL, err)
	}
	card := f.h.inviteCard(ctx, 42, invite.start)
	if card == nil || f.h.inviteCard(ctx, 7, invite.start) != nil {
		t.Fatal("пересылку должен подготовить владелец чека")
	}
	content := card.InputMessageContent.(*models.InputTextMessageContent)
	want := "🧾 Чек · " + view.Input.Date.Format("02.01.2006") + " · «Кафе &lt;Лист&gt;»\nОплатил: Костя\n\nТвоя доля — 1,66 ₽. Открой чек и подтверди."
	if content.MessageText != want || card.Description != textCardReceiptSend {
		t.Fatalf("приглашение: %q, подсказка: %q", content.MessageText, card.Description)
	}
	query := receiptForwardQuery(t, f.h.receiptPersonalButton(invite, "Анна"))
	prepare := f.h.ReceiptInvitationPreparer(f.b)
	for _, invalid := range []string{receiptInvitePrefix + view.ReceiptID, query + "broken", debtSharePrefix + "1:1"} {
		if _, err := prepare(ctx, 42, invalid, false); !errors.Is(err, domain.ErrReceiptNotFound) {
			t.Fatalf("некорректное приглашение подготовлено: %v", err)
		}
	}
	if _, err := prepare(ctx, 7, query, false); !errors.Is(err, domain.ErrReceiptNotFound) || len(callsOf(f.fake, "savePreparedInlineMessage")) != 0 {
		t.Fatalf("участник подготовил чужое приглашение: %v", err)
	}
	if id, err := prepare(ctx, 42, query, false); err != nil || id != "prepared-invitation" {
		t.Fatalf("подготовка приглашения: %q, %v", id, err)
	}
	call := f.fake.find(t, "savePreparedInlineMessage", "", "")
	var prepared struct {
		Content     models.InputTextMessageContent `json:"input_message_content"`
		ReplyMarkup models.InlineKeyboardMarkup    `json:"reply_markup"`
	}
	if err := json.Unmarshal([]byte(call.form["result"]), &prepared); err != nil {
		t.Fatal(err)
	}
	keyboard := prepared.ReplyMarkup.InlineKeyboard
	if call.form["user_id"] != "42" || call.form["allow_user_chats"] != "true" || call.form["allow_group_chats"] != "" ||
		prepared.Content.MessageText != want || len(keyboard) != 1 || len(keyboard[0]) != 1 || keyboard[0][0].Text != textCardOpen ||
		!strings.HasSuffix(keyboard[0][0].URL, "?start="+query) || f.fake.sentTo("8") != 0 {
		t.Fatalf("неверное содержимое или назначение карточки: %+v", call.form)
	}
	f.fake.reset()
	if _, err := prepare(ctx, 7, query, true); !errors.Is(err, domain.ErrReceiptNotFound) || len(f.fake.calls) != 0 {
		t.Fatalf("запасной способ доступен чужому аккаунту: %v", err)
	}
	if id, err := prepare(ctx, 42, query, true); err != nil || id != "" || f.fake.sentTo("8") != 0 {
		t.Fatalf("запасная кнопка пересылки: %q, %v", id, err)
	}
	legacy := f.fake.find(t, "sendMessage", "42", "?start="+query)
	if err := json.Unmarshal([]byte(legacy.form["reply_markup"]), &prepared.ReplyMarkup); err != nil {
		t.Fatal(err)
	}
	keyboard = prepared.ReplyMarkup.InlineKeyboard
	if len(keyboard) != 1 || len(keyboard[0]) != 1 {
		t.Fatalf("запасная клавиатура: %+v", keyboard)
	}
	buttonQuery := keyboard[0][0].SwitchInlineQueryChosenChat
	if buttonQuery == nil || buttonQuery.Query != query || !buttonQuery.AllowUserChats || buttonQuery.AllowGroupChats || buttonQuery.AllowBotChats || buttonQuery.AllowChannelChats {
		t.Fatalf("запасная пересылка должна открывать только личные чаты: %+v", buttonQuery)
	}
	for _, user := range []int64{7, 8} {
		f.h.Handle(ctx, f.b, &models.Update{Message: &models.Message{
			ID: 100, From: &models.User{ID: user}, Chat: models.Chat{ID: user, Type: models.ChatTypePrivate}, Text: "/start " + invite.start,
		}})
	}
	f.fake.find(t, "sendMessage", "7", textReceiptForwardAccess)
	f.fake.find(t, "sendMessage", "8", textReceiptEqualParticipantPending)
}

func receiptForwardQuery(t *testing.T, button models.InlineKeyboardButton) string {
	t.Helper()
	if button.WebApp == nil || button.SwitchInlineQueryChosenChat != nil {
		t.Fatalf("нет кнопки открытия диалога: %+v", button)
	}
	app, err := url.Parse(button.WebApp.URL)
	if err != nil || app.RawQuery != "" {
		t.Fatalf("некорректный адрес диалога: %v", err)
	}
	fragment, err := url.ParseQuery(app.Fragment)
	if err != nil || fragment.Get("receipt_invite") == "" {
		t.Fatalf("не найдена ссылка на приглашение: %v", err)
	}
	return fragment.Get("receipt_invite")
}

func TestSharedReceiptContactsRemainBoundToReceiptAcrossHandlerRestart(t *testing.T) {
	f := newPhotoBot(t)
	first, second := sharedReceipt(t, f), sharedReceipt(t, f)
	firstRequest, err := f.h.receipts.ContactRequest(context.Background(), first.ReceiptID, 42)
	if err != nil || firstRequest >= 0 {
		t.Fatalf("contact request=%d err=%v", firstRequest, err)
	}
	secondRequest, err := f.h.receipts.ContactRequest(context.Background(), second.ReceiptID, 42)
	if err != nil || firstRequest == secondRequest {
		t.Fatalf("contact requests collided: %v", err)
	}
	f.h.photoChoices = newPhotoChoiceStore()
	f.h.Handle(context.Background(), f.b, &models.Update{Message: &models.Message{ID: 100, From: &models.User{ID: 42}, Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate}, UsersShared: &models.UsersShared{RequestID: int(firstRequest), Users: []models.SharedUser{{UserID: 7, FirstName: "Самвел"}}}}})
	first, err = f.h.receipts.Collaboration(context.Background(), first.ReceiptID, 42)
	if err != nil || len(first.Participants) != 2 || first.Participants[1].Name != "Самвел" {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	second, err = f.h.receipts.Collaboration(context.Background(), second.ReceiptID, 42)
	if err != nil || len(second.Participants) != 1 {
		t.Fatalf("wrong receipt mutated: %+v %v", second, err)
	}
	if f.fake.sentTo("7") != 0 || f.chat.calls != 0 || f.vision.calls != 0 {
		t.Fatal("selection sent invitations or invoked models")
	}
	f.message(101, "/receipts", false)
	f.fake.find(t, "sendMessage", "42", first.ReceiptID)
	f.fake.find(t, "sendMessage", "42", second.ReceiptID)
	before := f.fake.sentTo("42")
	f.message(102, buttonReceipts, false)
	if f.fake.sentTo("42") != before+1 || f.chat.calls != 0 {
		t.Fatal("receipts button did not list receipts without the model")
	}
}

func TestNewReceiptMovesModesToBottomKeyboard(t *testing.T) {
	f := newPhotoBot(t)
	f.message(1, buttonNewReceipt, false)
	prompt := f.fake.find(t, "sendMessage", "42", textReceiptModePrompt)
	if strings.Contains(prompt.form["reply_markup"], "inline_keyboard") {
		t.Fatalf("modes sent as inline buttons: %s", prompt.form["reply_markup"])
	}
	var keyboard models.ReplyKeyboardMarkup
	if err := json.Unmarshal([]byte(prompt.form["reply_markup"]), &keyboard); err != nil {
		t.Fatal(err)
	}
	if !keyboard.ResizeKeyboard || !keyboard.IsPersistent {
		t.Fatalf("mode keyboard flags = %+v", keyboard)
	}
	want := [][]string{{buttonReceiptModeEqual}, {buttonReceiptModeAmounts}, {buttonReceiptModeItems}, {buttonReceiptManual}, {buttonBack}}
	if len(keyboard.Keyboard) != len(want) {
		t.Fatalf("mode keyboard rows = %+v", keyboard.Keyboard)
	}
	for i, row := range want {
		if len(keyboard.Keyboard[i]) != len(row) {
			t.Fatalf("mode keyboard row %d = %+v", i, keyboard.Keyboard[i])
		}
		for j, label := range row {
			if keyboard.Keyboard[i][j].Text != label {
				t.Fatalf("mode keyboard[%d][%d] = %q, want %q", i, j, keyboard.Keyboard[i][j].Text, label)
			}
		}
	}
	if keyboard.Keyboard[3][0].WebApp == nil || !strings.HasPrefix(keyboard.Keyboard[3][0].WebApp.URL, "https://panel.example/app?receipt=") {
		t.Fatalf("manual mode must open Mini App from the reply keyboard: %+v", keyboard.Keyboard[3][0].WebApp)
	}
	if f.h.peekDebtStep(42) != debtStepReceiptModes {
		t.Fatalf("mode step = %q", f.h.peekDebtStep(42))
	}

	f.fake.reset()
	f.message(2, buttonBack, false)
	menu := f.fake.find(t, "sendMessage", "42", buttonDebts)
	for _, label := range []string{buttonDebtNew, buttonNewReceipt, buttonDebtRepay} {
		if !strings.Contains(menu.form["reply_markup"], label) {
			t.Fatalf("back menu lost %q: %s", label, menu.form["reply_markup"])
		}
	}
	if f.h.peekDebtStep(42) != "" || f.chat.calls != 0 {
		t.Fatalf("back left step %q and %d LLM calls", f.h.peekDebtStep(42), f.chat.calls)
	}
}

func TestDebtItemsModeButtonStartsCollaboration(t *testing.T) {
	f := newPhotoBot(t)
	f.message(1, buttonDebtItems, false)
	f.fake.reset()
	f.message(2, buttonReceiptModeEqual, false)
	views, err := f.h.receipts.ListCollaborations(context.Background(), 42)
	if err != nil || len(views) != 1 || views[0].Mode != domain.ReceiptModeEqual {
		t.Fatalf("collaborations = %+v err %v", views, err)
	}
	if f.h.peekDebtStep(42) != "" || f.chat.calls != 0 {
		t.Fatalf("mode button left step %q and %d LLM calls", f.h.peekDebtStep(42), f.chat.calls)
	}
	card := f.fake.find(t, "sendMessage", "42", "🧾 Чек ·")
	panel := f.fake.find(t, "sendMessage", "42", textReceiptCardPanel)
	for _, want := range []string{buttonReceiptCardRecent, buttonReceiptCardContacts, buttonBack} {
		if !strings.Contains(panel.form["reply_markup"], want) {
			t.Fatalf("в панели после выбора режима нет %s: %s", want, panel.form["reply_markup"])
		}
	}
	if strings.Contains(panel.form["reply_markup"], buttonReceiptSend) {
		t.Fatal("equal receipt allows sending before reviewing shares")
	}
	view, err := f.h.receipts.Collaboration(context.Background(), views[0].ReceiptID, 42)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(card.form["reply_markup"], collectionCallback(view, "recent")) ||
		strings.Contains(card.form["reply_markup"], buttonReceiptSend) || !strings.Contains(card.form["reply_markup"], buttonReceiptCardEdit) {
		t.Fatalf("новый чек должен предложить ввод суммы: %s", card.form["reply_markup"])
	}
	if pick, ok := f.h.pendingReceiptPick(42); !ok || !pick.card || pick.view.ReceiptID != view.ReceiptID {
		t.Fatalf("панель чека не запомнена: %+v %v", pick, ok)
	}
	f.fake.reset()
	f.message(3, buttonBack, false)
	f.fake.find(t, "sendMessage", "42", textMenuRestored)
	if _, ok := f.h.pendingReceiptPick(42); ok {
		t.Fatal("«Назад» из панели не закрыл состояние")
	}
}

func TestDebtSplitModeButtonOpensEqualReceiptEditor(t *testing.T) {
	f := newPhotoBot(t)
	f.message(1, buttonDebtNew, false)
	f.message(2, buttonDebtSplit, false)
	views, err := f.h.receipts.ListCollaborations(context.Background(), 42)
	if err != nil || len(views) != 1 || views[0].Mode != domain.ReceiptModeEqual {
		t.Fatalf("collaborations = %+v err %v", views, err)
	}
	if f.chat.calls != 0 || f.h.peekDebtStep(42) != "" {
		t.Fatalf("split button used the agent or left a step: %d, %q", f.chat.calls, f.h.peekDebtStep(42))
	}
	f.fake.find(t, "sendMessage", "42", "🧾 Чек ·")
	f.fake.find(t, "sendMessage", "42", textReceiptCardPanel)
	if !hasMenuButtonCall(f, buttonReceiptCardEdit) {
		t.Fatal("редактор чека не открыт кнопкой меню")
	}
	if _, ok := f.h.pendingReceiptPick(42); !ok {
		t.Fatal("панель чека не запомнена")
	}
}

func TestReceiptContactsPickerCancellationRestoresMenu(t *testing.T) {
	f := newPhotoBot(t)
	f.h.investments = &invest.Service{}
	view := sharedReceipt(t, f)
	sharedCallback(f, 42, collectionCallback(view, "contacts"))
	picker := f.fake.find(t, "sendMessage", "42", "Выбери людей для чека")
	if f.h.peekDebtStep(42) != receiptContactsStep {
		t.Fatalf("picker keyboard or state missing: %s", picker.form["reply_markup"])
	}
	f.fake.reset()
	f.message(101, "просто текст", false)
	menu := f.fake.find(t, "sendMessage", "42", textMenuRestored)
	if !strings.Contains(menu.form["reply_markup"], buttonBudget) {
		t.Fatalf("menu keyboard missing after cancelled picker: %s", menu.form["reply_markup"])
	}
	if f.chat.calls != 0 || f.h.peekDebtStep(42) != "" {
		t.Fatal("cancelled picker reached LLM or left pending state")
	}
	f.fake.reset()
	f.message(102, "ещё текст", false)
	if f.chat.calls == 0 {
		t.Fatal("message after restored menu was swallowed")
	}
}

func TestReceiptContactsPickerSelectionStillAddsParticipants(t *testing.T) {
	f := newPhotoBot(t)
	view := sharedReceipt(t, f)
	sharedCallback(f, 42, collectionCallback(view, "contacts"))
	picker := f.fake.find(t, "sendMessage", "42", "Выбери людей для чека")
	var keyboard models.ReplyKeyboardMarkup
	if err := json.Unmarshal([]byte(picker.form["reply_markup"]), &keyboard); err != nil {
		t.Fatal(err)
	}
	requestID := keyboard.Keyboard[0][0].RequestUsers.RequestID
	f.fake.reset()
	f.h.Handle(context.Background(), f.b, &models.Update{Message: &models.Message{
		ID: 101, From: &models.User{ID: 42}, Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate},
		UsersShared: &models.UsersShared{RequestID: int(requestID), Users: []models.SharedUser{{UserID: 7, FirstName: "Самвел"}}},
	}})
	updated, err := f.h.receipts.Collaboration(context.Background(), view.ReceiptID, 42)
	if err != nil || len(updated.Participants) != 2 || updated.Participants[1].Name != "Самвел" {
		t.Fatalf("selection broken: participants=%+v err=%v", updated.Participants, err)
	}
	if f.h.peekDebtStep(42) != "" {
		t.Fatal("selection left picker state")
	}
	f.fake.find(t, "sendMessage", "42", "Участники добавлены")
	card := f.fake.find(t, "sendMessage", "42", textReceiptCardSetup)
	if !strings.Contains(card.form["text"], "Самвел</a> — "+textReceiptCardNotSent) || !strings.Contains(card.form["reply_markup"], collectionCallback(updated, "send")) || f.fake.sentTo("7") != 0 {
		t.Fatalf("после выбора контакта должна появиться сводка без отправки: %+v", card.form)
	}
}

func TestReceiptContactsPickerCommandClearsWait(t *testing.T) {
	f := newPhotoBot(t)
	f.h.investments = &invest.Service{}
	view := sharedReceipt(t, f)
	sharedCallback(f, 42, collectionCallback(view, "contacts"))
	f.fake.reset()
	f.message(103, buttonReceipts, false)
	f.fake.find(t, "sendMessage", "42", textReceiptListOpen)
	if f.h.peekDebtStep(42) != "" {
		t.Fatal("command did not clear picker state")
	}
	f.fake.reset()
	f.message(104, "после команды", false)
	f.fake.mu.Lock()
	defer f.fake.mu.Unlock()
	for _, call := range f.fake.calls {
		if strings.Contains(call.form["text"], textMenuRestored) {
			t.Fatalf("menu restored twice after command: %+v", call)
		}
	}
	if _, ok := f.h.pendingInvite(42); ok {
		t.Fatal("picker consumed invite step")
	}
}

func TestReceiptSendBeforeAddingPeopleKeepsActions(t *testing.T) {
	f := newPhotoBot(t)
	f.message(1, buttonNewReceipt, false)
	f.message(2, buttonReceiptModeItems, false)
	views, err := f.h.receipts.ListCollaborations(context.Background(), 42)
	if err != nil || len(views) != 1 {
		t.Fatalf("чек не открыт: %+v, %v", views, err)
	}
	f.fake.reset()
	sharedCallback(f, 42, collectionCallback(views[0], "send"))
	f.fake.find(t, "answerCallbackQuery", "", "добавь хотя бы одного участника")
	if pick, ok := f.h.pendingReceiptPick(42); !ok || !pick.card {
		t.Fatal("ошибка закрыла панель чека")
	}
}

func TestSharedReceiptInvitationsRequirePublishAndAreNotSentTwice(t *testing.T) {
	f := newPhotoBot(t)
	view := sharedReceipt(t, f)
	view, err := f.h.receipts.AddCollaborationParticipant(context.Background(), view.ReceiptID, 42, view.Revision, 7, "Самвел")
	if err != nil {
		t.Fatal(err)
	}
	sharedCallback(f, 8, collectionCallback(view, "send"))
	if f.fake.sentTo("7") != 0 {
		t.Fatal("outsider sent invitations")
	}
	sharedCallback(f, 42, collectionCallback(view, "send"))
	sharedCallback(f, 42, collectionCallback(view, "send"))
	if f.fake.sentTo("7") != 1 || f.fake.sentTo("9") != 0 {
		t.Fatalf("invitation count=%d", f.fake.sentTo("7"))
	}
	if f.chat.calls != 0 || f.vision.calls != 0 {
		t.Fatal("invitation invoked LLM")
	}
	debts, err := f.store.ListDebts(context.Background(), domain.DebtFilter{UserID: 42, IncludeClosed: true})
	if err != nil || len(debts) != 0 {
		t.Fatalf("invitation created financial writes: %+v %v", debts, err)
	}
	f.fake.reset()
	for _, user := range []int64{7, 8} {
		f.h.Handle(context.Background(), f.b, &models.Update{Message: &models.Message{ID: 200, From: &models.User{ID: user, FirstName: "Получатель"}, Chat: models.Chat{ID: user, Type: models.ChatTypePrivate}, Text: "/start receipt_" + view.ReceiptID}})
	}
	card := f.fake.find(t, "sendMessage", "7", "?receipt="+view.ReceiptID)
	var items models.InlineKeyboardMarkup
	if err := json.Unmarshal([]byte(card.form["reply_markup"]), &items); err != nil {
		t.Fatal(err)
	}
	if len(items.InlineKeyboard) != 1 || len(items.InlineKeyboard[0]) != 1 || items.InlineKeyboard[0][0].Style != "primary" {
		t.Fatalf("нужен акцент на кнопке выбора своей доли: %s", card.form["reply_markup"])
	}
	f.fake.mu.Lock()
	defer f.fake.mu.Unlock()
	for _, call := range f.fake.calls {
		if call.method == "sendMessage" && call.form["chat_id"] == "8" && strings.Contains(call.form["reply_markup"], "receipt=") {
			t.Fatal("outsider received a Mini App button for the shared receipt")
		}
	}
}

func TestReceiptsButtonOpensMiniAppAndKeepsOldCallback(t *testing.T) {
	f := newPhotoBot(t)
	f.message(1, buttonReceipts, false)
	f.fake.find(t, "sendMessage", "42", textReceiptListEmpty)
	f.fake.find(t, "sendMessage", "42", "web_app")
	f.fake.find(t, "sendMessage", "42", "?receipt=new")
	sharedCallback(f, 42, receiptNewCallback)
	f.fake.find(t, "sendMessage", "42", "Распределю сам")
	if f.chat.calls != 0 || f.vision.calls != 0 {
		t.Fatal("manual receipt invoked models")
	}
}

func TestSharedReceiptCallbackLengthsFitTelegram(t *testing.T) {
	id := strings.Repeat("a", 32)
	for _, action := range []string{"mode:amounts:" + strconv.FormatInt(math.MaxInt64, 36), "add:" + strconv.FormatInt(math.MaxInt64, 10), "resend:9", "contacts", "send"} {
		data := receiptCallback(id, action)
		if len(data) > 64 {
			t.Fatalf("callback exceeds Telegram limit: %s", data)
		}
	}
}

func committedSharedReceipt(t *testing.T) (*photoBot, domain.ReceiptCollaborationView) {
	t.Helper()
	f := newPhotoBot(t)
	ctx := context.Background()
	for _, user := range []int64{42, 7, 8} {
		if err := f.store.UpsertUser(ctx, user, "Самвел"); err != nil {
			t.Fatal(err)
		}
	}
	f.h.debts.WithNotifier(NewNotifier(f.b, f.h.logger))
	view := sharedReceipt(t, f)
	for _, user := range []int64{7, 8} {
		var err error
		view, err = f.h.receipts.AddCollaborationParticipant(ctx, view.ReceiptID, 42, view.Revision, user, "Самвел")
		if err != nil {
			t.Fatal(err)
		}
	}
	view, err := f.h.receipts.PublishCollaboration(ctx, view.ReceiptID, 42, view.Revision)
	if err != nil {
		t.Fatal(err)
	}
	for _, selection := range []struct {
		user  int64
		items []string
	}{{42, []string{"a"}}, {7, []string{"b"}}, {8, []string{"b"}}} {
		member, err := f.h.receipts.Collaboration(ctx, view.ReceiptID, selection.user)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.h.receipts.SubmitCollaboration(ctx, view.ReceiptID, selection.user, member.SelfVersion, selection.items, nil); err != nil {
			t.Fatal(err)
		}
	}
	view, err = f.h.receipts.Collaboration(ctx, view.ReceiptID, 42)
	if err != nil {
		t.Fatal(err)
	}
	view, err = f.h.receipts.FinishCollaboration(ctx, view.ReceiptID, 42, view.Revision)
	if err != nil {
		t.Fatal(err)
	}
	result, err := f.h.receipts.Commit(ctx, view.ReceiptID, 42, view.Revision)
	if err != nil || len(result.Debts) != 2 {
		t.Fatalf("commit result=%+v err=%v", result, err)
	}
	return f, view
}

func TestSharedReceiptFinalDebtsUseBoundRecipientsWithoutChoosingAgain(t *testing.T) {
	f, view := committedSharedReceipt(t)
	f.message(500, "/start receipt_"+view.ReceiptID, false)
	card := f.fake.find(t, "sendMessage", "42", "Получатели уже выбраны")
	var keyboard models.InlineKeyboardMarkup
	if err := json.Unmarshal([]byte(card.form["reply_markup"]), &keyboard); err != nil {
		t.Fatal(err)
	}
	rows := keyboard.InlineKeyboard
	if len(rows) != 3 || rows[0][0].CallbackData != collectionCallback(view, "debtall") || len(rows[1]) != 2 || rows[1][1].URL != "tg://user?id=7" || rows[2][1].URL != "tg://user?id=8" {
		t.Fatalf("same-name profiles do not match recipients: %+v", keyboard)
	}
	if f.fake.sentTo("7") != 0 || f.fake.sentTo("8") != 0 {
		t.Fatal("opening final receipt sent debts automatically")
	}
	sharedCallback(f, 9, collectionCallback(view, "debt:1"))
	sharedCallback(f, 42, collectionCallback(view, "debt:1"))
	sharedCallback(f, 42, collectionCallback(view, "debt:1"))
	if f.fake.sentTo("7") != 1 || f.fake.sentTo("8") != 0 {
		t.Fatalf("wrong recipient or duplicate delivery: seven=%d eight=%d", f.fake.sentTo("7"), f.fake.sentTo("8"))
	}
	sharedCallback(f, 42, collectionCallback(view, "debt:2"))
	if f.fake.sentTo("8") != 1 {
		t.Fatal("same-name participant lost their bound debt")
	}
	if _, pending := f.h.pendingInvite(42); pending || f.chat.calls != 0 || f.vision.calls != 0 {
		t.Fatal("shared final debt entered recipient picker or LLM")
	}
}

func TestSharedReceiptSendsAllDebtsWithOneButtonOnlyOnce(t *testing.T) {
	f, view := committedSharedReceipt(t)
	sharedCallback(f, 9, collectionCallback(view, "debtall"))
	if f.fake.sentTo("7") != 0 || f.fake.sentTo("8") != 0 {
		t.Fatal("stranger sent receipt debts")
	}
	sharedCallback(f, 42, collectionCallback(view, "debt:1"))
	sharedCallback(f, 42, collectionCallback(view, "debtall"))
	sharedCallback(f, 42, collectionCallback(view, "debtall"))
	if f.fake.sentTo("7") != 1 || f.fake.sentTo("8") != 1 {
		t.Fatalf("each recipient must get exactly one invitation: seven=%d eight=%d", f.fake.sentTo("7"), f.fake.sentTo("8"))
	}
	f.fake.find(t, "sendMessage", "42", "Запросы уже подготовлены: Самвел")
	if f.chat.calls != 0 || f.vision.calls != 0 {
		t.Fatal("sending receipt debts called the model")
	}
}

func TestEqualReceiptSendsFromSummaryAndRequiresParticipantConsent(t *testing.T) {
	f := newPhotoBot(t)
	ctx := context.Background()
	for user, name := range map[int64]string{42: "Костя", 7: "Самвел", 8: "Володя"} {
		if err := f.store.UpsertUser(ctx, user, name); err != nil {
			t.Fatal(err)
		}
	}
	f.h.receipts.WithShareDebts(f.h.debts)
	draft, err := f.h.receipts.Create(ctx, 42, domain.ReceiptInput{Currency: "RUB", Total: 4000, Items: []domain.ReceiptItem{{ID: "a", Name: "Такси", Amount: 3000}}, Participants: []string{"Я"}, NeedsReview: true})
	if err != nil {
		t.Fatal(err)
	}
	view, err := f.h.receipts.StartCollaboration(ctx, draft.ID, 42, draft.Revision, "equal")
	if err != nil {
		t.Fatal(err)
	}
	for user, name := range map[int64]string{7: "Самвел", 8: "Володя"} {
		if view, err = f.h.receipts.AddCollaborationParticipant(ctx, view.ReceiptID, 42, view.Revision, user, name); err != nil {
			t.Fatal(err)
		}
	}
	sharedCallback(f, 7, collectionCallback(view, "send"))
	sharedCallback(f, 42, collectionCallback(view, "eqok:"+strconv.FormatInt(view.Revision, 36)))
	sharedCallback(f, 42, collectionCallback(view, "send"))
	if f.fake.sentTo("7") != 0 || f.fake.sentTo("8") != 0 {
		t.Fatal("sending accepted a receipt with inconsistent amounts")
	}
	if saved, err := f.h.receipts.Get(ctx, view.ReceiptID, 42); err != nil || saved.Status != "draft" {
		t.Fatalf("foreign or stale action saved receipt: %+v, err = %v", saved, err)
	}
	in := view.Input
	in.Total = 3000
	reviewed, err := f.h.receipts.Update(ctx, view.ReceiptID, 42, view.Revision, in)
	if err != nil {
		t.Fatal(err)
	}
	f.fake.reset()
	sharedCallback(f, 42, collectionCallback(view, "eq:"+strconv.FormatInt(view.Revision, 36)))
	view.Revision = reviewed.Revision
	preview := f.fake.find(t, "sendMessage", "42", textReceiptCardSetup)
	for _, want := range []string{"Ты · 10 ₽ — плательщик", "Самвел</a> · 10 ₽", "Володя</a> · 10 ₽", textReceiptCardNotSent} {
		if !strings.Contains(preview.form["text"], want) {
			t.Fatalf("equal card lacks %q: %s", want, preview.form["text"])
		}
	}
	if strings.Contains(preview.form["text"], textReceiptCardWaiting) || !strings.Contains(preview.form["reply_markup"], collectionCallback(view, "send")) {
		t.Fatalf("equal card has wrong status or action: %+v", preview.form)
	}
	send := collectionCallback(view, "send")
	sharedCallback(f, 42, send)
	sharedCallback(f, 42, send)
	if f.fake.sentTo("7") != 1 || f.fake.sentTo("8") != 1 {
		t.Fatalf("participant invitations: seven=%d eight=%d", f.fake.sentTo("7"), f.fake.sentTo("8"))
	}
	invitation := f.fake.find(t, "sendMessage", "7", "Твоя доля — ")
	var keyboard models.InlineKeyboardMarkup
	if err := json.Unmarshal([]byte(invitation.form["reply_markup"]), &keyboard); err != nil {
		t.Fatal(err)
	}
	rows := keyboard.InlineKeyboard
	if len(rows) != 3 || len(rows[0]) != 1 || len(rows[1]) != 1 || len(rows[2]) != 1 ||
		rows[0][0].Text != buttonReceiptEqualAccept || rows[0][0].Style != "success" ||
		rows[1][0].Text != buttonReceiptEqualDecline || rows[1][0].Style != "danger" ||
		rows[2][0].Text != textReceiptInviteOpen || rows[2][0].Style != "" {
		t.Fatalf("приглашение должно выделять подтверждение доли и отказ: %s", invitation.form["reply_markup"])
	}
	if debts := f.h.debts; debts == nil {
		t.Fatal("debt service missing")
	}
	saved, err := f.h.receipts.Get(ctx, view.ReceiptID, 42)
	if err != nil || saved.Status != "draft" || saved.Result != nil || saved.Input.NeedsReview {
		t.Fatalf("receipt committed before participant consent: %+v, err = %v", saved, err)
	}
	if items, err := f.store.ListDebts(ctx, domain.DebtFilter{UserID: 7}); err != nil || len(items) != 0 {
		t.Fatalf("debt recorded before consent: %+v, err = %v", items, err)
	}
	sharedCallback(f, 7, collectionCallback(view, "eqyes"))
	sharedCallback(f, 8, collectionCallback(view, "eqno"))
	f.fake.find(t, "sendMessage", "7", textReceiptTrackOwnExpenses)
	saved, err = f.h.receipts.Get(ctx, view.ReceiptID, 42)
	if err != nil || saved.Status != "committed" || saved.Result == nil || len(saved.Result.Debts) != 1 || saved.Result.Expense == nil || saved.Result.Expense.Amount != 2000 {
		t.Fatalf("saved = %+v, err = %v", saved, err)
	}
	if items, err := f.store.ListDebts(ctx, domain.DebtFilter{UserID: 7}); err != nil || len(items) != 1 || items[0].Amount != 1000 {
		t.Fatalf("confirmed participant debt = %+v, err = %v", items, err)
	}
	if items, err := f.store.ListDebts(ctx, domain.DebtFilter{UserID: 8}); err != nil || len(items) != 0 {
		t.Fatalf("declined participant got a debt: %+v, err = %v", items, err)
	}
	f.fake.find(t, "sendMessage", "42", "отказался(ась)")
	if f.chat.calls != 0 || f.vision.calls != 0 {
		t.Fatal("equal split called the model")
	}
}

func TestSharedReceiptCardLinksNamesAndHasNoExtraButtons(t *testing.T) {
	f := newPhotoBot(t)
	f.h.WithPanel(auth.New(nil, nil), "https://panel.example")
	view := sharedReceipt(t, f)
	view, err := f.h.receipts.AddCollaborationParticipant(context.Background(), view.ReceiptID, 42, view.Revision, 7, "Самвел <3")
	if err != nil {
		t.Fatal(err)
	}
	sharedCallback(f, 42, collectionCallback(view, "send"))
	f.fake.reset()
	sharedCallback(f, 42, collectionCallback(view, "open"))
	card := f.fake.find(t, "sendMessage", "42", `<a href="tg://user?id=7">Самвел &lt;3</a> — ждём ответа`)
	if card.form["parse_mode"] != "HTML" {
		t.Fatalf("card is not HTML: %+v", card.form)
	}
	for _, unwanted := range []string{"Профиль", "Обновить ответы", "Отправить приглашения"} {
		if strings.Contains(card.form["reply_markup"], unwanted) {
			t.Fatalf("card still has %q: %s", unwanted, card.form["reply_markup"])
		}
	}
	if !strings.Contains(card.form["reply_markup"], "Напомнить участнику") {
		t.Fatalf("reminder button lost: %s", card.form["reply_markup"])
	}
}

func TestReminderListsOnlyWaitingAndConfirmsDelivery(t *testing.T) {
	f := newPhotoBot(t)
	f.h.WithPanel(auth.New(nil, nil), "https://panel.example")
	ctx := context.Background()
	view := sharedReceipt(t, f)
	var err error
	for _, person := range []struct {
		id   int64
		name string
	}{{7, "Самвел"}, {8, "Роман"}} {
		if view, err = f.h.receipts.AddCollaborationParticipant(ctx, view.ReceiptID, 42, view.Revision, person.id, person.name); err != nil {
			t.Fatal(err)
		}
	}
	sharedCallback(f, 42, collectionCallback(view, "send"))
	member, err := f.h.receipts.Collaboration(ctx, view.ReceiptID, 7)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.h.receipts.SubmitCollaboration(ctx, view.ReceiptID, 7, member.SelfVersion, []string{"a"}, nil); err != nil {
		t.Fatal(err)
	}
	if view, err = f.h.receipts.Collaboration(ctx, view.ReceiptID, 42); err != nil {
		t.Fatal(err)
	}
	f.fake.reset()
	sharedCallback(f, 42, collectionCallback(view, "resends"))
	list := f.fake.find(t, "sendMessage", "42", "Кому напомнить")
	if strings.Contains(list.form["reply_markup"], "Самвел") || !strings.Contains(list.form["reply_markup"], "Роман") {
		t.Fatalf("reminder list = %s", list.form["reply_markup"])
	}
	before := f.fake.sentTo("8")
	sharedCallback(f, 42, collectionCallback(view, "resend:2"))
	if f.fake.sentTo("8") != before+1 {
		t.Fatal("reminder was not delivered")
	}
	f.fake.find(t, "sendMessage", "8", "🔔 Ждём твоего ответа по чеку")
	f.fake.find(t, "answerCallbackQuery", "", "Напоминание отправлено: Роман")
	f.fake.find(t, "editMessageText", "42", "отправлено: Роман")
}

func TestDebtsScreenLeadsToReceiptsAndOldButtonsStillWork(t *testing.T) {
	f := newPhotoBot(t)
	f.h.WithPanel(auth.New(nil, nil), "https://panel.example")
	view := sharedReceipt(t, f)
	view, err := f.h.receipts.AddCollaborationParticipant(context.Background(), view.ReceiptID, 42, view.Revision, 7, "Самвел")
	if err != nil {
		t.Fatal(err)
	}
	sharedCallback(f, 42, collectionCallback(view, "send"))
	for _, button := range []string{buttonDebts, buttonDebtsOld} {
		f.fake.reset()
		f.message(42, button, false)
		screen := f.fake.find(t, "sendMessage", "42", "Долгов пока нет")
		var keyboard models.InlineKeyboardMarkup
		if err := json.Unmarshal([]byte(screen.form["reply_markup"]), &keyboard); err != nil {
			t.Fatal(err)
		}
		first := keyboard.InlineKeyboard[0][0]
		if first.Text != "🧾 Открыть чеки · незавершённых: 1" || first.Style != "" || first.CallbackData != receiptListCallback {
			t.Fatalf("%q screen has no receipts button: %s", button, screen.form["reply_markup"])
		}
	}
	f.fake.reset()
	sharedCallback(f, 42, receiptListCallback)
	f.fake.find(t, "sendMessage", "42", textReceiptListOpen)
	f.fake.reset()
	f.message(42, buttonReceipts, false)
	f.fake.find(t, "sendMessage", "42", textReceiptListOpen)
}

func TestReceiptInvitationButtonOpensReceipt(t *testing.T) {
	tests := []struct {
		name    string
		panel   string
		wantApp string
		wantURL string
	}{
		{name: "панель в Telegram открывается сразу", panel: "https://panel.example", wantApp: "https://panel.example/app?receipt="},
		{name: "без https остаётся ссылка на бота", panel: "http://panel.local", wantURL: "https://t.me/family_bot?start=receipt_"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newPhotoBot(t)
			f.h.WithPanel(auth.New(nil, nil), tt.panel)
			view := sharedReceipt(t, f)
			view, err := f.h.receipts.AddCollaborationParticipant(context.Background(), view.ReceiptID, 42, view.Revision, 7, "Самвел")
			if err != nil {
				t.Fatal(err)
			}
			sharedCallback(f, 42, collectionCallback(view, "send"))
			invitation := f.fake.find(t, "sendMessage", "7", "Тебя пригласили")
			wantText := "🧾 Чек · 30 ₽ · " + view.Input.Date.Format("02.01.2006")
			if text := invitation.form["text"]; !strings.Contains(text, wantText) || strings.Contains(text, "№") {
				t.Fatalf("текст приглашения %q, нужна дата и сумма %q", text, wantText)
			}
			var keyboard models.InlineKeyboardMarkup
			if err := json.Unmarshal([]byte(invitation.form["reply_markup"]), &keyboard); err != nil {
				t.Fatal(err)
			}
			if len(keyboard.InlineKeyboard) != 1 || len(keyboard.InlineKeyboard[0]) != 1 || keyboard.InlineKeyboard[0][0].Style != "primary" {
				t.Fatalf("нужен акцент на открытии чека: %s", invitation.form["reply_markup"])
			}
			button := keyboard.InlineKeyboard[0][0]
			app := ""
			if button.WebApp != nil {
				app = button.WebApp.URL
			}
			wantApp, wantURL := tt.wantApp, tt.wantURL
			if wantApp != "" {
				wantApp += view.ReceiptID
			}
			if wantURL != "" {
				wantURL += view.ReceiptID
			}
			if app != wantApp || button.URL != wantURL {
				t.Fatalf("кнопка приглашения: web_app=%q url=%q, нужно web_app=%q url=%q", app, button.URL, wantApp, wantURL)
			}
		})
	}
}

func TestMiniAppInvitationsRequireCurrentOwnerAndSendOnce(t *testing.T) {
	f := newPhotoBot(t)
	ctx := context.Background()
	view := sharedReceipt(t, f)
	view, err := f.h.receipts.AddCollaborationParticipant(ctx, view.ReceiptID, 42, view.Revision, 7, "Самвел")
	if err != nil || view.PendingInvites != 1 {
		t.Fatalf("pending invites=%d, err=%v", view.PendingInvites, err)
	}
	send := f.h.ReceiptInvitationSender(f.b)
	if _, err := send(ctx, view.ReceiptID, 7, view.Revision); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("participant sent invitations: %v", err)
	}
	result, err := send(ctx, view.ReceiptID, 42, view.Revision)
	if err != nil || result.Sent != 1 || result.Failed != 0 || result.ForwardingMessageSent || result.View.PendingInvites != 0 || result.View.State != domain.ReceiptStateCollecting {
		t.Fatalf("send result=%+v err=%v", result, err)
	}
	if _, err := send(ctx, view.ReceiptID, 42, view.Revision); !errors.Is(err, domain.ErrReceiptStale) {
		t.Fatalf("first request revision remained valid: %v", err)
	}
	if repeated, err := send(ctx, view.ReceiptID, 42, result.View.Revision); err != nil || repeated.Sent != 0 || repeated.Failed != 0 || repeated.ForwardingMessageSent || f.fake.sentTo("7") != 1 {
		t.Fatalf("repeated request result=%+v err=%v", repeated, err)
	}
}

func TestUpdateReceiptMessageEditsExistingCard(t *testing.T) {
	f := newPhotoBot(t)
	id, err := updateReceiptMessage(context.Background(), f.b, 42, 0, "Первый вариант", "", nil)
	if err != nil || id <= 0 {
		t.Fatalf("create card: id=%d err=%v", id, err)
	}
	next, err := updateReceiptMessage(context.Background(), f.b, 42, id, "Новый вариант", "", nil)
	if err != nil || next != id || f.fake.sentTo("42") != 1 {
		t.Fatalf("card duplicated: ids=%d/%d err=%v", id, next, err)
	}
	f.fake.find(t, "editMessageText", "42", "Новый вариант")
}

func TestSharedReceiptDebtsPromptPaymentDetailsOnce(t *testing.T) {
	f, view := committedSharedReceipt(t)
	ctx := context.Background()

	f.fake.reset()
	f.h.sendAllSharedReceiptDebts(ctx, f.b, 42, view.ReceiptID)
	f.fake.find(t, "sendMessage", "42", textPaymentPrompt)

	f.fake.reset()
	f.h.askPaymentDetailsForUser(ctx, f.b, 42, domain.LanguageRussian)
	for _, call := range f.fake.calls {
		if strings.Contains(call.form["text"], textPaymentPrompt) {
			t.Fatal("payment details prompt sent twice after receipt debt delivery")
		}
	}
}

func TestMiniAppManualReceiptSendsPersonalRequestsOnlyOnce(t *testing.T) {
	f := newPhotoBot(t)
	f.h.debts.WithNotifier(NewNotifier(f.b, f.h.logger))
	f.h.receipts.WithShareDebts(f.h.debts)
	ctx := context.Background()
	draft, err := f.h.receipts.Create(ctx, 42, domain.ReceiptInput{Total: 3000})
	if err != nil {
		t.Fatal(err)
	}
	view, err := f.h.receipts.StartCollaboration(ctx, draft.ID, 42, draft.Revision, domain.ReceiptModeManual)
	if err != nil {
		t.Fatal(err)
	}
	view, err = f.h.receipts.AddCollaborationContacts(ctx, draft.ID, 42, view.Revision, []receipt.Contact{{UserID: 7, Name: "Анна"}, {UserID: 8, Name: "Борис"}})
	if err != nil {
		t.Fatal(err)
	}
	input := view.Input
	input.Shares = []domain.Money{1000, 1000, 1000}
	draft, err = f.h.receipts.Update(ctx, draft.ID, 42, view.Revision, input)
	if err != nil {
		t.Fatal(err)
	}
	first, err := f.h.receipts.Commit(ctx, draft.ID, 42, draft.Revision)
	if err != nil || len(first.Debts) != 2 {
		t.Fatalf("commit: %+v, %v", first, err)
	}
	replayed, err := f.h.receipts.Commit(ctx, draft.ID, 42, draft.Revision)
	if err != nil || len(replayed.Debts) != 2 || replayed.Debts[0].ID != first.Debts[0].ID {
		t.Fatalf("commit replay: %+v, %v", replayed, err)
	}
	view, err = f.h.receipts.Collaboration(ctx, draft.ID, 42)
	if err != nil {
		t.Fatal(err)
	}
	f.fake.forbidden["8"] = true
	send := f.h.ReceiptInvitationSender(f.b)
	outcome, err := send(ctx, draft.ID, 42, view.Revision)
	if err != nil || outcome.Sent != 1 || outcome.Failed != 1 || !outcome.ForwardingMessageSent ||
		outcome.View.Participants[1].InvitationDelivery != "sent" || outcome.View.Participants[2].InvitationDelivery != "failed" {
		t.Fatalf("delivery: %+v, %v", outcome, err)
	}
	again, err := send(ctx, draft.ID, 42, outcome.View.Revision)
	if err != nil || again.Sent != 0 || again.Failed != 0 || f.fake.sentTo("7") != 1 {
		t.Fatalf("delivery replay: %+v, %v", again, err)
	}
}

func TestEqualReceiptSpeaksEachParticipantsLanguage(t *testing.T) {
	f := newPhotoBot(t)
	ctx := context.Background()
	f.h.service.WithLanguage(f.store)
	for user, name := range map[int64]string{42: "Костя", 7: "Sam"} {
		if err := f.store.UpsertUser(ctx, user, name); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.store.SetLanguage(ctx, 7, domain.LanguageEnglish); err != nil {
		t.Fatal(err)
	}
	f.h.receipts.WithShareDebts(f.h.debts)
	draft, err := f.h.receipts.Create(ctx, 42, domain.ReceiptInput{Currency: "RUB", Total: 2000, Items: []domain.ReceiptItem{{ID: "a", Name: "Такси", Amount: 2000}}, Participants: []string{"Я"}})
	if err != nil {
		t.Fatal(err)
	}
	view, err := f.h.receipts.StartCollaboration(ctx, draft.ID, 42, draft.Revision, "equal")
	if err != nil {
		t.Fatal(err)
	}
	if view, err = f.h.receipts.AddCollaborationParticipant(ctx, view.ReceiptID, 42, view.Revision, 7, "Sam"); err != nil {
		t.Fatal(err)
	}
	sharedCallback(f, 42, collectionCallback(view, "send"))
	invitation := f.fake.find(t, "sendMessage", "7", "Your share is ")
	for _, want := range []string{buttonReceiptEqualAcceptEN, buttonReceiptEqualDeclineEN, textReceiptInviteOpenEN} {
		if !strings.Contains(invitation.form["reply_markup"], want) {
			t.Fatalf("invitation lacks %q: %s", want, invitation.form["reply_markup"])
		}
	}
	sharedCallback(f, 7, collectionCallback(view, "eqyes"))
	f.fake.find(t, "sendMessage", "7", "You confirmed a share of")
	f.fake.find(t, "sendMessage", "42", "Sam подтвердил(а) долю")
}
