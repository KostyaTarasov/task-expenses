package assistant

import (
	"context"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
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
