package assistant

import (
	"context"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestPrepareStatementKeepsRowsWithoutWriting(t *testing.T) {
	store := memory.New()
	args := `{"operations":[` +
		`{"tool":"add_expense","args":{"amount":50,"category":"транспорт","comment":"Метро","spent_at":"2026-11-28"}},` +
		`{"tool":"add_expense","args":{"amount":50,"category":"транспорт","comment":"Метро","spent_at":"2026-11-28"}},` +
		`{"tool":"add_income","args":{"amount":100,"category":"прочее","comment":"Возврат","received_at":"2026-11-29"}}` +
		`],"skipped":[{"line":"…… обрезано","reason":"не читается сумма"}]}`
	fake := &scriptedLLM{messages: []llm.Message{{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "1", Function: llm.Function{Name: statementRowsToolName, Arguments: args}}}}}}
	a := New(fake, budget.New(store, time.UTC), time.UTC)

	text := "Запиши операции из выписки по фото.\n\n📷 С фото переписано:\n28.11, Метро, 50, списание"
	draft, err := a.PrepareStatement(context.Background(), 7, text, func(time.Duration) {})
	if err != nil {
		t.Fatal(err)
	}
	expenses, err := store.ListExpenses(context.Background(), domain.ExpenseFilter{UserID: ptrUser(7)})
	if err != nil {
		t.Fatal(err)
	}
	if len(expenses.Items) != 0 {
		t.Fatalf("расходы = %d, не должно быть записи: %+v", len(expenses.Items), expenses.Items)
	}
	incomes, err := store.ListIncomes(context.Background(), domain.IncomeFilter{UserID: ptrUser(7)})
	if err != nil {
		t.Fatal(err)
	}
	if len(incomes.Items) != 0 {
		t.Fatalf("доходы = %d, ожидался 0", len(incomes.Items))
	}
	if len(draft.Rows) != 3 || draft.Skipped != 1 || draft.Rows[0] != draft.Rows[1] {
		t.Fatalf("черновик должен сохранить обе одинаковые строки и одну пропущенную: %+v", draft)
	}
	if len(fake.seen) != 1 {
		t.Fatalf("вызовов модели = %d, ожидался один (фаза извлечения)", len(fake.seen))
	}
}

func TestPrepareStatementNothingSavedWhenExtractionFails(t *testing.T) {
	store := memory.New()
	fake := &scriptedLLM{messages: []llm.Message{{Role: "assistant", Content: "Нужны уточнения"}}}
	a := New(fake, budget.New(store, time.UTC), time.UTC)

	draft, err := a.PrepareStatement(context.Background(), 7, "Запиши операции из выписки по фото."+photoMarker+"1.12, Кафе, 100, списание", func(time.Duration) {})
	if err != nil {
		t.Fatal(err)
	}
	if len(draft.Rows) != 0 {
		t.Fatalf("нечитабельный разбор должен оставить пустой черновик: %+v", draft)
	}
	expenses, err := store.ListExpenses(context.Background(), domain.ExpenseFilter{UserID: ptrUser(7)})
	if err != nil {
		t.Fatal(err)
	}
	if len(expenses.Items) != 0 {
		t.Fatalf("при сбое извлечения записано %d расходов", len(expenses.Items))
	}
}

func TestPrepareStatementWaitsAndNotifiesOnRateLimit(t *testing.T) {
	store := memory.New()
	ok := llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "1", Function: llm.Function{Name: statementRowsToolName, Arguments: `{"operations":[]}`}}}}
	fake := &retryOnceLLM{err: &llm.RateLimitError{RetryAfter: time.Second, Details: "429"}, then: ok}
	a := New(fake, budget.New(store, time.UTC), time.UTC)

	var waits []time.Duration
	started := time.Now()
	draft, err := a.PrepareStatement(context.Background(), 7, "Запиши операции из выписки по фото."+photoMarker+"x", func(d time.Duration) { waits = append(waits, d) })
	if err != nil {
		t.Fatal(err)
	}
	if fake.calls != 2 {
		t.Fatalf("вызовов модели = %d, ожидалось 2 (retry после 429)", fake.calls)
	}
	if len(waits) != 1 || waits[0] < time.Second {
		t.Fatalf("notify о ожидании = %v", waits)
	}
	if time.Since(started) < time.Second {
		t.Fatalf("не подождали перед повтором")
	}
	if len(draft.Rows) != 0 {
		t.Fatalf("неожиданные строки: %+v", draft)
	}
}

type retryOnceLLM struct {
	err   error
	then  llm.Message
	calls int
}

func (f *retryOnceLLM) Chat(_ context.Context, _ []llm.Message, _ []llm.Tool) (llm.Message, error) {
	f.calls++
	if f.calls == 1 {
		return llm.Message{}, f.err
	}
	return f.then, nil
}

func TestPrepareStatementCountsUnreadableScreens(t *testing.T) {
	store := memory.New()
	args := `{"operations":[{"tool":"add_expense","args":{"amount":50,"category":"транспорт","comment":"Метро","spent_at":"2026-11-28"}}]}`
	fake := &scriptedLLM{messages: []llm.Message{{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "1", Function: llm.Function{Name: statementRowsToolName, Arguments: args}}}}}}
	a := New(fake, budget.New(store, time.UTC), time.UTC)

	ctx := WithOCRFailed(context.Background(), 1)
	draft, err := a.PrepareStatement(ctx, 7, "Запиши операции из выписки по фото."+photoMarker+"28.11, Метро, 50, списание", func(time.Duration) {})
	if err != nil {
		t.Fatal(err)
	}
	if len(draft.Rows) != 1 || draft.Skipped != 1 {
		t.Fatalf("ожидалась одна распознанная и одна пропущенная строка: %+v", draft)
	}
	expenses, err := store.ListExpenses(context.Background(), domain.ExpenseFilter{UserID: ptrUser(7)})
	if err != nil {
		t.Fatal(err)
	}
	if len(expenses.Items) != 0 {
		t.Fatalf("расходы = %d, ожидался 0", len(expenses.Items))
	}
}

func TestStatementPartial(t *testing.T) {
	if !StatementPartial(replyPartial + "\n✅ ...") {
		t.Fatal("частичный итог не распознан")
	}
	if StatementPartial(replyStatementSaved + "\n✅ ...") {
		t.Fatal("полный итог ошибочно частичный")
	}
	if StatementPartial(replyStatementUnreadable) {
		t.Fatal("нераспознанное ошибочно частичное")
	}
}
