package assistant

import (
	"context"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestHouseholdPurchasesDoNotBecomeUtilityBills(t *testing.T) {
	for _, tc := range []struct {
		text, comment  string
		category, want domain.Category
	}{
		{"купил туалетную бумагу 100", "Туалетная бумага", domain.Housing, domain.Food},
		{"бумажные полотенца 150", "Бумажные полотенца", domain.Housing, domain.Food},
		{"губки для посуды 60", "Губки для посуды", domain.Housing, domain.Food},
		{"бытовая химия 250", "Бытовая химия", domain.Shopping, domain.Food},
		{"средство для мытья посуды 180", "Средство для мытья посуды", domain.Other, domain.Food},
		{"22.41 лари на чистящее средство", "Чистящее средство", domain.Housing, domain.Food},
		{"туалетную бумагу запиши в личное", "Туалетная бумага", domain.Personal, domain.Personal},
		{"туалетную бумагу запиши в покупки и хотелки", "Туалетная бумага", domain.Shopping, domain.Shopping},
		{"туалетную бумагу запиши в продукты", "Туалетная бумага", domain.Food, domain.Food},
		{"туалетную бумагу отнеси в ЖКХ", "Туалетная бумага", domain.Housing, domain.Housing},
		{"водоснабжение 300", "Оплата счёта за воду", domain.Housing, domain.Housing},
		{"аренда 30000", "Туалетная бумага", domain.Housing, domain.Housing},
		{"чехол для телефона 500", "Чехол для телефона", domain.Shopping, domain.Shopping},
	} {
		if got := householdCategory(withUserText(context.Background(), tc.text), tc.category, tc.comment); got != tc.want {
			t.Fatalf("%q got=%s want=%s", tc.text, got, tc.want)
		}
	}
}

func TestWrongModelCategoryIsCorrectedWithoutAnotherModelCall(t *testing.T) {
	repo := &memoryRepo{}
	model := &scriptedLLM{messages: []llm.Message{
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "1", Function: llm.Function{Name: "add_expense", Arguments: `{"amount":100,"category":"жильё и ЖКХ","comment":"Туалетная бумага"}`}}}},
		{Role: "assistant", Content: "Записал."},
	}}
	agent := New(model, budget.New(repo, time.UTC), time.UTC)
	if _, err := agent.Handle(context.Background(), 7, "купил туалетную бумагу 100"); err != nil {
		t.Fatal(err)
	}
	if len(repo.entries) != 1 || repo.entries[1].Category != domain.Food || repo.entries[1].Amount != 10000 {
		t.Fatalf("wrong saved expense: %+v", repo.entries)
	}
	if len(model.seen) != 2 {
		t.Fatalf("extra model requests: %d", len(model.seen))
	}
}
