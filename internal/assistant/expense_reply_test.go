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
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestDecimalExpenseConfirmationUsesSavedAmountAndOmitsToday(t *testing.T) {
	for _, amount := range []string{"27.05", "27,05", "0.05", "2.7"} {
		t.Run(amount, func(t *testing.T) {
			store := memory.New()
			expenses := budget.New(store, time.UTC).WithRates(followupRates{})
			model := &scriptedLLM{messages: []llm.Message{
				{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "expense", Function: llm.Function{Name: "add_expense", Arguments: fmt.Sprintf(`{"amount":%s,"currency":"GEL","category":"продукты"}`, strings.ReplaceAll(amount, ",", "."))}}}},
				{Role: "assistant", Content: "Записано: 27 ₾ на продукты 27.05 мая."},
			}}
			a := New(model, expenses, time.UTC)
			reply, err := a.Handle(context.Background(), 7, "Расход "+amount+" лари на продукты")
			want, parseErr := domain.ParseMoney(amount)
			if parseErr != nil {
				t.Fatal(parseErr)
			}
			if err != nil || reply != "Записано: "+strings.ReplaceAll(want.String(), ".", ",")+" ₾ на продукты." {
				t.Fatalf("reply=%q err=%v", reply, err)
			}
			user := int64(7)
			list, err := expenses.List(context.Background(), domain.ExpenseFilter{UserID: &user})
			if err != nil || list.TotalCount != 1 || list.Items[0].Source.Amount != want || list.Items[0].SpentAt.Format("2006-01-02") != expenses.Today().Format("2006-01-02") {
				t.Fatalf("expense=%+v err=%v", list, err)
			}
			if len(model.seen) != 1 {
				t.Fatalf("unnecessary model calls: %d", len(model.seen))
			}
			if target, id, _ := correctionTarget(a.histories[7].messages); target != "update_expense" || id != list.Items[0].ID {
				t.Fatal("confirmation lost the currency correction target")
			}
		})
	}
}

func TestExpenseConfirmationDoesNotHideAmbiguousRequestsOrMismatchedWrites(t *testing.T) {
	now := time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC)
	record := domain.Expense{ID: 1, Category: domain.Food, SpentAt: domain.Date{Time: now}, Source: &domain.OperationSource{Amount: 2705, Currency: "GEL"}}
	calls := []llm.ToolCall{{Function: llm.Function{Name: "add_expense"}}}
	for _, text := range []string{
		"расход 27.05 лари на продукты вчера",
		"расход 27.05 лари на продукты 27 мая",
		"расход 27.05 лари на продукты и кофе 5",
		"расход 27.05 лари на продукты, сколько осталось?",
		"исправь расход 27.05 лари на продукты",
		"расход 27 лари на продукты",
		"расход 27.05 долларов на продукты",
	} {
		if reply := expenseReply(text, calls, []llm.Message{{Content: encoded(record)}}, now); reply != "" {
			t.Fatalf("overrode reply for %q: %q", text, reply)
		}
	}
	for _, result := range []string{`{"error":"duplicate"}`, `{}`, `{"needs_confirmation":true}`} {
		if reply := expenseReply("расход 27.05 лари на продукты", calls, []llm.Message{{Content: result}}, now); reply != "" {
			t.Fatalf("claimed a failed write: %s", result)
		}
	}
	if reply := expenseReply("расход 27.05 лари на продукты", calls, []llm.Message{{Content: encoded(record)}}, now.AddDate(0, 0, 1)); reply != "" {
		t.Fatal("hid a different operation date")
	}
}
