package telegram

import (
	"context"
	"fmt"
	"io"
	"log/slog"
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

	steps := []struct {
		text, want string
	}{
		{buttonDebts, buttonDebtNew},
		{buttonDebtNew, buttonDebtSplit},
		{buttonDebtOwed, "Напишите, кто и сколько"},
		{buttonBack, buttonDebtSplit},
		{buttonBack, buttonDebtRepaidMe},
		{buttonBack, textBack},
	}
	for _, step := range steps {
		d.fake.reset()
		d.message(1, step.text, nil)
		d.fake.find(t, "sendMessage", "1", step.want)
	}

	d.message(1, buttonDebtNew, nil)
	d.message(1, buttonDebtSplit, nil)
	d.message(1, "ужин 6000 на троих", nil)
	if !strings.HasSuffix(client.last, debtStepPrefixes[debtStepSplit]+"ужин 6000 на троих") {
		t.Fatalf("agent got %q", client.last)
	}
	d.message(1, "кофе 300", nil)
	if strings.Contains(client.last, debtStepPrefixes[debtStepSplit]+"кофе") {
		t.Fatalf("prefix stuck: %q", client.last)
	}
}

func TestRepaymentButtonsListOnlyOwnDebts(t *testing.T) {
	d := newDebtBot(t)
	client := &recordingLLM{}
	runner := assistant.New(client, budget.New(d.store, time.UTC), time.UTC).WithDebts(d.debts)
	d.handler = New(runner, budget.New(d.store, time.UTC), slog.New(slog.NewTextHandler(io.Discard, nil))).WithDebts(d.debts)
	ctx := context.Background()
	for _, in := range []domain.CreateDebt{
		{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000},
		{UserID: 1, Direction: domain.IOwe, Counterparty: "Петя", Amount: 100000},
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
	label := fmt.Sprintf(buttonRepayAll, "Вася", debtAmount(500000, "RUB"))

	d.message(1, buttonDebtRepaidMe, nil)
	call := d.fake.find(t, "sendMessage", "1", label)
	if markup := call.form["reply_markup"]; strings.Contains(markup, "Петя") || strings.Contains(markup, "Чужой") {
		t.Fatalf("reply_markup = %s", markup)
	}
	d.message(1, label, nil)
	if !strings.HasSuffix(client.last, debtStepPrefixes[debtStepRepaidMe]+label) {
		t.Fatalf("agent got %q", client.last)
	}

	d.fake.reset()
	d.message(2, buttonDebtRepaidI, nil)
	d.fake.find(t, "sendMessage", "2", textDebtRepaidINone)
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
		d.press(1, callback(cbDebtLink, created.ID, true))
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
	d.fake.find(t, "sendMessage", "1", "Напишите банк")
	d.message(1, "Т-Банк +7 900 123-45-67", nil)
	d.fake.find(t, "sendMessage", "1", "Реквизиты сохранены: Т-Банк · <code>+79001234567</code>")
	d.press(2, callback(cbDebtAccept, first, false))

	line := fmt.Sprintf(textPersonPayTo, "Т-Банк · <code>+79001234567</code>")
	d.message(2, buttonDebts, nil)
	d.fake.find(t, "sendMessage", "2", line)

	d.fake.reset()
	d.message(1, buttonDebts, nil)
	d.fake.find(t, "sendMessage", "1", fmt.Sprintf(buttonPaymentMine, "Т-Банк"))
	for _, call := range d.fake.calls {
		if strings.Contains(call.form["text"], "Вернуть:") || strings.Contains(call.form["reply_markup"], "реквизит") && !strings.Contains(call.form["reply_markup"], paymentCallback) {
			t.Fatalf("details leaked to creditor or bottom menu: %+v", call.form)
		}
	}
	d.press(1, paymentCallback)
	d.fake.find(t, "sendMessage", "1", paymentDropCallback)
	d.press(1, paymentDropCallback)
	d.fake.find(t, "editMessageText", "1", textPaymentDropped)

	d.fake.reset()
	d.message(2, buttonDebts, nil)
	for _, call := range d.fake.calls {
		if strings.Contains(call.form["text"], "+79001234567") {
			t.Fatalf("dropped details still shown: %s", call.form["text"])
		}
	}
}
