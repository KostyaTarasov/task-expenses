package telegram

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/debt"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestFormatDebtsSplitsDirections(t *testing.T) {
	today := time.Date(2026, 10, 22, 0, 0, 0, 0, time.UTC)
	soon := domain.Date{Time: time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)}
	late := domain.Date{Time: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)}
	next := domain.Date{Time: time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)}
	text := formatDebts(domain.DebtList{
		Items: []domain.Debt{
			{Direction: domain.OwedToMe, Counterparty: "Вася <Петров>", Amount: 800000, Repaid: 300000, Remaining: 500000, DueAt: &soon},
			{Direction: domain.OwedToMe, Counterparty: "Петя", Amount: 150050, Remaining: 150050, DueAt: &late, Comment: "за билеты"},
			{Direction: domain.IOwe, Counterparty: "Мама", Amount: 300000, Remaining: 300000, DueAt: &next},
		},
		OwedToMe: 650050,
		IOwe:     300000,
	}, today)
	for _, want := range []string{
		"<b>Мне должны: 6 500,50 ₽</b>",
		"• Вася &lt;Петров&gt; — 5 000 ₽ из 8 000 ₽, до 15.11",
		"• Петя — 1 500,50 ₽, до 01.10 ⚠️ срок прошёл · за билеты",
		"<b>Мои долги: 3 000 ₽</b>",
		"• Мама — 3 000 ₽, до 10.01.27",
		textDebtsHint,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("text = %q; want %q", text, want)
		}
	}
	if strings.Index(text, "Мне должны") > strings.Index(text, "Мои долги") {
		t.Fatalf("directions out of order: %q", text)
	}
	if got := formatDebts(domain.DebtList{Items: []domain.Debt{{Direction: domain.IOwe, Counterparty: "Мама", Remaining: 100}}, IOwe: 100}, today); strings.Contains(got, textDebtsOwedToMe) {
		t.Fatalf("empty direction shown: %q", got)
	}
	if formatDebts(domain.DebtList{}, today) != textDebtsEmpty {
		t.Fatal("empty list has no hint")
	}
}

func TestDebtsButtonReadsOwnOpenDebts(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	debts := debt.New(store, time.UTC)
	for _, in := range []domain.CreateDebt{
		{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000},
		{UserID: 1, Direction: domain.IOwe, Counterparty: "Вернул", Amount: 100000},
		{UserID: 2, Direction: domain.OwedToMe, Counterparty: "Чужой", Amount: 990000},
	} {
		created, err := debts.Create(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		if in.Counterparty == "Вернул" {
			if _, _, err := debts.Repay(ctx, domain.CreateDebtPayment{UserID: 1, DebtID: created.ID}); err != nil {
				t.Fatal(err)
			}
		}
	}
	handler := New(nil, budget.New(store, time.UTC), nil, slog.New(slog.NewTextHandler(io.Discard, nil))).WithDebts(debts)
	text, err := handler.menuText(ctx, 1, actionDebts)
	if err != nil || !strings.Contains(text, "• Вася — 5 000 ₽") || strings.Contains(text, "Чужой") || strings.Contains(text, "Вернул") || strings.Contains(text, textDebtsIOwe) {
		t.Fatalf("text = %q err = %v", text, err)
	}
	without := New(nil, budget.New(store, time.UTC), nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if text, err := without.menuText(ctx, 1, actionDebts); err != nil || text != textSectionUnavailable {
		t.Fatalf("text = %q err = %v", text, err)
	}
}
