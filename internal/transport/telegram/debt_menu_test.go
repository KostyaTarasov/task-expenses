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

func TestPaymentDetailsAskedOnceAndShownToDebtor(t *testing.T) {
	d := newDebtBot(t)
	runner := assistant.New(&createDebtLLM{}, budget.New(d.store, time.UTC), time.UTC).WithDebts(d.debts)
	d.handler = New(runner, budget.New(d.store, time.UTC), slog.New(slog.NewTextHandler(io.Discard, nil))).WithDebts(d.debts)
	ctx := context.Background()

	d.message(1, "Костя должен 80 рублей", nil)
	d.fake.find(t, "sendMessage", "1", paymentCallback)
	d.press(1, paymentCallback)
	d.message(1, "Т-Банк +7 900 123-45-67", nil)
	d.fake.find(t, "sendMessage", "1", "Реквизиты сохранены: Т-Банк · <code>+79001234567</code>")

	list, err := d.debts.List(ctx, domain.DebtFilter{UserID: 1})
	if err != nil || len(list.Outgoing) != 1 {
		t.Fatalf("list = %+v err %v", list, err)
	}
	if _, _, _, err := d.debts.InviteUser(ctx, list.Outgoing[0].ID, 1, 3); err != nil {
		t.Fatal(err)
	}
	if _, err := d.debts.Accept(ctx, list.Outgoing[0].ID, 3, false); err != nil {
		t.Fatal(err)
	}
	line := fmt.Sprintf(textPersonPayTo, "Т-Банк · <code>+79001234567</code>")
	d.message(3, buttonDebts, nil)
	d.fake.find(t, "sendMessage", "3", line)

	d.fake.reset()
	d.message(1, buttonDebts, nil)
	d.message(1, buttonPayment, nil)
	d.fake.find(t, "sendMessage", "1", buttonPaymentDrop)
	d.message(1, buttonPaymentDrop, nil)
	d.fake.find(t, "sendMessage", "1", textPaymentDropped)
	for _, call := range d.fake.calls {
		if strings.Contains(call.form["text"], "Вернуть:") {
			t.Fatalf("creditor sees own details: %s", call.form["text"])
		}
	}

	d.fake.reset()
	d.message(3, buttonDebts, nil)
	for _, call := range d.fake.calls {
		if strings.Contains(call.form["text"], "+79001234567") {
			t.Fatalf("dropped details still shown: %s", call.form["text"])
		}
	}
}
