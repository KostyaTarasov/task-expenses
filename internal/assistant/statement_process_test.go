package assistant

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func statementCtx(text string) context.Context {
	ctx, _ := llm.WithUsage(context.Background())
	return ctx
}

func TestProcessStatementTwoPhaseSavesEverythingOnce(t *testing.T) {
	store := memory.New()
	args := `{"operations":[` +
		`{"tool":"add_expense","args":{"amount":50,"category":"транспорт","comment":"Метро","spent_at":"2026-11-28"}},` +
		`{"tool":"add_expense","args":{"amount":50,"category":"транспорт","comment":"Метро","spent_at":"2026-11-28"}},` +
		`{"tool":"add_income","args":{"amount":100,"category":"прочее","comment":"Возврат","received_at":"2026-11-29"}}` +
		`],"skipped":[{"line":"…… обрезано","reason":"не читается сумма"}]}`
	fake := &scriptedLLM{messages: []llm.Message{{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "1", Function: llm.Function{Name: statementRowsToolName, Arguments: args}}}}}}
	a := New(fake, budget.New(store, time.UTC), time.UTC)

	text := "Запиши операции из выписки по фото.\n\n📷 С фото переписано:\n28.11, Метро, 50, списание"
	reply, err := a.ProcessStatement(statementCtx(text), 7, text, func(time.Duration) {})
	if err != nil {
		t.Fatal(err)
	}
	expenses, err := store.ListExpenses(context.Background(), domain.ExpenseFilter{UserID: ptrUser(7)})
	if err != nil {
		t.Fatal(err)
	}
	if len(expenses.Items) != 2 {
		t.Fatalf("расходы = %d, ожидалось 2 (две одинаковые строки): %+v", len(expenses.Items), expenses.Items)
	}
	incomes, err := store.ListIncomes(context.Background(), domain.IncomeFilter{UserID: ptrUser(7)})
	if err != nil {
		t.Fatal(err)
	}
	if len(incomes.Items) != 1 {
		t.Fatalf("доходы = %d, ожидался 1", len(incomes.Items))
	}
	if !strings.HasPrefix(reply, replyStatementSaved) {
		t.Fatalf("ожидался итог сохранённого, получено: %q", reply)
	}
	if !strings.Contains(reply, "Пропущено") || !strings.Contains(reply, "не читается сумма") {
		t.Fatalf("пропущенная строка не показана: %q", reply)
	}
	if len(fake.seen) != 1 {
		t.Fatalf("вызовов модели = %d, ожидался один (фаза извлечения)", len(fake.seen))
	}
}

func TestProcessStatementNothingSavedWhenExtractionFails(t *testing.T) {
	store := memory.New()
	fake := &scriptedLLM{messages: []llm.Message{{Role: "assistant", Content: "Нужны уточнения"}}}
	a := New(fake, budget.New(store, time.UTC), time.UTC)

	reply, err := a.ProcessStatement(statementCtx("выписка"), 7, "Запиши операции из выписки по фото."+photoMarker+"1.12, Кафе, 100, списание", func(time.Duration) {})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(reply, "Ничего не записано") {
		t.Fatalf("ожидалось явное «ничего не записано», получено: %q", reply)
	}
	expenses, err := store.ListExpenses(context.Background(), domain.ExpenseFilter{UserID: ptrUser(7)})
	if err != nil {
		t.Fatal(err)
	}
	if len(expenses.Items) != 0 {
		t.Fatalf("при сбое извлечения записано %d расходов", len(expenses.Items))
	}
}

func TestProcessStatementWaitsAndNotifiesOnRateLimit(t *testing.T) {
	store := memory.New()
	ok := llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "1", Function: llm.Function{Name: statementRowsToolName, Arguments: `{"operations":[]}`}}}}
	fake := &retryOnceLLM{err: &llm.RateLimitError{RetryAfter: time.Second, Details: "429"}, then: ok}
	a := New(fake, budget.New(store, time.UTC), time.UTC)

	var waits []time.Duration
	started := time.Now()
	reply, err := a.ProcessStatement(statementCtx("выписка"), 7, "Запиши операции из выписки по фото."+photoMarker+"x", func(d time.Duration) { waits = append(waits, d) })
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
	if !strings.Contains(reply, "Ничего не записано") {
		t.Fatalf("ожидалось явное сообщение, получено %q", reply)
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

func TestProcessStatementOCRFailedMarksPartial(t *testing.T) {
	store := memory.New()
	args := `{"operations":[{"tool":"add_expense","args":{"amount":50,"category":"транспорт","comment":"Метро","spent_at":"2026-11-28"}}]}`
	fake := &scriptedLLM{messages: []llm.Message{{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "1", Function: llm.Function{Name: statementRowsToolName, Arguments: args}}}}}}
	a := New(fake, budget.New(store, time.UTC), time.UTC)

	ctx := WithOCRFailed(statementCtx("выписка"), 1)
	reply, err := a.ProcessStatement(ctx, 7, "Запиши операции из выписки по фото."+photoMarker+"28.11, Метро, 50, списание", func(time.Duration) {})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(reply, replyPartial) {
		t.Fatalf("ожидался replyPartial при отвале OCR, получено %q", reply)
	}
	if !strings.Contains(reply, "Не удалось распознать скриншотов: 1") {
		t.Fatalf("не указано число нераспознанных скринов: %q", reply)
	}
	expenses, err := store.ListExpenses(context.Background(), domain.ExpenseFilter{UserID: ptrUser(7)})
	if err != nil {
		t.Fatal(err)
	}
	if len(expenses.Items) != 1 {
		t.Fatalf("расходы = %d, ожидался 1", len(expenses.Items))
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
