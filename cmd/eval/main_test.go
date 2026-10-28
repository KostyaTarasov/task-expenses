package main

import (
	"context"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestEvaluationRejectsCorrectToolWithWrongAmount(t *testing.T) {
	p := phrase{Calls: []string{"add_debt"}, Arguments: []string{`{"amount":5,"currency":"GEL","direction":"owed_to_me"}`}}
	call := llm.ToolCall{Function: llm.Function{Name: "add_debt", Arguments: `{"amount":50,"currency":"GEL","direction":"owed_to_me"}`}}
	if err := checkCalls(p, []llm.ToolCall{call}); err == nil {
		t.Fatal("wrong arguments accepted")
	}
}
func TestEvaluationChecksPersistedEffectsAndUnexpectedWrites(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	_, err := store.CreateExpense(ctx, domain.CreateExpense{UserID: 7, Amount: 500, Category: domain.Food, SpentAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	p := phrase{Expected: expectedState{Expenses: []expectedEntry{{Amount: "5.00", Category: string(domain.Food)}}}}
	if err := checkState(ctx, store, p, 7); err != nil {
		t.Fatal(err)
	}
	p.Expected.Expenses[0].Amount = "50.00"
	if err := checkState(ctx, store, p, 7); err == nil {
		t.Fatal("wrong saved amount accepted")
	}
	if err := checkState(ctx, store, phrase{}, 8); err == nil {
		t.Fatal("other user's unexpected write ignored")
	}
}

func TestEvaluationAcceptsEquivalentDecimalArguments(t *testing.T) {
	p := phrase{Calls: []string{"add_expense"}, Arguments: []string{`{"amount":5}`}}
	call := llm.ToolCall{Function: llm.Function{Name: "add_expense", Arguments: `{"amount":5.00}`}}
	if err := checkCalls(p, []llm.ToolCall{call}); err != nil {
		t.Fatal(err)
	}
}
