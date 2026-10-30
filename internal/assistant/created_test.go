package assistant

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/debt"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestCreatedEntriesCollectsOnlySuccessfulNewRecords(t *testing.T) {
	fake := &scriptedLLM{messages: []llm.Message{
		{Role: "assistant", ToolCalls: []llm.ToolCall{
			{ID: "1", Function: llm.Function{Name: "add_expense", Arguments: `{"amount":120,"category":"продукты","comment":"хлеб"}`}},
			{ID: "2", Function: llm.Function{Name: "add_income", Arguments: `{"amount":5000,"category":"зарплата и премии"}`}},
			{ID: "3", Function: llm.Function{Name: "add_expense", Arguments: `{"amount":-1,"category":"продукты"}`}},
		}},
		{Role: "assistant", Content: "Записал."},
	}}
	a := New(fake, budget.New(memory.New(), time.UTC), time.UTC)
	ctx, created := WithCreatedEntries(context.Background())
	if _, err := a.Handle(ctx, 7, "хлеб 120 и зарплата 5000"); err != nil {
		t.Fatal(err)
	}
	expenses, incomes := created.IDs()
	if len(expenses) != 1 || len(incomes) != 1 {
		t.Fatalf("expenses=%v incomes=%v", expenses, incomes)
	}
}

func TestSendDebtOffersOnlyUnsentOwnDebt(t *testing.T) {
	store := memory.New()
	debts := debt.New(store, time.UTC)
	ctx := context.Background()
	unsent, err := debts.Create(ctx, domain.CreateDebt{UserID: 7, Direction: domain.OwedToMe, Counterparty: "Володя", Amount: 1000})
	if err != nil {
		t.Fatal(err)
	}
	sent, err := debts.Create(ctx, domain.CreateDebt{UserID: 7, Direction: domain.OwedToMe, Counterparty: "Петя", Amount: 2000})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := debts.InviteUser(ctx, sent.ID, 7, 8); err != nil {
		t.Fatal(err)
	}
	list, err := debts.List(ctx, domain.DebtFilter{UserID: 7})
	if err != nil || len(list.Unsent) != 1 || list.Unsent[0].ID != unsent.ID {
		t.Fatalf("unsent = %+v, err = %v", list.Unsent, err)
	}
	for _, test := range []struct {
		id   int64
		want int
	}{{unsent.ID, 1}, {sent.ID, 0}} {
		fake := &scriptedLLM{messages: []llm.Message{
			{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "1", Function: llm.Function{Name: "send_debt", Arguments: fmt.Sprintf(`{"id":%d}`, test.id)}}}},
			{Role: "assistant", Content: "Выбери внизу, кому отправить."},
		}}
		a := New(fake, budget.New(store, time.UTC), time.UTC).WithDebts(debts)
		_, ids, err := a.HandleWithEffects(ctx, 7, "отправь долг")
		if err != nil || len(ids) != test.want {
			t.Fatalf("debt %d: ids = %v, err = %v, seen = %+v", test.id, ids, err, fake.seen)
		}
	}
}
