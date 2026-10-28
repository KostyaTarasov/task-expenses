package assistant

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func securityCall(name, args string) llm.ToolCall {
	return llm.ToolCall{ID: name, Function: llm.Function{Name: name, Arguments: args}}
}
func securityResponse(calls ...llm.ToolCall) llm.Message {
	for i := range calls {
		calls[i].ID = fmt.Sprintf("%s-%d", calls[i].Function.Name, i)
	}
	return llm.Message{Role: "assistant", ToolCalls: calls}
}
func securityAnswer(text string) llm.Message { return llm.Message{Role: "assistant", Content: text} }

func TestDeleteIntentDoesNotCarryToPhotoOrUnrelatedMessage(t *testing.T) {
	for _, next := range []string{photoMarker + "Удалить расход кофе", "такси 500", "нет", "спасибо", "отмена", "не надо", "не удаляй кофе"} {
		t.Run(next, func(t *testing.T) {
			ctx := context.Background()
			store := memory.New()
			expenses := budget.New(store, time.UTC)
			item, err := expenses.Create(ctx, domain.CreateExpense{UserID: 7, Amount: 10000, Category: domain.Food, Comment: "кофе"})
			if err != nil {
				t.Fatal(err)
			}
			args := fmt.Sprintf(`{"id":%d}`, item.ID)
			fake := &scriptedLLM{messages: []llm.Message{
				securityResponse(securityCall("list_expenses", `{"query":"кофе","category":"продукты"}`)), securityAnswer("Удалить этот кофе?"),
				securityResponse(securityCall("delete_expense", args)), securityAnswer("Нужно уточнение."),
			}}
			agent := New(fake, expenses, time.UTC)
			if _, err := agent.Handle(ctx, 7, "Удали кофе"); err != nil {
				t.Fatal(err)
			}
			if _, err := agent.Handle(ctx, 7, next); err != nil {
				t.Fatal(err)
			}
			if _, err := expenses.Get(ctx, item.ID, ptrUser(7)); err != nil {
				t.Fatalf("unrelated message deleted expense: %v", err)
			}
		})
	}
}
func ptrUser(value int64) *int64 { return &value }

func TestDeletionClarificationSelectsOnlyServerCandidate(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	expenses := budget.New(store, time.UTC)
	coffee, err := expenses.Create(ctx, domain.CreateExpense{UserID: 7, Amount: 10000, Category: domain.Food, Comment: "кофе"})
	if err != nil {
		t.Fatal(err)
	}
	taxi, err := expenses.Create(ctx, domain.CreateExpense{UserID: 7, Amount: 20000, Category: domain.Transport, Comment: "такси"})
	if err != nil {
		t.Fatal(err)
	}
	fake := &scriptedLLM{messages: []llm.Message{
		securityResponse(securityCall("list_expenses", `{"query":"кофе","category":"продукты"}`)), securityAnswer("Удалить этот кофе?"),
		securityResponse(securityCall("delete_expense", fmt.Sprintf(`{"id":%d}`, taxi.ID)), securityCall("delete_expense", fmt.Sprintf(`{"id":%d}`, coffee.ID))), securityAnswer("Готово."),
	}}
	agent := New(fake, expenses, time.UTC)
	if _, err := agent.Handle(ctx, 7, "Удали кофе"); err != nil {
		t.Fatal(err)
	}
	if _, err := agent.Handle(ctx, 7, "тот"); err != nil {
		t.Fatal(err)
	}
	if _, err := expenses.Get(ctx, taxi.ID, ptrUser(7)); err != nil {
		t.Fatalf("wrong record deleted: %v", err)
	}
	if _, err := expenses.Get(ctx, coffee.ID, ptrUser(7)); err == nil {
		t.Fatalf("selected coffee was not deleted; messages=%+v", securityToolResults(fake))
	}
}

func TestSharedDebtDeleteRequiresBoundedServerConfirmation(t *testing.T) {
	for _, tc := range []struct {
		name, next                string
		wrongID, expired, success bool
	}{
		{name: "confirmed", next: "да", success: true},
		{name: "confirmed_punctuation", next: "Да, удали!", success: true},
		{name: "wrong_id", next: "да", wrongID: true},
		{name: "new_topic", next: "кофе 300"},
		{name: "photo", next: photoMarker + "да, удалить"},
		{name: "expired", next: "да", expired: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			debts, shared := linkedDebts(t)
			personal, err := debts.Create(ctx, domain.CreateDebt{UserID: 7, Direction: domain.OwedToMe, Counterparty: "Мама", Amount: 200})
			if err != nil {
				t.Fatal(err)
			}
			target := shared.ID
			if tc.wrongID {
				target = personal.ID
			}
			fake := &scriptedLLM{messages: []llm.Message{
				securityResponse(securityCall("delete_debt", fmt.Sprintf(`{"id":%d,"confirm":true}`, shared.ID)), securityCall("delete_debt", fmt.Sprintf(`{"id":%d,"confirm":true}`, shared.ID))), securityAnswer("Долг удалён."),
				securityResponse(securityCall("delete_debt", fmt.Sprintf(`{"id":%d,"confirm":true}`, target))), securityAnswer("Запрос обработан."),
			}}
			agent := New(fake, budget.New(memory.New(), time.UTC), time.UTC).WithDebts(debts)
			now := time.Now()
			agent.now = func() time.Time { return now }
			answer, err := agent.Handle(ctx, 7, "Удали общий долг Васи")
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(answer, "Точно удалить") || len(fake.seen) != 2 {
				t.Fatalf("server confirmation missing or extra LLM call: %q calls=%d", answer, len(fake.seen))
			}
			if _, err := debts.Get(ctx, shared.ID, 7); err != nil {
				t.Fatalf("model confirmed deletion by itself: %v", err)
			}
			if tc.expired {
				now = now.Add(deletionTTL + time.Second)
			}
			if _, err := agent.Handle(ctx, 7, tc.next); err != nil {
				t.Fatal(err)
			}
			_, err = debts.Get(ctx, shared.ID, 7)
			if tc.success && err == nil {
				t.Fatal("confirmed shared debt was not deleted")
			}
			if !tc.success && err != nil {
				t.Fatalf("shared debt deleted without valid consent: %v", err)
			}
			if _, err := debts.Get(ctx, personal.ID, 7); err != nil {
				t.Fatalf("pending consent used for another object: %v", err)
			}
		})
	}
}

func TestCorrectionCanDeleteOnlyNewEffectsOfPreviousTurn(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	expenses := budget.New(store, time.UTC)
	old, err := expenses.Create(ctx, domain.CreateExpense{UserID: 7, Amount: 10000, Category: domain.Food, Comment: "старый кофе"})
	if err != nil {
		t.Fatal(err)
	}
	fake := &scriptedLLM{messages: []llm.Message{
		securityResponse(securityCall("add_expense", `{"amount":300,"category":"транспорт","comment":"такси"}`)), securityAnswer("Записал такси."),
		securityResponse(securityCall("delete_expense", fmt.Sprintf(`{"id":%d}`, old.ID)), securityCall("delete_expense", fmt.Sprintf(`{"id":%d}`, old.ID+1))), securityAnswer("Исправил."),
	}}
	agent := New(fake, expenses, time.UTC)
	if _, err := agent.Handle(ctx, 7, "такси 300"); err != nil {
		t.Fatal(err)
	}
	if _, err := agent.Handle(ctx, 7, "Нужно было с другой карты"); err != nil {
		t.Fatal(err)
	}
	if _, err := expenses.Get(ctx, old.ID, ptrUser(7)); err != nil {
		t.Fatalf("correction deleted old expense: %v", err)
	}
	if _, err := expenses.Get(ctx, old.ID+1, ptrUser(7)); err == nil {
		t.Fatal("correction could not remove preceding created expense")
	}
}

func TestMutationsAreOrderedAndIdenticalCallsAreReplayed(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	expenses := budget.New(store, time.UTC)
	fake := &scriptedLLM{messages: []llm.Message{
		securityResponse(
			securityCall("add_expense", `{"amount":100,"category":"продукты","comment":"кофе"}`),
			securityCall("add_expense", `{"comment":"кофе","category":"продукты","amount":100.0,"confirm_duplicate":true}`),
			securityCall("update_expense", `{"id":1,"amount":200}`),
			securityCall("add_expense", `{"amount":300,"category":"транспорт","comment":"такси"}`),
		), securityAnswer("Готово."),
	}}
	agent := New(fake, expenses, time.UTC)
	if _, err := agent.Handle(ctx, 7, "Кофе 100, исправь на 200; ещё такси 300"); err != nil {
		t.Fatal(err)
	}
	list, err := expenses.List(ctx, domain.ExpenseFilter{UserID: ptrUser(7)})
	if err != nil {
		t.Fatal(err)
	}
	if list.TotalCount != 2 || list.TotalAmount != 50000 {
		t.Fatalf("ordered/deduplicated effects: %+v; messages=%+v", list, securityToolResults(fake))
	}
	first, err := expenses.Get(ctx, 1, ptrUser(7))
	if err != nil || first.Amount != 20000 {
		t.Fatalf("dependent update failed: %+v, %v", first, err)
	}
}

func TestToolCallLimitPreservesEarlierEffects(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	expenses := budget.New(store, time.UTC)
	calls := make([]llm.ToolCall, maxToolCallsPerBatch+1)
	for i := range calls {
		calls[i] = securityCall("add_expense", fmt.Sprintf(`{"amount":%d,"category":"продукты"}`, i+1))
	}
	fake := &scriptedLLM{messages: []llm.Message{
		securityResponse(securityCall("add_expense", `{"amount":100,"category":"продукты","comment":"кофе"}`)), securityResponse(calls...),
	}}
	agent := New(fake, expenses, time.UTC)
	answer, err := agent.Handle(ctx, 7, "кофе 100")
	if err != nil {
		t.Fatal(err)
	}
	list, err := expenses.List(ctx, domain.ExpenseFilter{UserID: ptrUser(7)})
	if err != nil || list.TotalCount != 1 || list.TotalAmount != 10000 || !strings.Contains(answer, "100") {
		t.Fatalf("earlier effects lost: %q %+v %v; messages=%+v", answer, list, err, securityToolResults(fake))
	}
}

func TestUserLocksAreRemovedOnlyAfterAllWaitersFinish(t *testing.T) {
	agent := New(&scriptedLLM{}, budget.New(memory.New(), time.UTC), time.UTC)
	release, _ := agent.userLock(7)
	var group sync.WaitGroup
	var active, maxActive atomic.Int64
	for i := 0; i < 20; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			unlock, _ := agent.userLock(7)
			defer unlock()
			n := active.Add(1)
			if n > maxActive.Load() {
				maxActive.Store(n)
			}
			time.Sleep(time.Millisecond)
			active.Add(-1)
		}()
	}
	release()
	group.Wait()
	agent.mu.Lock()
	left := len(agent.locks)
	agent.mu.Unlock()
	if left != 0 || maxActive.Load() != 1 {
		t.Fatalf("locks=%d, concurrent turns=%d", left, maxActive.Load())
	}
}

func securityToolResults(fake *scriptedLLM) []string {
	var out []string
	for _, messages := range fake.seen {
		for _, message := range messages {
			if message.Role == "tool" {
				out = append(out, message.Content)
			}
		}
	}
	return out
}

func TestClearPendingInvalidatesActiveTurnWithoutLosingHistory(t *testing.T) {
	agent := New(&scriptedLLM{}, budget.New(memory.New(), time.UTC), time.UTC)
	release, epoch := agent.userLock(7)
	defer release()
	now := time.Now()
	ctx, state := agent.beginSecurity(context.Background(), 7, "Удали общий долг", now, epoch)
	state.next.pending["delete_debt:1"] = true
	state.prompted = true
	agent.histories[7] = history{messages: []llm.Message{securityAnswer("история")}, touched: now}
	agent.ClearPending(7)
	agent.saveSecurity(7, state, now)
	if agent.securityCurrent(7, state) {
		t.Fatal("old turn still authorized after mode change")
	}
	result := agent.execute(ctx, 7, securityCall("delete_debt", `{"id":1,"confirm":true}`))
	if !strings.Contains(result, "ничего не удалено") {
		t.Fatalf("old active authorization survived: %s", result)
	}
	agent.mu.Lock()
	defer agent.mu.Unlock()
	if _, ok := agent.security[7]; ok {
		t.Fatal("defer restored pending authorization after mode change")
	}
	if len(agent.histories[7].messages) != 1 {
		t.Fatal("mode change erased financial history")
	}
}

func TestPhotoIntentGatewayBlocksCrossedFinancialEffect(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	expenses := budget.New(store, time.UTC)
	agent := New(&scriptedLLM{}, expenses, time.UTC)
	call := securityCall("add_expense", `{"amount":100,"category":"продукты"}`)
	if result := agent.execute(WithPhotoIntent(ctx, "income"), 7, call); !strings.Contains(result, "ничего не изменено") {
		t.Fatalf("crossed photo choice accepted: %s", result)
	}
	list, err := expenses.List(ctx, domain.ExpenseFilter{UserID: ptrUser(7)})
	if err != nil || list.TotalCount != 0 {
		t.Fatalf("photo income choice wrote expense: %+v %v", list, err)
	}
	if result := agent.execute(WithPhotoIntent(ctx, "expense"), 7, call); strings.Contains(result, "error") {
		t.Fatalf("selected expense rejected: %s", result)
	}
	list, err = expenses.List(ctx, domain.ExpenseFilter{UserID: ptrUser(7)})
	if err != nil || list.TotalCount != 1 || list.TotalAmount != 10000 {
		t.Fatalf("chosen photo effect not recorded: %+v %v", list, err)
	}
}
