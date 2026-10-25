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
	if len(createdIDs) != 1 {
		t.Fatalf("created debt IDs = %v", createdIDs)
	}
	created, err := debts.Get(context.Background(), createdIDs[0], 7)
	if err != nil || created.Remaining != 500000 || created.DueAt == nil || created.DueAt.Format("2006-01-02") != "2026-11-15" {
		t.Fatalf("created = %+v, err = %v", created, err)
	}
	id := created.ID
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

func linkedDebts(t *testing.T) (*debt.Service, domain.Debt) {
	t.Helper()
	ctx := context.Background()
	store := memory.New()
	for id, name := range map[int64]string{7: "Константин", 8: "Вася Петров"} {
		if err := store.UpsertUser(ctx, id, name); err != nil {
			t.Fatal(err)
		}
	}
	debts := debt.New(store, time.UTC)
	shared, err := debts.Create(ctx, domain.CreateDebt{UserID: 7, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := debts.InviteUser(ctx, shared.ID, 7, 8); err != nil {
		t.Fatal(err)
	}
	if _, err := debts.Accept(ctx, shared.ID, 8, false); err != nil {
		t.Fatal(err)
	}
	return debts, shared
}

func TestDebtsPromptDoesNotAskAboutAnotherDebt(t *testing.T) {
	if !strings.Contains(debtsPrompt, "не переспрашивай, нужен ли ещё один, — сразу вызывай add_debt") {
		t.Fatal("debts prompt lets the model ask before every additional debt")
	}
}

func TestDeletingSharedDebtAsksFirst(t *testing.T) {
	debts, shared := linkedDebts(t)
	a := New(&scriptedLLM{}, budget.New(&memoryRepo{}, time.UTC), time.UTC).WithDebts(debts)
	result := a.deleteDebt(context.Background(), 7, fmt.Sprintf(`{"id":%d}`, shared.ID))
	if !strings.Contains(result, `"needs_confirmation":true`) || !strings.Contains(result, `"account":"Вася Петров"`) {
		t.Fatalf("result = %s", result)
	}
	calls := []llm.ToolCall{{Function: llm.Function{Name: "delete_debt"}}}
	if done := completedWrites(calls, []llm.Message{{Content: result}}); len(done) != 0 {
		t.Fatalf("unconfirmed deletion reported as done: %v", done)
	}
	if _, err := debts.Get(context.Background(), shared.ID, 8); err != nil {
		t.Fatalf("deleted without confirmation: %v", err)
	}
	if result := a.deleteDebt(context.Background(), 7, fmt.Sprintf(`{"id":%d,"confirm":true}`, shared.ID)); !strings.Contains(result, `"deleted":true`) {
		t.Fatalf("confirmed deletion = %s", result)
	}
	own, err := debts.Create(context.Background(), domain.CreateDebt{UserID: 7, Direction: domain.IOwe, Counterparty: "Мама", Amount: 100})
	if err != nil {
		t.Fatal(err)
	}
	if result := a.deleteDebt(context.Background(), 7, fmt.Sprintf(`{"id":%d}`, own.ID)); !strings.Contains(result, `"deleted":true`) {
		t.Fatalf("personal debt deletion = %s", result)
	}
}

func TestSameNameAsksWhichPersonBeforeSendingAnything(t *testing.T) {
	debts, shared := linkedDebts(t)
	a := New(&scriptedLLM{}, budget.New(&memoryRepo{}, time.UTC), time.UTC).WithDebts(debts)
	ctx := context.Background()
	result := a.addDebt(ctx, 7, `{"direction":"i_owe","counterparty":"Вася","amount":3000}`)
	if !strings.Contains(result, `"needs_confirmation":true`) || !strings.Contains(result, `"account":"Вася Петров"`) || !strings.Contains(result, "same_person") {
		t.Fatalf("result = %s", result)
	}
	calls := []llm.ToolCall{{Function: llm.Function{Name: "add_debt"}}}
	if ids := successfulDebtIDs(calls, []llm.Message{{Content: result}}); len(ids) != 0 {
		t.Fatalf("contact button offered for nothing: %v", ids)
	}
	if theirs, err := debts.List(ctx, domain.DebtFilter{UserID: 8}); err != nil || len(theirs.SettlementRequests) != 0 {
		t.Fatalf("request sent before the answer: %+v, err = %v", theirs, err)
	}
	separate := a.addDebt(ctx, 7, `{"direction":"i_owe","counterparty":"Вася","amount":3000,"same_person":false}`)
	if strings.Contains(separate, "error") || strings.Contains(separate, `"settlement_request":{`) {
		t.Fatalf("separate = %s", separate)
	}
	if theirs, err := debts.List(ctx, domain.DebtFilter{UserID: 8}); err != nil || len(theirs.SettlementRequests) != 0 || len(theirs.Items) != 1 || theirs.Items[0].ID != shared.ID {
		t.Fatalf("other person affected by a separate debt: %+v, err = %v", theirs, err)
	}
	same := a.addDebt(ctx, 7, `{"direction":"owed_to_me","counterparty":"Вася","amount":1000,"same_person":true}`)
	if !strings.Contains(same, `"settlement_request":{`) {
		t.Fatalf("same person = %s", same)
	}
}

func TestStatedDirection(t *testing.T) {
	for text, want := range map[string]domain.DebtDirection{
		"Мне должен сарибекян 16.25 лари за чизкейк": domain.OwedToMe,
		"Вася мне должен 5000":                       domain.OwedToMe,
		"Света должна мне 500":                       domain.OwedToMe,
		"дал Васе в долг 5000":                       domain.OwedToMe,
		"одолжил Пете 1000":                          domain.OwedToMe,
		"я должен Пете 2000":                         domain.IOwe,
		"я должна Свете 500":                         domain.IOwe,
		"занял у мамы 3000":                          domain.IOwe,
		"взял взаймы у брата 10к":                    domain.IOwe,
		"одолжил у Пети 1000":                        domain.IOwe,
	} {
		if got, ok := statedDirection(text); !ok || got != want {
			t.Fatalf("%q = %q, %v; want %q", text, got, ok, want)
		}
	}
	for _, text := range []string{"Новый", "кофе 300", "я должен Пете 100, а Вася мне должен 200", "кто мне должник?"} {
		if got, ok := statedDirection(text); ok {
			t.Fatalf("%q = %q; want no direction", text, got)
		}
	}
}

func TestDebtDirectionFollowsUserWordsAfterClarification(t *testing.T) {
	debts := debt.New(memory.New(), time.UTC)
	fake := &scriptedLLM{messages: []llm.Message{
		{Role: "assistant", Content: "Это новый долг?"},
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "1", Function: llm.Function{Name: "add_debt", Arguments: `{"direction":"i_owe","counterparty":"Сарибекян","amount":16.25,"currency":"RUB"}`}}}},
		{Role: "assistant", Content: "Отправьте долг кнопками внизу."},
	}}
	a := New(fake, budget.New(&memoryRepo{}, time.UTC), time.UTC).WithDebts(debts)
	ctx := context.Background()
	if _, err := a.Handle(ctx, 7, "Мне должен сарибекян 16.25 за чизкейк"); err != nil {
		t.Fatal(err)
	}
	_, ids, err := a.HandleWithEffects(ctx, 7, "Новый")
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 {
		t.Fatalf("created debt IDs = %v", ids)
	}
	d, err := debts.Get(ctx, ids[0], 7)
	if err != nil {
		t.Fatal(err)
	}
	if d.Direction != domain.OwedToMe {
		t.Fatalf("direction = %q; want owed_to_me", d.Direction)
	}
}

func TestSplitBillRecordsOwnShareAndDebts(t *testing.T) {
	store := memory.New()
	debts := debt.New(store, time.UTC)
	expenses := budget.New(store, time.UTC)
	a := New(&scriptedLLM{}, expenses, time.UTC).WithDebts(debts)
	ctx := context.Background()
	result := a.splitBill(ctx, 7, `{"total":281,"people":3,"category":"транспорт","comment":"такси"}`)
	if strings.Contains(result, `"error"`) || !strings.Contains(result, `"share":93.67`) || !strings.Contains(result, `"own_share":93.66`) {
		t.Fatalf("result = %s", result)
	}
	calls := []llm.ToolCall{{Function: llm.Function{Name: "split_bill"}}}
	if ids := successfulDebtIDs(calls, []llm.Message{{Content: result}}); len(ids) != 2 {
		t.Fatalf("debts to send = %v", ids)
	}
	if done := completedWrites(calls, []llm.Message{{Content: result}}); len(done) != 1 || !strings.Contains(done[0], "93.66") {
		t.Fatalf("done = %v", done)
	}
	userID := int64(7)
	spent, err := store.ListExpenses(ctx, domain.ExpenseFilter{UserID: &userID})
	if err != nil || spent.TotalCount != 1 || spent.Items[0].Amount != 9366 {
		t.Fatalf("expenses = %+v, err = %v", spent.Items, err)
	}
	all, err := store.ListDebts(ctx, domain.DebtFilter{UserID: 7, IncludeClosed: true})
	if err != nil || len(all) != 2 || all[0].Counterparty != "Участник 1" || all[1].Counterparty != "Участник 2" || all[0].Amount != 9367 {
		t.Fatalf("debts = %+v, err = %v", all, err)
	}
}

func TestSplitBillRollsBackWhenAShareFails(t *testing.T) {
	store := memory.New()
	debts := debt.New(store, time.UTC)
	a := New(&scriptedLLM{}, budget.New(store, time.UTC), time.UTC).WithDebts(debts)
	ctx := context.Background()
	tooLong := strings.Repeat("я", 80)
	result := a.splitBill(ctx, 7, `{"total":300,"people":3,"category":"транспорт","names":["Вася","`+tooLong+`"]}`)
	if !strings.Contains(result, `"error"`) {
		t.Fatalf("result = %s", result)
	}
	userID := int64(7)
	spent, err := store.ListExpenses(ctx, domain.ExpenseFilter{UserID: &userID})
	if err != nil || spent.TotalCount != 0 {
		t.Fatalf("expense left after failed split: %+v, err = %v", spent.Items, err)
	}
	if left, err := store.ListDebts(ctx, domain.DebtFilter{UserID: 7, IncludeClosed: true}); err != nil || len(left) != 0 {
		t.Fatalf("debts left after failed split: %+v, err = %v", left, err)
	}
	for _, raw := range []string{
		`{"total":300,"people":3,"category":"транспорт","names":["Вася"]}`,
		`{"total":300,"people":1,"category":"транспорт"}`,
		`{"total":300,"people":11,"category":"транспорт"}`,
	} {
		if result := a.splitBill(ctx, 7, raw); !strings.Contains(result, `"error"`) {
			t.Fatalf("%s: result = %s", raw, result)
		}
	}
	if spent, _ := store.ListExpenses(ctx, domain.ExpenseFilter{UserID: &userID}); spent.TotalCount != 0 {
		t.Fatalf("invalid split wrote an expense: %+v", spent.Items)
	}
}

func TestSplitMessagesGetDebtTools(t *testing.T) {
	for _, text := range []string{"заказал такси за 28.1 лари на троих", "ужин 6000, делим пополам", "скинулись на пиццу поровну"} {
		if !mentionsDebts(text) {
			t.Fatalf("%q lost split tools", text)
		}
	}
}
