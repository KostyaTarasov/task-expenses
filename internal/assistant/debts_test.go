package assistant

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/debt"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestDebtToolsAreSentOnlyForDebtMessages(t *testing.T) {
	fake := &toolRecordingLLM{}
	a := New(fake, budget.New(&memoryRepo{}, time.UTC), time.UTC).WithDebts(debt.New(memory.New(), time.UTC))
	for _, text := range []string{"кофе 300", "дал Васе в долг 5000", "Вася вернул 2000", "занял у мамы 3000", "кто мне должен?"} {
		if _, err := a.Handle(context.Background(), 1, text); err != nil {
			t.Fatal(err)
		}
	}
	all := len(budgetTools()) + len(debtTools())
	want := []int{len(budgetTools()), all, all, all, all}
	for i, count := range want {
		if len(fake.tools[i]) != count {
			t.Fatalf("message %d got %d tools; want %d", i, len(fake.tools[i]), count)
		}
	}
}

func TestMentionsDebts(t *testing.T) {
	for _, text := range []string{"кофе 300", "такси 500", "занятия йогой 2000", "зарплата 150к"} {
		if mentionsDebts(text) {
			t.Fatalf("%q got debt tools", text)
		}
	}
	for _, text := range []string{"одолжил Пете 1000", "взял взаймы у брата 10к", "Петя отдаст долг 15-го", "мама вернёт в пятницу", "я должна Свете 500"} {
		if !mentionsDebts(text) {
			t.Fatalf("%q lost debt tools", text)
		}
	}
}

func TestDebtToolsRecordAndRepayForCurrentUser(t *testing.T) {
	debts := debt.New(memory.New(), time.UTC)
	fake := &scriptedLLM{messages: []llm.Message{
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "1", Function: llm.Function{Name: "add_debt", Arguments: `{"direction":"owed_to_me","counterparty":"Вася","amount":5000,"due_at":"2026-11-15"}`}}}},
		{Role: "assistant", Content: "Записал долг Васи."},
	}}
	a := New(fake, budget.New(&memoryRepo{}, time.UTC), time.UTC).WithDebts(debts)
	_, createdIDs, err := a.HandleWithEffects(context.Background(), 7, "дал Васе в долг 5000 до 15 ноября")
	if err != nil {
		t.Fatal(err)
	}
	list, err := debts.List(context.Background(), domain.DebtFilter{UserID: 7})
	if err != nil || len(list.Items) != 1 || list.OwedToMe != 500000 || list.Items[0].DueAt == nil || list.Items[0].DueAt.Format("2006-01-02") != "2026-11-15" {
		t.Fatalf("list = %+v, err = %v", list, err)
	}
	if len(createdIDs) != 1 || createdIDs[0] != list.Items[0].ID {
		t.Fatalf("created debt IDs = %v, want [%d]", createdIDs, list.Items[0].ID)
	}
	id := list.Items[0].ID
	if result := a.repayDebt(context.Background(), 8, `{"id":1,"amount":100}`); !strings.Contains(result, "error") {
		t.Fatalf("other user repaid: %s", result)
	}
	result := a.repayDebt(context.Background(), 7, `{"id":1,"amount":2000}`)
	calls := []llm.ToolCall{{Function: llm.Function{Name: "repay_debt"}}}
	if done := completedWrites(calls, []llm.Message{{Content: result}}); len(done) != 1 || done[0] != "записан возврат долга 2000.00 ₽" {
		t.Fatalf("done = %v, result = %s", done, result)
	}
	if result := a.repayDebt(context.Background(), 7, `{"id":1}`); strings.Contains(result, "error") {
		t.Fatalf("repaying the rest failed: %s", result)
	}
	closed, err := debts.Get(context.Background(), id, 7)
	if err != nil || closed.Remaining != 0 {
		t.Fatalf("closed = %+v, err = %v", closed, err)
	}
}

func TestDebtWriteIsDescribedWithCounterparty(t *testing.T) {
	calls := []llm.ToolCall{{Function: llm.Function{Name: "add_debt"}}}
	results := []llm.Message{{Content: `{"id":1,"direction":"i_owe","counterparty":"Мама","amount":3000.00,"remaining":3000.00}`}}
	if done := completedWrites(calls, results); len(done) != 1 || done[0] != "записан долг 3000.00 ₽ «Мама»" {
		t.Fatalf("done = %v", done)
	}
}

func TestSuccessfulDebtIDsExcludeSettlementRequests(t *testing.T) {
	calls := []llm.ToolCall{
		{Function: llm.Function{Name: "add_debt"}},
		{Function: llm.Function{Name: "add_debt"}},
		{Function: llm.Function{Name: "add_expense"}},
	}
	results := []llm.Message{
		{Content: `{"id":1,"settlement_request":null}`},
		{Content: `{"id":2,"settlement_request":{"id":3}}`},
		{Content: `{"id":4}`},
	}
	if got := successfulDebtIDs(calls, results); len(got) != 1 || got[0] != 1 {
		t.Fatalf("successful debt IDs = %v, want [1]", got)
	}
}

func TestRepeatedRepaymentAsksBeforeSaving(t *testing.T) {
	debts := debt.New(memory.New(), time.UTC)
	a := New(&scriptedLLM{}, budget.New(&memoryRepo{}, time.UTC), time.UTC).WithDebts(debts)
	created, err := debts.Create(context.Background(), domain.CreateDebt{UserID: 7, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000})
	if err != nil {
		t.Fatal(err)
	}
	args := fmt.Sprintf(`{"id":%d,"amount":2000}`, created.ID)
	if result := a.repayDebt(context.Background(), 7, args); strings.Contains(result, "error") {
		t.Fatalf("first repayment: %s", result)
	}
	if result := a.repayDebt(context.Background(), 7, args); !strings.Contains(result, `"duplicate":true`) {
		t.Fatalf("second repayment was not flagged: %s", result)
	}
	confirmed := fmt.Sprintf(`{"id":%d,"amount":2000,"confirm_duplicate":true}`, created.ID)
	if result := a.repayDebt(context.Background(), 7, confirmed); strings.Contains(result, "error") {
		t.Fatalf("confirmed repayment: %s", result)
	}
}
