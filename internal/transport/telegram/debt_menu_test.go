package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/assistant"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot/models"
)

type recordingLLM struct {
	last string
}

func (r *recordingLLM) Chat(_ context.Context, messages []llm.Message, _ []llm.Tool) (llm.Message, error) {
	for _, message := range messages {
		if message.Role == "user" {
			r.last = message.Content
		}
	}
	return llm.Message{Role: "assistant", Content: "Понял."}, nil
}

func TestDebtMenuNavigatesAndTellsAgentKind(t *testing.T) {
	d := newDebtBot(t)
	client := &recordingLLM{}
	runner := assistant.New(client, budget.New(d.store, time.UTC), time.UTC).WithDebts(d.debts)
	d.handler = New(runner, budget.New(d.store, time.UTC), slog.New(slog.NewTextHandler(io.Discard, nil))).WithDebts(d.debts)

	d.message(1, buttonDebts, nil)
	menu := d.fake.find(t, "sendMessage", "1", buttonDebts)
	if menu.form["text"] != buttonDebts {
		t.Fatalf("текст над нижней клавиатурой = %q", menu.form["text"])
	}
	summary := d.fake.find(t, "sendMessage", "1", textDebtsHintBody)
	if !strings.HasSuffix(summary.form["text"], textDebtsHint) || !strings.Contains(summary.form["reply_markup"], buttonPaymentSet) {
		t.Fatalf("сводка долгов = %+v", summary.form)
	}
	var keyboard models.ReplyKeyboardMarkup
	if err := json.Unmarshal([]byte(menu.form["reply_markup"]), &keyboard); err != nil {
		t.Fatal(err)
	}
	want := [2][2]string{{buttonDebtNew, buttonNewReceipt}, {buttonBack, buttonDebtRepay}}
	if len(keyboard.Keyboard) != len(want) {
		t.Fatalf("меню долгов = %+v", keyboard.Keyboard)
	}
	for i, row := range keyboard.Keyboard {
		if len(row) != len(want[i]) || [2]string{row[0].Text, row[1].Text} != want[i] {
			t.Fatalf("ряд %d меню долгов = %+v, ожидалось %v", i, row, want[i])
		}
	}

	steps := []struct {
		text, want string
	}{
		{buttonDebtNew, buttonDebtOwe},
		{buttonDebtOwed, "Напиши, кто и сколько"},
		{buttonBack, buttonDebtOwe},
		{buttonBack, buttonDebtRepay},
		{buttonDebtRepay, buttonDebtRepaidMe},
		{buttonDebtRepaidI, textDebtRepaidINone},
		{buttonBack, buttonDebtRepay},
		{buttonBack, textBack},
		{"💸 Отметить возврат", buttonDebtRepaidI},
		{"➕ Новый долг", buttonDebtOwe},
	}
	for _, step := range steps {
		d.fake.reset()
		d.message(1, step.text, nil)
		d.fake.find(t, "sendMessage", "1", step.want)
	}

	d.message(1, buttonDebtNew, nil)
	d.message(1, buttonDebtOwed, nil)
	d.message(1, "Иван 6000", nil)
	if !strings.HasSuffix(client.last, debtStepPrefixes[debtStepOwed]+"Иван 6000") {
		t.Fatalf("agent got %q", client.last)
	}
	d.message(1, "кофе 300", nil)
	if strings.Contains(client.last, debtStepPrefixes[debtStepOwed]+"кофе") {
		t.Fatalf("prefix stuck: %q", client.last)
	}
}

func TestRepaymentButtonsListOnlyOwnDebts(t *testing.T) {
	d := newDebtBot(t)
	d.handler = New(nil, budget.New(d.store, time.UTC), slog.New(slog.NewTextHandler(io.Discard, nil))).WithDebts(d.debts)
	ctx := context.Background()
	for _, in := range []domain.CreateDebt{
		{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000},
		{UserID: 2, Direction: domain.IOwe, Counterparty: "Петя", Amount: 100000},
		{UserID: 2, Direction: domain.OwedToMe, Counterparty: "Чужой", Amount: 990000},
	} {
		created, err := d.debts.Create(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		partner := int64(3)
		if _, err := d.store.SetDebtInvite(ctx, created.ID, in.UserID, domain.DebtInvite{InviteeID: &partner}); err != nil {
			t.Fatal(err)
		}
		if _, err := d.store.AcceptDebtInvite(ctx, created.ID, partner, false); err != nil {
			t.Fatal(err)
		}
	}
	label := fmt.Sprintf(buttonRepayNet, "Вася", debtAmount(500000, "RUB"))

	d.message(1, buttonDebtRepay, nil)
	d.message(1, buttonDebtRepaidMe, nil)
	call := d.fake.find(t, "sendMessage", "1", label)
	if markup := call.form["reply_markup"]; strings.Contains(markup, "Петя") || strings.Contains(markup, "Чужой") {
		t.Fatalf("reply_markup = %s", markup)
	}
	d.fake.reset()
	d.message(1, buttonBack, nil)
	menu := d.fake.find(t, "sendMessage", "1", textDebtRepayMenu)
	for _, button := range []string{buttonDebtRepaidMe, buttonDebtRepaidI, buttonBack} {
		if !strings.Contains(menu.form["reply_markup"], button) {
			t.Fatalf("в меню возврата отсутствует %q", button)
		}
	}
	d.message(1, buttonDebtRepaidMe, nil)
	d.message(1, label, nil)
	d.fake.find(t, "sendMessage", "1", "Возврат записан: Вася — 5 000 ₽")
	list, err := d.debts.List(ctx, domain.DebtFilter{UserID: 1})
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]domain.Debt{}
	for _, debt := range list.Items {
		byName[debt.Counterparty] = debt
	}
	if byName["Вася"].Remaining != 0 {
		t.Fatalf("долг Вася не погашен: %+v", byName["Вася"])
	}

	d.fake.reset()
	d.message(2, buttonDebtRepaidI, nil)
	d.fake.find(t, "sendMessage", "2", textDebtRepaidINone)
}

func TestRepaymentButtonsShowNetOnly(t *testing.T) {
	d := newDebtBot(t)
	d.handler = New(nil, budget.New(d.store, time.UTC), slog.New(slog.NewTextHandler(io.Discard, nil))).WithDebts(d.debts)
	ctx := context.Background()
	partner := int64(3)
	for _, in := range []domain.CreateDebt{
		{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Максим", Amount: 1200},
		{UserID: 1, Direction: domain.IOwe, Counterparty: "Максим", Amount: 3200},
	} {
		created, err := d.debts.Create(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.store.SetDebtInvite(ctx, created.ID, in.UserID, domain.DebtInvite{InviteeID: &partner}); err != nil {
			t.Fatal(err)
		}
		if _, err := d.store.AcceptDebtInvite(ctx, created.ID, partner, false); err != nil {
			t.Fatal(err)
		}
	}

	d.message(1, buttonDebtRepaidI, nil)
	label := fmt.Sprintf(buttonRepayNet, "Максим", debtAmount(2000, "RUB"))
	d.fake.find(t, "sendMessage", "1", label)
	for _, call := range d.fake.calls {
		if strings.Contains(call.form["reply_markup"], "12 ₽") || strings.Contains(call.form["reply_markup"], "всё") {
			t.Fatalf("кнопки возврата = %s", call.form["reply_markup"])
		}
	}
	d.message(1, label, nil)
	d.fake.find(t, "sendMessage", "1", "Возврат записан: Максим — 20 ₽")
	list, err := d.debts.List(ctx, domain.DebtFilter{UserID: 1})
	if err != nil {
		t.Fatal(err)
	}
	var owe, owed domain.Debt
	for _, debt := range list.Items {
		if debt.Counterparty == "Максим" && debt.Direction == domain.IOwe {
			owe = debt
		}
		if debt.Counterparty == "Максим" && debt.Direction == domain.OwedToMe {
			owed = debt
		}
	}
	if owe.Remaining != 3200 || owe.Unconfirmed != 2000 || len(owe.Payments) != 1 || owe.Payments[0].Amount != 2000 || owe.Payments[0].Confirmed {
		t.Fatalf("возврат не записан: %+v", owe)
	}
	if owed.Remaining != 1200 {
		t.Fatalf("остаток по «мне должны» = %d, хочу 1200", owed.Remaining)
	}

	d.fake.reset()
	d.message(1, buttonDebtRepaidMe, nil)
	d.fake.find(t, "sendMessage", "1", textDebtRepaidMeNone)
}

func TestRepaymentByButtonWrittenWithoutAI(t *testing.T) {
	d := newDebtBot(t)
	// без агента: возврат должен записываться транспортом, даже если LLM недоступна
	d.handler = New(nil, budget.New(d.store, time.UTC), slog.New(slog.NewTextHandler(io.Discard, nil))).WithDebts(d.debts)
	ctx := context.Background()
	created, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Имран", Amount: 4600, Currency: "RUB"})
	if err != nil {
		t.Fatal(err)
	}
	partner := int64(3)
	if _, err := d.store.SetDebtInvite(ctx, created.ID, 1, domain.DebtInvite{InviteeID: &partner}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.store.AcceptDebtInvite(ctx, created.ID, partner, false); err != nil {
		t.Fatal(err)
	}

	d.message(1, buttonDebtRepay, nil)
	d.message(1, buttonDebtRepaidMe, nil)
	d.fake.find(t, "sendMessage", "1", "Имран · 46 ₽")
	d.fake.reset()
	d.message(1, "Имран · 46 ₽", nil)
	d.fake.find(t, "sendMessage", "1", "Возврат записан: Имран — 46 ₽")

	list, err := d.debts.List(ctx, domain.DebtFilter{UserID: 1, IncludeClosed: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 || list.Items[0].Remaining != 0 {
		t.Fatalf("долг Имран не погашен: %+v", list.Items)
	}
}

func TestRepaymentButtonSkipsPendingReturn(t *testing.T) {
	d := newDebtBot(t)
	ctx := context.Background()
	partner := int64(3)
	created, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.IOwe, Counterparty: "Максим", Amount: 3200})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.store.SetDebtInvite(ctx, created.ID, 1, domain.DebtInvite{InviteeID: &partner}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.store.AcceptDebtInvite(ctx, created.ID, partner, false); err != nil {
		t.Fatal(err)
	}
	if _, _, err := d.debts.Repay(ctx, domain.CreateDebtPayment{UserID: 1, DebtID: created.ID, Amount: 2500}); err != nil {
		t.Fatal(err)
	}

	d.message(1, buttonDebtRepaidI, nil)
	d.fake.find(t, "sendMessage", "1", textDebtRepaidINone)
}

func TestPaymentStepsAreClearAndOwnListHasCopyHint(t *testing.T) {
	if !strings.Contains(textPaymentAsk, "номер карты или телефон для СБП") || !strings.Contains(textPaymentBankAsk, "название банка") {
		t.Fatalf("подсказки реквизитов = %q / %q", textPaymentAsk, textPaymentBankAsk)
	}
	if strings.Contains(textPaymentAsk+textPaymentBankAsk+textPaymentPrompt, "IBAN") || strings.Contains(textPaymentAsk, "Один реквизит") {
		t.Fatalf("в подсказке осталось лишнее: %q / %q", textPaymentAsk, textPaymentBankAsk)
	}
	if strings.HasSuffix(textPaymentAsk, ".") || strings.HasSuffix(textPaymentBankAsk, ".") {
		t.Fatalf("в конце подсказки стоит точка: %q / %q", textPaymentAsk, textPaymentBankAsk)
	}
	want := "1. Яндекс Банк · <code>2204 3200 0000 0000</code> ⧉"
	if got := paymentList([]domain.PaymentDetails{{Bank: "Яндекс Банк", Number: "2204 3200 0000 0000"}}); got != want {
		t.Fatalf("список реквизитов = %q,want %q", got, want)
	}
}

func TestPaymentDetailsAskedOnSendAndShownToDebtor(t *testing.T) {
	d := newDebtBot(t)
	ctx := context.Background()
	send := func(name string, partner int64) int64 {
		created, err := d.debts.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: name, Amount: 500000, AllowDuplicate: true})
		if err != nil {
			t.Fatal(err)
		}
		d.fake.reset()
		d.press(1, callback(cbDebtLink, created.ID, false))
		d.message(1, "", &models.UsersShared{RequestID: int(created.ID), Users: []models.SharedUser{{UserID: partner, FirstName: name}}})
		return created.ID
	}

	first := send("Вася", 2)
	d.fake.find(t, "sendMessage", "1", textPaymentPrompt)
	send("Петя", 3)
	for _, call := range d.fake.calls {
		if strings.Contains(call.form["text"], textPaymentPrompt) {
			t.Fatal("details asked twice")
		}
	}

	d.press(1, paymentCallback)
	d.fake.find(t, "sendMessage", "1", "Шаг 1 из 2")
	d.message(1, "Т-Банк +7 900 123-45-67", nil)
	invalidNumber := d.fake.find(t, "sendMessage", "1", "пришли только номер")
	if strings.Contains(invalidNumber.form["text"], "IBAN") || strings.HasSuffix(invalidNumber.form["text"], ".") {
		t.Fatalf("ошибка ввода содержит лишний текст: %q", invalidNumber.form["text"])
	}
	if step := d.handler.peekDebtStep(1); step != debtStepPayment {
		t.Fatalf("step after combined entry = %q", step)
	}
	d.message(1, "+7 900 123-45-67", nil)
	d.fake.find(t, "sendMessage", "1", textPaymentBankAsk)
	d.message(1, "Т-Банк", nil)
	firstSaved := d.fake.find(t, "sendMessage", "1", "Т-Банк · <code>+79001234567</code>")
	if !strings.Contains(firstSaved.form["text"], "✅ <b>Реквизиты сохранены</b>") || strings.Contains(firstSaved.form["text"], "Проверь") {
		t.Fatalf("реквизиты не сохранены сразу после названия банка: %q", firstSaved.form["text"])
	}
	if !strings.Contains(firstSaved.form["reply_markup"], paymentAddCallback) {
		t.Fatalf("нет кнопки для добавления следующей записи: %s", firstSaved.form["reply_markup"])
	}
	if step := d.handler.peekDebtStep(1); step != "" {
		t.Fatalf("step left after save: %q", step)
	}
	menu := d.fake.find(t, "sendMessage", "1", buttonDebts)
	var keyboard models.ReplyKeyboardMarkup
	if err := json.Unmarshal([]byte(menu.form["reply_markup"]), &keyboard); err != nil {
		t.Fatal(err)
	}
	wantKeyboard := [2][2]string{{buttonDebtNew, buttonNewReceipt}, {buttonBack, buttonDebtRepay}}
	if len(keyboard.Keyboard) != len(wantKeyboard) {
		t.Fatalf("нижняя клавиатура после сохранения = %+v", keyboard.Keyboard)
	}
	for i, row := range keyboard.Keyboard {
		if len(row) != len(wantKeyboard[i]) || [2]string{row[0].Text, row[1].Text} != wantKeyboard[i] {
			t.Fatalf("ряд %d нижней клавиатуры = %+v", i, row)
		}
	}
	d.press(1, paymentAddCallback)
	d.fake.find(t, "sendMessage", "1", textPaymentAsk)
	d.message(1, "GE29BG00000000000000", nil)
	d.fake.find(t, "sendMessage", "1", textPaymentBankAsk)
	d.message(1, "Bank of Georgia", nil)
	secondSaved := d.fake.find(t, "sendMessage", "1", "Bank of Georgia · <code>GE29BG00000000000000</code>")
	if !strings.Contains(secondSaved.form["text"], "✅ <b>Реквизиты сохранены</b>") {
		t.Fatalf("вторая запись не сохранена сразу: %q", secondSaved.form["text"])
	}
	if step := d.handler.peekDebtStep(1); step != "" {
		t.Fatalf("step left after save: %q", step)
	}
	d.press(2, callback(cbDebtAccept, first, false))

	d.fake.reset()
	d.message(2, buttonDebts, nil)
	card := d.fake.find(t, "sendMessage", "2", fmt.Sprintf(textPersonPayTo, "Т-Банк · <code>+79001234567</code> ⧉")+"\n"+fmt.Sprintf(textPersonPayToOr, "Bank of Georgia · <code>GE29BG00000000000000</code> ⧉"))
	for _, value := range []string{"+79001234567", "GE29BG00000000000000"} {
		if strings.Contains(card.form["reply_markup"], value) {
			t.Fatalf("реквизиты продублированы в кнопках: %s", card.form["reply_markup"])
		}
	}
	if strings.Contains(card.form["reply_markup"], `"copy_text"`) {
		t.Fatalf("лишняя кнопка копирования суммы: %s", card.form["reply_markup"])
	}

	d.fake.reset()
	d.message(1, buttonDebts, nil)
	d.fake.find(t, "sendMessage", "1", fmt.Sprintf(buttonPaymentMany, 2))
	for _, call := range d.fake.calls {
		if strings.Contains(call.form["text"], "Вернуть:") || strings.Contains(call.form["reply_markup"], `"copy_text"`) {
			t.Fatalf("creditor sees own details: %+v", call.form)
		}
	}
	details, err := d.debts.PaymentDetails(ctx, 1)
	if err != nil || len(details) != 2 {
		t.Fatalf("details = %+v err %v", details, err)
	}
	d.press(1, paymentCallback)
	d.fake.find(t, "sendMessage", "1", paymentDelCallback)
	d.press(3, paymentDelCallback+strconv.FormatInt(details[0].ID, 10))
	d.press(1, paymentDelCallback+strconv.FormatInt(details[0].ID, 10))
	d.fake.find(t, "editMessageText", "1", "1. Bank of Georgia")

	d.fake.reset()
	d.message(2, buttonDebts, nil)
	for _, call := range d.fake.calls {
		if strings.Contains(call.form["text"]+call.form["reply_markup"], "+79001234567") {
			t.Fatalf("deleted details still shown: %s", call.form["text"])
		}
	}
	d.fake.find(t, "sendMessage", "2", fmt.Sprintf(textPersonPayTo, "Bank of Georgia"))

	d.fake.reset()
	d.press(1, paymentDelCallback+strconv.FormatInt(details[1].ID, 10))
	call := d.fake.find(t, "editMessageText", "1", textPaymentEmpty)
	if !strings.Contains(call.form["reply_markup"], paymentAddCallback) {
		t.Fatalf("last delete markup = %s", call.form["reply_markup"])
	}
	if left, err := d.debts.PaymentDetails(ctx, 1); err != nil || len(left) != 0 {
		t.Fatalf("left = %+v err %v", left, err)
	}

}

func TestPaymentRowAlwaysVisibleAndAcceptedCardPromptsWhenEmpty(t *testing.T) {
	d := newDebtBot(t)
	ctx := context.Background()

	_, rows, err := d.handler.debtsScreen(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || len(rows[0]) != 1 || rows[0][0].Text != buttonPaymentSet || rows[0][0].CallbackData != paymentCallback || rows[0][0].Style != "" {
		t.Fatalf("empty debts screen should show payment button: %+v", rows)
	}

	acceptedWithPrompt := domain.DebtEvent{
		Kind:                domain.DebtAccepted,
		Debt:                domain.Debt{Direction: domain.OwedToMe, Counterparty: "Вася", Remaining: 50000, Currency: "RUB"},
		NeedsPaymentDetails: true,
	}
	_, markup := debtEvent(acceptedWithPrompt, domain.LanguageRussian)
	inline, ok := markup.(models.InlineKeyboardMarkup)
	if !ok || len(inline.InlineKeyboard) != 1 || inline.InlineKeyboard[0][0].Text != buttonPaymentSet || inline.InlineKeyboard[0][0].CallbackData != paymentCallback {
		t.Fatalf("accepted notification should offer setting payment details: %+v", markup)
	}
	acceptedWithDetails := acceptedWithPrompt
	acceptedWithDetails.NeedsPaymentDetails = false
	if _, noMarkup := debtEvent(acceptedWithDetails, domain.LanguageRussian); noMarkup != nil {
		t.Fatalf("accepted notification should have no markup when details exist: %+v", noMarkup)
	}
}
