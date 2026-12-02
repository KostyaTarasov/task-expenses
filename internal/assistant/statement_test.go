package assistant

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/invest"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestStatementSkipsDepositInterestOnlyWithTrackedDeposit(t *testing.T) {
	for name, tc := range map[string]struct {
		deposits []domain.Deposit
		saved    bool
	}{
		"вклад заведён":      {deposits: []domain.Deposit{{ID: 1, UserID: 7}}, saved: false},
		"вклада в учёте нет": {saved: true},
	} {
		store := memory.New()
		a := New(&scriptedLLM{}, budget.New(store, time.UTC), time.UTC).WithInvestments(invest.New(&agentInvestRepo{deposits: tc.deposits}, usdQuotes{}, time.Hour, time.UTC))
		ctx := WithPhotoIntent(withUserText(context.Background(), "выписка"), "statement")
		result := a.addIncome(ctx, 7, `{"amount":500,"category":"проценты по вкладам"}`)
		list, err := a.expenses.ListIncomes(ctx, domain.IncomeFilter{UserID: ptrUser(7)})
		if err != nil {
			t.Fatal(err)
		}
		if saved := len(list.Items) == 1; saved != tc.saved {
			t.Fatalf("%s: записан=%v, ожидалось %v: %s", name, saved, tc.saved, result)
		}
	}
}

func TestStatementAgentRecordsIdenticalToolCalls(t *testing.T) {
	store := memory.New()
	call := llm.ToolCall{ID: "1", Function: llm.Function{Name: "add_expense", Arguments: `{"amount":50,"category":"транспорт","comment":"Метро"}`}}
	second := call
	second.ID = "2"
	fake := &scriptedLLM{messages: []llm.Message{
		{Role: "assistant", ToolCalls: []llm.ToolCall{call}},
		{Role: "assistant", ToolCalls: []llm.ToolCall{second}},
		{Role: "assistant", Content: "Готово"},
	}}
	a := New(fake, budget.New(store, time.UTC), time.UTC)
	ctx := WithPhotoIntent(withUserText(context.Background(), "выписка"), "statement")
	if _, _, err := a.HandleWithEffects(ctx, 7, "выписка"); err != nil {
		t.Fatal(err)
	}
	list, err := store.ListExpenses(ctx, domain.ExpenseFilter{UserID: ptrUser(7)})
	if err != nil || len(list.Items) != 2 {
		t.Fatalf("расходы = %+v, %v", list.Items, err)
	}
}

func TestStatementUsesStatementClient(t *testing.T) {
	store := memory.New()
	normal := &scriptedLLM{messages: []llm.Message{{Role: "assistant", Content: "ok"}}}
	statement := &scriptedLLM{messages: []llm.Message{{Role: "assistant", Content: "ok"}}}
	a := New(normal, budget.New(store, time.UTC), time.UTC).WithStatementClient(statement)
	ctx := WithPhotoIntent(withUserText(context.Background(), "выписка"), "statement")
	if _, _, err := a.HandleWithEffects(ctx, 7, "выписка"); err != nil {
		t.Fatal(err)
	}
	if len(statement.seen) != 1 || len(normal.seen) != 0 {
		t.Fatalf("statement calls=%d normal calls=%d", len(statement.seen), len(normal.seen))
	}
}

func TestStatementWithoutOverlap(t *testing.T) {
	screen := func(lines ...string) string {
		return "Запиши операции из выписки по фото." + photoMarker + strings.Join(lines, "\n")
	}
	cases := map[string]struct{ previous, current, want string }{
		"первый скрин":         {"", screen("29.11, Метро, 50 ₽, списание"), screen("29.11, Метро, 50 ₽, списание")},
		"без перекрытия":       {screen("29.11, Кафе, 300 ₽, списание"), screen("28.11, Аптека, 120 ₽, списание"), screen("28.11, Аптека, 120 ₽, списание")},
		"хвост сверху":         {screen("29.11, Кафе, 300 ₽, списание", "29.11, Метро, 50 ₽, списание", "29.11, Метро, 50 ₽, списание"), screen("29.11, метро 50₽ списание", "29.11, Метро, 50 ₽, списание", "28.11, Аптека, 120 ₽, списание"), screen("28.11, Аптека, 120 ₽, списание")},
		"листали вверх":        {screen("28.11, Аптека, 120 ₽, списание", "27.11, Такси, 400 ₽, списание"), screen("29.11, Кафе, 300 ₽, списание", "28.11, Аптека, 120 ₽, списание"), screen("29.11, Кафе, 300 ₽, списание")},
		"повтор внутри скрина": {screen("27.11, Такси, 400 ₽, списание"), screen("29.11, Метро, 50 ₽, списание", "29.11, Метро, 50 ₽, списание"), screen("29.11, Метро, 50 ₽, списание", "29.11, Метро, 50 ₽, списание")},
		"тот же скрин":         {screen("29.11, Метро, 50 ₽, списание"), screen("29.11, Метро, 50 ₽, списание"), ""},
	}
	for name, tc := range cases {
		if got := StatementWithoutOverlap(tc.previous, tc.current); got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}

func TestCombineStatementPhotosDeduplicatesAdjacentScreensAndResetsAfterFailure(t *testing.T) {
	screen := func(lines ...string) string {
		return "Запиши операции из выписки по фото." + photoMarker + strings.Join(lines, "\n")
	}
	first := screen("29.11, SPAR, 1.15 GEL, списание", "29.11, Метро, 1 GEL, списание")
	second := screen("29.11, Метро, 1 GEL, списание", "28.11, Glovo, 118.83 GEL, списание")
	afterFailure := screen("29.11, Метро, 1 GEL, списание")
	want := strings.Join([]string{first, screen("28.11, Glovo, 118.83 GEL, списание"), afterFailure}, "\n")
	if got := CombineStatementPhotos([]string{first, second, "", afterFailure}); got != want {
		t.Fatalf("combined photos = %q, want %q", got, want)
	}
}

func TestStatementRecordsIdenticalOperations(t *testing.T) {
	store := memory.New()
	a := New(&scriptedLLM{}, budget.New(store, time.UTC), time.UTC)
	ctx := WithPhotoIntent(withUserText(context.Background(), "выписка"), "statement")
	for range 2 {
		if result := a.add(ctx, 7, `{"amount":50,"category":"транспорт","comment":"Метро"}`); !strings.Contains(result, `"id"`) {
			t.Fatalf("поездка не записана: %s", result)
		}
	}
	list, err := store.ListExpenses(ctx, domain.ExpenseFilter{UserID: ptrUser(7)})
	if err != nil || len(list.Items) != 2 {
		t.Fatalf("расходы = %+v, %v", list.Items, err)
	}
}

func TestStatementReportsOnlyConfirmedWritesWhenModelOverclaims(t *testing.T) {
	store := memory.New()
	const ops = 8
	var saved []llm.ToolCall
	var claims []string
	for i := 0; i < ops; i++ {
		amount := strconv.Itoa(i + 1)
		call := llm.ToolCall{ID: amount, Function: llm.Function{Name: "add_expense", Arguments: `{"amount":` + amount + `,"category":"транспорт","comment":"Метро ` + amount + `","spent_at":"2026-11-28"}`}}
		if i < 3 {
			saved = append(saved, call)
		}
		claims = append(claims, "записано 999.00 GEL")
	}
	content := strings.Join(claims, "\n")
	fake := &scriptedLLM{messages: []llm.Message{
		{Role: "assistant", ToolCalls: saved},
		{Role: "assistant", Content: content},
		{Role: "assistant", Content: "Готово"},
	}}
	a := New(fake, budget.New(store, time.UTC), time.UTC)
	ctx := WithPhotoIntent(withUserText(context.Background(), "выписка"), "statement")
	reply, _, err := a.HandleWithEffects(ctx, 7, "выписка")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(reply, replyPartial) || strings.Count(reply, "✅ записан расход ") != 3 || !strings.Contains(reply, "«транспорт» — Метро 1") || !strings.Contains(reply, "Метро 3 за 2026-11-28") || strings.Contains(reply, "999.00") || strings.Contains(reply, "Метро 8") {
		t.Fatalf("сводка не совпадает с сохранёнными операциями: %s", reply)
	}
	if len(fake.seen) != 2 {
		t.Fatalf("неожиданный повторный вызов модели: %d", len(fake.seen))
	}
	list, err := store.ListExpenses(ctx, domain.ExpenseFilter{UserID: ptrUser(7)})
	if err != nil || len(list.Items) != 3 {
		t.Fatalf("расходы = %d, ожидалось 3 подтверждённых, err = %v", len(list.Items), err)
	}
}

func TestStatementSummarizesAllConfirmedWrites(t *testing.T) {
	store := memory.New()
	const ops = 8
	var msgs []llm.Message
	for i := 0; i < ops; i++ {
		amount := strconv.Itoa(i + 1)
		msgs = append(msgs, llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: amount, Function: llm.Function{Name: "add_expense", Arguments: `{"amount":` + amount + `,"category":"транспорт","comment":"Метро ` + amount + `"}`}}}})
	}
	msgs = append(msgs, llm.Message{Role: "assistant", Content: "Готово"})
	a := New(&scriptedLLM{messages: msgs}, budget.New(store, time.UTC), time.UTC)
	ctx := WithPhotoIntent(withUserText(context.Background(), "выписка"), "statement")
	reply, _, err := a.HandleWithEffects(ctx, 7, "выписка")
	if err != nil || !strings.HasPrefix(reply, replyStatementSaved) || strings.Count(reply, "✅ записан расход ") != ops || !strings.Contains(reply, "«транспорт» — Метро 8") {
		t.Fatalf("ответ = %q, err = %v", reply, err)
	}
	list, err := store.ListExpenses(ctx, domain.ExpenseFilter{UserID: ptrUser(7)})
	if err != nil || len(list.Items) != ops {
		t.Fatalf("расходы = %d, ожидалось %d, err = %v", len(list.Items), ops, err)
	}
}

func TestStatementReportsFailedWritesAsPartial(t *testing.T) {
	store := memory.New()
	call := func(id, args string) llm.ToolCall {
		return llm.ToolCall{ID: id, Function: llm.Function{Name: "add_expense", Arguments: args}}
	}
	fake := &scriptedLLM{messages: []llm.Message{
		{Role: "assistant", ToolCalls: []llm.ToolCall{call("saved", `{"amount":1,"category":"транспорт","comment":"Метро"}`), call("failed", `{}`)}},
		{Role: "assistant", Content: "Готово"},
	}}
	a := New(fake, budget.New(store, time.UTC), time.UTC)
	ctx := WithPhotoIntent(withUserText(context.Background(), "выписка"), "statement")
	reply, _, err := a.HandleWithEffects(ctx, 7, "выписка")
	if err != nil || !strings.HasPrefix(reply, replyPartial) || !strings.Contains(reply, "дождись ответов по ним") || strings.Count(reply, "✅ записан расход ") != 1 {
		t.Fatalf("ответ = %q, err = %v", reply, err)
	}
}
