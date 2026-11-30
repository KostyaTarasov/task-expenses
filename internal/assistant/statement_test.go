package assistant

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestStatementSkipsDepositInterest(t *testing.T) {
	store := memory.New()
	a := New(&scriptedLLM{}, budget.New(store, time.UTC), time.UTC)
	ctx := WithPhotoIntent(withUserText(context.Background(), "выписка"), "statement")
	result := a.addIncome(ctx, 7, `{"amount":500,"category":"проценты по вкладам"}`)
	if !strings.Contains(result, "deposit_interest_auto") || strings.Contains(result, `"id"`) {
		t.Fatalf("доход по вкладу добавлен при выписке: %s", result)
	}
	list, err := a.expenses.ListIncomes(ctx, domain.IncomeFilter{UserID: ptrUser(7)})
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 0 {
		t.Fatalf("созданы доходы: %+v", list.Items)
	}
}
