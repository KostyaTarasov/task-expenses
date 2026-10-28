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
		{"купил туалетную бумагу 100", "Туалетная бумага", domain.Housing, domain.Household},
		{"бумажные полотенца 150", "Бумажные полотенца", domain.Housing, domain.Household},
		{"губки для посуды 60", "Губки для посуды", domain.Housing, domain.Household},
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
	if len(repo.entries) != 1 || repo.entries[1].Category != domain.Household || repo.entries[1].Amount != 10000 {
		t.Fatalf("wrong saved expense: %+v", repo.entries)
	}
	if len(model.seen) != 2 {
		t.Fatalf("extra model requests: %d", len(model.seen))
	}
}
