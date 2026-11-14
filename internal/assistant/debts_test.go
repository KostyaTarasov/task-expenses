package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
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
	for _, text := range []string{"одолжил Пете 1000", "взял взаймы у брата 10к", "Петя отдаст долг 15-го", "мама вернёт в пятницу", "я должна Свете 500", "Иван отдал 300", "Володя скинул 54,38"} {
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

func TestIncomeFromDebtorIsRefused(t *testing.T) {
	store := memory.New()
	debts := debt.New(store, time.UTC)
	ctx := context.Background()
	if _, err := debts.Create(ctx, domain.CreateDebt{UserID: 7, Direction: domain.OwedToMe, Counterparty: "Иван", Amount: 50000, Currency: "RUB", LentAt: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)}); err != nil {
		t.Fatal(err)
	}
	a := New(&scriptedLLM{}, budget.New(store, time.UTC), time.UTC).WithDebts(debts)
	if result := a.listDebts(ctx, 7, `{}`); !strings.Contains(result, `"unsent":[{"amount":500.00,"counterparty":"Иван"`) {
		t.Fatalf("unsent debt hidden from the model: %s", result)
	}
	if result := a.addIncome(withUserText(ctx, "Иван отдал 300"), 7, `{"amount":300,"category":"прочее"}`); !strings.Contains(result, "repay_debt") {
		t.Fatalf("income from debtor saved: %s", result)
	}
	for text, amount := range map[string]string{"Пётр отдал 300": "300", "это доход": "301"} {
		if result := a.addIncome(withUserText(ctx, text), 7, `{"amount":`+amount+`,"category":"прочее"}`); strings.Contains(result, "error") {
			t.Fatalf("%q: %s", text, result)
		}
	}
	if result := a.addIncome(withUserText(ctx, "Иван отдал 300"), 8, `{"amount":300,"category":"прочее"}`); strings.Contains(result, "error") {
		t.Fatalf("other user's debtor blocked income: %s", result)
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

func TestSavedNotificationFailureIsCountedAsCompletedWrite(t *testing.T) {
	result := toolError(fmt.Errorf("%w: telegram unavailable", domain.ErrSavedButUndelivered))
	if !strings.Contains(result, `"saved":true`) || strings.Contains(result, `"error"`) {
		t.Fatalf("tool result = %s", result)
	}
	if done := completedWrites([]llm.ToolCall{{Function: llm.Function{Name: "update_debt"}}}, []llm.Message{{Content: result}}); len(done) != 1 || !strings.Contains(done[0], "уведомление") {
		t.Fatalf("completed writes = %v", done)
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
	if strings.Contains(same, "error") || strings.Contains(same, `"settlement_request":{`) || !strings.Contains(same, `"status":"pending"`) {
		t.Fatalf("same person = %s", same)
	}
	if ids := successfulDebtIDs(calls, []llm.Message{{Content: same}}); len(ids) != 0 {
		t.Fatalf("already invited debt offered for sending again: %v", ids)
	}
	if done := completedWrites(calls, []llm.Message{{Content: same}}); len(done) != 1 || !strings.HasPrefix(done[0], "ждёт подтверждения отдельный долг") {
		t.Fatalf("pending debt described as confirmed: %v", done)
	}
	if theirs, err := debts.List(ctx, domain.DebtFilter{UserID: 8}); err != nil ||
		len(theirs.Items) != 1 || theirs.Items[0].ID != shared.ID ||
		len(theirs.Invites) != 1 || theirs.Invites[0].Amount != 100000 || len(theirs.SettlementRequests) != 0 {
		t.Fatalf("recipient = %+v, err = %v", theirs, err)
	}
}

func TestAddingDebtsForTwoKnownPeopleDoesNotMergeOrAddModelCalls(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	debts := debt.New(store, time.UTC)
	for id, name := range map[int64]string{1: "Константин", 2: "Самвел", 3: "Володя"} {
		if err := store.UpsertUser(ctx, id, name); err != nil {
			t.Fatal(err)
		}
	}
	for _, in := range []struct {
		partner   int64
		name      string
		direction domain.DebtDirection
		amount    domain.Money
	}{
		{2, "Самвел", domain.OwedToMe, 10000},
		{2, "Самвел", domain.IOwe, 2000},
		{3, "Володя", domain.OwedToMe, 401},
	} {
		separate := false
		d, err := debts.Create(ctx, domain.CreateDebt{
			UserID: 1, Counterparty: in.name, Direction: in.direction, Amount: in.amount, SamePerson: &separate,
		})
		if err != nil {
			t.Fatal(err)
		}
		partner := in.partner
		if _, err := store.SetDebtInvite(ctx, d.ID, 1, domain.DebtInvite{InviteeID: &partner}); err != nil {
			t.Fatal(err)
		}
		if _, err := store.AcceptDebtInvite(ctx, d.ID, in.partner, false); err != nil {
			t.Fatal(err)
		}
	}
	fake := &scriptedLLM{messages: []llm.Message{
		{Role: "assistant", ToolCalls: []llm.ToolCall{
			{ID: "1", Function: llm.Function{Name: "add_debt", Arguments: `{"direction":"owed_to_me","counterparty":"Самвел","amount":5,"same_person":true}`}},
			{ID: "2", Function: llm.Function{Name: "add_debt", Arguments: `{"direction":"owed_to_me","counterparty":"Володя","amount":5,"same_person":true}`}},
		}},
		{Role: "assistant", Content: "Два новых отдельных долга ждут подтверждения."},
	}}
	a := New(fake, budget.New(&memoryRepo{}, time.UTC), time.UTC).WithDebts(debts)
	_, ids, err := a.HandleWithEffects(ctx, 1, "Да, это те же Самвел и Володя, мне должны по 5 рублей")
	if err != nil || len(ids) != 0 || len(fake.seen) != 2 {
		t.Fatalf("err = %v, repeat invitations = %v, LLM calls = %d", err, ids, len(fake.seen))
	}
	mine, err := debts.List(ctx, domain.DebtFilter{UserID: 1})
	if err != nil || len(mine.Items) != 3 || len(mine.Outgoing) != 2 ||
		len(mine.SettlementRequests) != 0 || mine.OwedToMe != 10401 || mine.IOwe != 2000 {
		t.Fatalf("old debts changed: %+v, err = %v", mine, err)
	}
	for _, partner := range []int64{2, 3} {
		incoming, err := debts.List(ctx, domain.DebtFilter{UserID: partner})
		if err != nil || len(incoming.Invites) != 1 || incoming.Invites[0].Amount != 500 ||
			incoming.Invites[0].Direction != domain.IOwe || len(incoming.SettlementRequests) != 0 {
			t.Fatalf("recipient %d: %+v, err = %v", partner, incoming, err)
		}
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
	if strings.Contains(result, `"error"`) || !strings.Contains(result, `"shares":[93.67,93.67]`) || !strings.Contains(result, `"own_share":93.66`) {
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
	// Такая же доля «Участник 2», уже отправленная минуту назад, — дубль: второй долг не запишется.
	earlier, err := debts.Create(ctx, domain.CreateDebt{UserID: 7, Direction: domain.OwedToMe, Counterparty: domain.SplitPlaceholder(2), Amount: 10000})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := debts.CreateInvite(ctx, earlier.ID, 7); err != nil {
		t.Fatal(err)
	}
	result := a.splitBill(ctx, 7, `{"total":300,"people":3,"category":"транспорт"}`)
	if !strings.Contains(result, `"error"`) {
		t.Fatalf("result = %s", result)
	}
	userID := int64(7)
	spent, err := store.ListExpenses(ctx, domain.ExpenseFilter{UserID: &userID})
	if err != nil || spent.TotalCount != 0 {
		t.Fatalf("expense left after failed split: %+v, err = %v", spent.Items, err)
	}
	if left, err := store.ListDebts(ctx, domain.DebtFilter{UserID: 7, IncludeClosed: true}); err != nil || len(left) != 1 || left[0].ID != earlier.ID {
		t.Fatalf("debts left after failed split: %+v, err = %v", left, err)
	}
	for _, raw := range []string{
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

// gelAccounts — у пользователя 7 есть счёт в лари; остальные методы счетов тестам не нужны.
type gelAccounts struct{ budget.AccountRepository }

func (gelAccounts) ListAccounts(_ context.Context, userID *int64) ([]domain.AccountTotals, error) {
	if userID == nil || *userID != 7 {
		return nil, nil
	}
	return []domain.AccountTotals{{Account: domain.Account{ID: 1, UserID: 7, Name: "BOG", Currency: "GEL"}}}, nil
}

func TestCurrencyIsAskedWhenUserHasForeignAccounts(t *testing.T) {
	a := New(&scriptedLLM{}, budget.New(memory.New(), time.UTC).WithAccounts(gelAccounts{}), time.UTC)
	ask := func(userID int64, text string, history []llm.Message, given, account string) (string, bool) {
		currency, err := a.operationCurrency(withCurrency(context.Background(), currencyStated(text, history)), userID, given, account)
		var question *errCurrencyQuestion
		if err != nil && !errors.As(err, &question) {
			t.Fatal(err)
		}
		return currency, question != nil
	}
	for _, c := range []struct {
		text, given, account string
		want                 string
		asks                 bool
	}{
		{text: "такси 28.1 на троих", want: "", asks: true},
		{text: "такси 28.1 на троих", given: "RUB", asks: true},
		{text: "такси 28.1 лари на троих", given: "RUB", want: "GEL"},
		{text: "кофе 300р", want: "RUB"},
		{text: "кофе 300 рублей", given: "GEL", want: "RUB"},
		{text: "кофе 5", given: "USD", want: "USD"},
		{text: "кофе 5 с BOG", account: "BOG", want: "GEL"},
	} {
		got, asks := ask(7, c.text, nil, c.given, c.account)
		if got != c.want || asks != c.asks {
			t.Fatalf("%q (given %q, account %q) = %q, asks %v; want %q, asks %v", c.text, c.given, c.account, got, asks, c.want, c.asks)
		}
	}
	if got, asks := ask(8, "кофе 300", nil, "", ""); asks || got != "" {
		t.Fatalf("user without foreign accounts was asked: %q, %v", got, asks)
	}
	history := []llm.Message{{Role: "user", Content: "такси 28.1 на троих"}, {Role: "assistant", Content: "В какой валюте?"}}
	if got, asks := ask(7, "лари", history, "RUB", ""); asks || got != "GEL" {
		t.Fatalf("answer «лари» = %q, asks %v", got, asks)
	}
	history = []llm.Message{{Role: "user", Content: "кофе 5 лари"}, {Role: "assistant", Content: "Такой расход уже есть, записать ещё?"}}
	if got, asks := ask(7, "да", history, "GEL", ""); asks || got != "GEL" {
		t.Fatalf("confirmation after «лари» = %q, asks %v", got, asks)
	}
}

func TestSplitBillAsksCurrencyBeforeWriting(t *testing.T) {
	store := memory.New()
	a := New(&scriptedLLM{}, budget.New(store, time.UTC).WithAccounts(gelAccounts{}), time.UTC).WithDebts(debt.New(store, time.UTC))
	ctx := withCurrency(context.Background(), currencyStated("заказал такси за 28.1 на троих", nil))
	result := a.splitBill(ctx, 7, `{"total":28.1,"people":3,"currency":"RUB","category":"транспорт"}`)
	if !strings.Contains(result, `"needs_currency":true`) || !strings.Contains(result, "GEL") {
		t.Fatalf("result = %s", result)
	}
	userID := int64(7)
	if spent, _ := store.ListExpenses(ctx, domain.ExpenseFilter{UserID: &userID}); spent.TotalCount != 0 {
		t.Fatalf("expense written before the answer: %+v", spent.Items)
	}
	if left, _ := store.ListDebts(ctx, domain.DebtFilter{UserID: 7, IncludeClosed: true}); len(left) != 0 {
		t.Fatalf("debts written before the answer: %+v", left)
	}
}

func TestRepayDebtAcrossAllDebtsOfPerson(t *testing.T) {
	debts, shared := linkedDebts(t)
	ctx := context.Background()
	a := New(&scriptedLLM{}, budget.New(&memoryRepo{}, time.UTC), time.UTC).WithDebts(debts)
	result := a.repayDebt(withRecentText(ctx, "Вася вернул 1"), 7, fmt.Sprintf(`{"id":%d,"all_debts":true,"amount":1}`, shared.ID))
	if strings.Contains(result, `"error"`) || !strings.Contains(result, `"payments":[`) || !strings.Contains(result, `"left":`) {
		t.Fatalf("result = %s", result)
	}
	calls := []llm.ToolCall{{Function: llm.Function{Name: "repay_debt"}}}
	if done := completedWrites(calls, []llm.Message{{Content: result}}); len(done) != 1 || !strings.Contains(done[0], "записан возврат долга") {
		t.Fatalf("done = %v", done)
	}
}

func TestSplitBillWithPersonalAmounts(t *testing.T) {
	store := memory.New()
	a := New(&scriptedLLM{}, budget.New(store, time.UTC), time.UTC).WithDebts(debt.New(store, time.UTC))
	ctx := context.Background()
	result := a.splitBill(ctx, 7, `{"total":52,"people":3,"shared":8,"extra":[9,9],"category":"кафе и рестораны","comment":"ресторан"}`)
	if strings.Contains(result, `"error"`) || !strings.Contains(result, `"shares":[11.67,11.67]`) || !strings.Contains(result, `"own_share":28.66`) {
		t.Fatalf("result = %s", result)
	}
	userID := int64(7)
	if spent, _ := store.ListExpenses(ctx, domain.ExpenseFilter{UserID: &userID}); spent.TotalCount != 1 || spent.Items[0].Amount != 2866 {
		t.Fatalf("expenses = %+v", spent.Items)
	}
	if all, _ := store.ListDebts(ctx, domain.DebtFilter{UserID: 7, IncludeClosed: true}); len(all) != 2 || all[0].Amount != 1167 || all[1].Amount != 1167 {
		t.Fatalf("debts = %+v", all)
	}
}

func TestRepayAllRefusesDebtOfAnotherPerson(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	for id, name := range map[int64]string{7: "Константин", 8: "Saribekyan", 9: "Имран"} {
		if err := store.UpsertUser(ctx, id, name); err != nil {
			t.Fatal(err)
		}
	}
	debts := debt.New(store, time.UTC)
	separate := false
	link := func(debtor int64, label string, amount domain.Money) domain.Debt {
		d, err := debts.Create(ctx, domain.CreateDebt{UserID: 7, Direction: domain.OwedToMe, Counterparty: label, Amount: amount, SamePerson: &separate, AllowDuplicate: true})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := debts.InviteUser(ctx, d.ID, 7, debtor); err != nil {
			t.Fatal(err)
		}
		if _, err := debts.Accept(ctx, d.ID, debtor, false); err != nil {
			t.Fatal(err)
		}
		return d
	}
	sarik := link(8, "Костя", 645)
	link(8, "Володя", 1121)
	imran := link(9, "Имран", 835)
	a := New(&scriptedLLM{}, budget.New(store, time.UTC), time.UTC).WithDebts(debts)
	asked := withRecentText(ctx, recentUserText("Да", []llm.Message{{Role: "user", Content: "Имран вернул мне все свои долги"}, {Role: "assistant", Content: "Закрыть долг Имрана 8,35?"}}))

	wrong := a.repayDebt(asked, 7, fmt.Sprintf(`{"id":%d,"all_debts":true}`, sarik.ID))
	if !strings.Contains(wrong, "ничего не записано") {
		t.Fatalf("debt of another person repaid: %s", wrong)
	}
	if left, err := debts.Get(ctx, sarik.ID, 7); err != nil || left.Remaining != 645 {
		t.Fatalf("Saribekyan's debt changed: %+v, err = %v", left, err)
	}
	right := a.repayDebt(asked, 7, fmt.Sprintf(`{"id":%d,"all_debts":true}`, imran.ID))
	if strings.Contains(right, `"error"`) {
		t.Fatalf("Imran's repayment refused: %s", right)
	}
	if left, err := debts.Get(ctx, imran.ID, 7); err != nil || left.Remaining != 0 {
		t.Fatalf("Imran's debt not closed: %+v, err = %v", left, err)
	}
	// Человека можно назвать любым его именем: своим названием долга или именем в Telegram.
	byLabel := withRecentText(ctx, "Володя скинул всё")
	if result := a.repayDebt(byLabel, 7, fmt.Sprintf(`{"id":%d,"all_debts":true,"amount":1}`, sarik.ID)); strings.Contains(result, `"error"`) {
		t.Fatalf("repayment by another label refused: %s", result)
	}
}

func TestMentionsName(t *testing.T) {
	for _, c := range []struct {
		text, name string
		want       bool
	}{
		{"Имран вернул мне все свои долги", "Имран", true},
		{"отдал маме долг", "Мама", true},
		{"Володе перевёл всё", "Володя", true},
		{"saribekyan скинул", "Saribekyan", true},
		{"Имран вернул мне все свои долги", "Костя", false},
		{"Имран вернул мне все свои долги", "Сарибекян", false},
	} {
		if got := mentionsName(c.text, c.name); got != c.want {
			t.Fatalf("mentionsName(%q, %q) = %v", c.text, c.name, got)
		}
	}
}

func TestStatedRepayment(t *testing.T) {
	kostya := []string{"Костя", "Константин"}
	for _, c := range []struct {
		current, previous string
		want              domain.Money
		ok                bool
	}{
		{"Да это он, я ему весь долг вернул, а Косте вернул 50 записывай", "", 5000, true},
		{"Я вернул Самвелу и Косте по 50 лари", "", 5000, true},
		{"Константин вернул 2,5к", "", 250000, true},
		{"Костя вернул 16,25 за чизкейк", "", 1625, true},
		{"Костя вернул всё", "", 0, false},
		{"Косте вернул 50 лари и 2000 рублей", "", 0, false},
		{"Косте вернул 2000 рублей", "", 0, false},
		{"нет, 60", "Косте вернул 50", 0, false},
		{"да", "Косте вернул 50", 5000, true},
		{"Самвел вернул 50", "", 0, false},
		{"Косте вернул 50 лари а Самвелу все полностью", "", 5000, true},
		{"Вернул Косте 50 лари и Самвелу всё вернул", "", 5000, true},
		{"Самвелу всё вернул и Косте 50 лари", "", 5000, true},
		{"Косте вернул 50 лари и 30 лари", "", 0, false},
		{"Косте вернул 50 и ещё 30", "", 0, false},
	} {
		recent := c.current
		if c.previous != "" {
			recent = c.previous + "\n" + c.current
		}
		got, ok := statedRepayment(c.current, recent, "GEL", kostya...)
		if got != c.want || ok != c.ok {
			t.Fatalf("statedRepayment(%q, %q) = %v, %v; want %v, %v", c.current, c.previous, got, ok, c.want, c.ok)
		}
	}
}

// Каждая сумма должна достаться только своему человеку, а «всё» — не превращаться в число.
func TestStatedRepaymentForSeveralPeople(t *testing.T) {
	people := map[string][]string{"Костя": {"Костя", "Константин"}, "Самвел": {"Самвел"}}
	for _, c := range []struct {
		previous, current, person string
		want                      domain.Money
		ok                        bool
	}{
		{"", "Косте вернул 50 лари а Самвелу все полностью", "Костя", 5000, true},
		{"", "Косте вернул 50 лари а Самвелу все полностью", "Самвел", 0, false},
		{"", "Вернул Косте 50 лари и Самвелу всё вернул", "Самвел", 0, false},
		{"", "Самвелу всё вернул и Косте 50 лари", "Костя", 5000, true},
		{"", "Самвелу всё вернул и Косте 50 лари", "Самвел", 0, false},
		{"", "Косте и Самвелу вернул по 50 лари", "Костя", 5000, true},
		{"", "Косте и Самвелу вернул по 50 лари", "Самвел", 5000, true},
		{"", "Костя и Самвел вернули по 50", "Самвел", 5000, true},
		{"", "Косте вернул 50 лари а Самвелу 30", "Костя", 5000, true},
		{"", "Косте вернул 50 лари а Самвелу 30", "Самвел", 3000, true},
		{"", "Самвелу 30 и Косте 50", "Самвел", 3000, true},
		{"", "Косте 50 Самвелу 30", "Костя", 0, false},
		{"", "вернул Косте полностью, а Самвелу 20", "Костя", 0, false},
		{"", "вернул Косте полностью, а Самвелу 20", "Самвел", 2000, true},
		{"", "Самвелу вернул все 2 долга", "Самвел", 0, false},
		{"Самвелу вернул 2 долга", "всё", "Самвел", 0, false},
	} {
		recent := c.current
		if c.previous != "" {
			recent = c.previous + "\n" + c.current
		}
		got, ok := statedRepayment(c.current, recent, "GEL", people[c.person]...)
		if got != c.want || ok != c.ok {
			t.Errorf("statedRepayment(%q, %q) for %s = %v, %v; want %v, %v", c.current, c.previous, c.person, got, ok, c.want, c.ok)
		}
	}
}

func TestRepayRefusesFullRepaymentWhenUserNamedAmount(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	for id, name := range map[int64]string{7: "Самвел", 8: "Константин"} {
		if err := store.UpsertUser(ctx, id, name); err != nil {
			t.Fatal(err)
		}
	}
	debts := debt.New(store, time.UTC)
	separate := false
	var first domain.Debt
	for _, amount := range []domain.Money{1545, 1110, 1121, 1625} {
		d, err := debts.Create(ctx, domain.CreateDebt{UserID: 7, Direction: domain.IOwe, Counterparty: "Костя", Amount: amount, SamePerson: &separate, AllowDuplicate: true})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := debts.InviteUser(ctx, d.ID, 7, 8); err != nil {
			t.Fatal(err)
		}
		if _, err := debts.Accept(ctx, d.ID, 8, false); err != nil {
			t.Fatal(err)
		}
		if first.ID == 0 {
			first = d
		}
	}
	a := New(&scriptedLLM{}, budget.New(store, time.UTC), time.UTC).WithDebts(debts)
	text := "Да это он, я ему весь долг вернул, а Косте вернул 50 записывай"
	turn := withRecentText(withUserText(ctx, text), recentUserText(text, []llm.Message{{Role: "user", Content: "Какие долги есть сейчас ?"}}))
	wrong := a.repayDebt(turn, 7, fmt.Sprintf(`{"id":%d,"all_debts":true}`, first.ID))
	if !strings.Contains(wrong, "ничего не записано") || !strings.Contains(wrong, "amount=50") {
		t.Fatalf("full repayment was not refused: %s", wrong)
	}
	if list, _ := debts.List(ctx, domain.DebtFilter{UserID: 7}); len(list.Items) != 4 || list.Items[0].Unconfirmed != 0 {
		t.Fatalf("repayment written: %+v", list.Items)
	}
	right := a.repayDebt(turn, 7, fmt.Sprintf(`{"id":%d,"all_debts":true,"amount":50}`, first.ID))
	if strings.Contains(right, `"error"`) || !strings.Contains(right, `"amount":50`) || !strings.Contains(right, `"left":4.01`) {
		t.Fatalf("result = %s", right)
	}
}

// Как 26.10 в 17:39: Косте 50 лари, Самвелу всё, без запятой. Раньше Самвелу ничего не записывалось.
func TestRepayDifferentAmountsToTwoPeopleInOnePhrase(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	for id, name := range map[int64]string{7: "Володя", 8: "Константин", 9: "Самвел"} {
		if err := store.UpsertUser(ctx, id, name); err != nil {
			t.Fatal(err)
		}
	}
	debts := debt.New(store, time.UTC)
	separate := false
	owe := func(creditor int64, name string, amount domain.Money) domain.Debt {
		d, err := debts.Create(ctx, domain.CreateDebt{UserID: 7, Direction: domain.IOwe, Counterparty: name, Amount: amount, SamePerson: &separate, AllowDuplicate: true})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := debts.InviteUser(ctx, d.ID, 7, creditor); err != nil {
			t.Fatal(err)
		}
		if _, err := debts.Accept(ctx, d.ID, creditor, false); err != nil {
			t.Fatal(err)
		}
		return d
	}
	kostya, samvel := owe(8, "Костя", 6750), owe(9, "Самвел", 4200)
	a := New(&scriptedLLM{}, budget.New(store, time.UTC), time.UTC).WithDebts(debts)
	text := "Косте вернул 50 а Самвелу все полностью"
	turn := withRepayMismatches(withRecentText(withUserText(ctx, text), text))
	for _, call := range []string{
		fmt.Sprintf(`{"id":%d,"all_debts":true,"amount":50}`, kostya.ID),
		fmt.Sprintf(`{"id":%d,"all_debts":true}`, samvel.ID),
	} {
		if result := a.repayDebt(turn, 7, call); strings.Contains(result, `"error"`) {
			t.Fatalf("repay_debt(%s) = %s", call, result)
		}
	}
}

func TestRepeatedAmountMismatchAsksTheUser(t *testing.T) {
	ctx := withRepayMismatches(context.Background())
	d := domain.Debt{Counterparty: "Самвел"}
	if repeatedMismatch(ctx, d, 7) || !repeatedMismatch(ctx, d, 7) || repeatedMismatch(ctx, domain.Debt{Counterparty: "Костя"}, 7) {
		t.Fatal("only the second refusal for the same person must count as repeated")
	}
	if repeatedMismatch(context.Background(), d, 7) {
		t.Fatal("without a tracker nothing is repeated")
	}
}

func TestSplitWithNumberOfPeopleGetsDebtTools(t *testing.T) {
	for _, text := range []string{"11.2 лари вышло на такси на 5 человек", "ужин 60 лари на 4-х", "такси 20 на 3 чел", "сходили впятером в кафе, 100 лари", "пицца на 6 персон 45 лари"} {
		if !mentionsDebts(text) {
			t.Fatalf("%q must offer splitting the bill", text)
		}
	}
	for _, text := range []string{"такси 11 лари", "отель на 5 дней 300 лари", "кофе на 2 часа работы"} {
		if mentionsDebts(text) {
			t.Fatalf("%q is not a split bill", text)
		}
	}
}

func saribekyanDebts(t *testing.T) (*debt.Service, []domain.Debt) {
	t.Helper()
	ctx := context.Background()
	store := memory.New()
	for id, name := range map[int64]string{7: "Константин", 8: "Saribekyan", 9: "Имран"} {
		if err := store.UpsertUser(ctx, id, name); err != nil {
			t.Fatal(err)
		}
	}
	debts := debt.New(store, time.UTC)
	separate := false
	link := func(debtor int64, label, comment string, amount domain.Money) domain.Debt {
		d, err := debts.Create(ctx, domain.CreateDebt{UserID: 7, Direction: domain.OwedToMe, Counterparty: label, Comment: comment, Amount: amount, SamePerson: &separate, AllowDuplicate: true})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := debts.InviteUser(ctx, d.ID, 7, debtor); err != nil {
			t.Fatal(err)
		}
		if _, err := debts.Accept(ctx, d.ID, debtor, false); err != nil {
			t.Fatal(err)
		}
		return d
	}
	for _, old := range []domain.Debt{link(8, "Володя", "за яйца", 240), link(8, "Сарибекян", "такси", 810)} {
		if _, _, err := debts.Repay(ctx, domain.CreateDebtPayment{UserID: 7, DebtID: old.ID}); err != nil {
			t.Fatal(err)
		}
	}
	open := []domain.Debt{link(8, "Saribekyan", "🧾 Чек №793934: своя сумма 15 ₾", 1500), link(8, "Saribekyan", "🧾 Чек №941903: своя сумма", 1100)}
	link(9, "Имран", "", 500)
	return debts, open
}

func TestDebtListFindsPersonByOldNamesAndCyrillic(t *testing.T) {
	debts, open := saribekyanDebts(t)
	a := New(&scriptedLLM{}, budget.New(&memoryRepo{}, time.UTC), time.UTC).WithDebts(debts)
	for _, query := range []string{"Сарибекян", "сарибекяна", "Володя", "Saribekyan"} {
		var page struct {
			Items []struct {
				ID         int64    `json:"id"`
				AlsoCalled []string `json:"also_called"`
			} `json:"items"`
		}
		if err := json.Unmarshal([]byte(a.listDebts(context.Background(), 7, fmt.Sprintf(`{"counterparty":%q}`, query))), &page); err != nil {
			t.Fatal(err)
		}
		if len(page.Items) != 2 || page.Items[0].ID != open[0].ID || page.Items[1].ID != open[1].ID {
			t.Fatalf("%q found %+v", query, page.Items)
		}
		if !slices.Contains(page.Items[0].AlsoCalled, "Володя") || !slices.Contains(page.Items[0].AlsoCalled, "Сарибекян") {
			t.Fatalf("%q: also_called = %v", query, page.Items[0].AlsoCalled)
		}
	}
}

func TestRepayEverythingAfterClarifyingNameClosesAllDebts(t *testing.T) {
	debts, open := saribekyanDebts(t)
	a := New(&scriptedLLM{}, budget.New(&memoryRepo{}, time.UTC), time.UTC).WithDebts(debts)
	ctx := context.Background()
	asked := withRecentText(ctx, recentUserText("Я имел ввиду Сарибекяна", []llm.Message{{Role: "user", Content: "Мне володя вернул все"}, {Role: "assistant", Content: "Кого вы имели в виду?"}}))
	if result := a.repayDebt(asked, 7, fmt.Sprintf(`{"id":%d}`, open[0].ID)); strings.Contains(result, `"error"`) {
		t.Fatalf("result = %s", result)
	}
	for _, d := range open {
		if left, err := debts.Get(ctx, d.ID, 7); err != nil || left.Remaining != 0 {
			t.Fatalf("debt %d left %+v, err = %v", d.ID, left, err)
		}
	}
}

func TestRepayOnlyNamedDebtWhenCommentNamed(t *testing.T) {
	debts, open := saribekyanDebts(t)
	a := New(&scriptedLLM{}, budget.New(&memoryRepo{}, time.UTC), time.UTC).WithDebts(debts)
	ctx := context.Background()
	if _, err := debts.Update(ctx, open[1].ID, 7, domain.UpdateDebt{Comment: func() *string { c := "за такси до биржи"; return &c }()}); err != nil {
		t.Fatal(err)
	}
	if result := a.repayDebt(withRecentText(ctx, "Сарибекян вернул всё за такси"), 7, fmt.Sprintf(`{"id":%d}`, open[1].ID)); strings.Contains(result, `"error"`) {
		t.Fatalf("result = %s", result)
	}
	if left, _ := debts.Get(ctx, open[0].ID, 7); left.Remaining != 1500 {
		t.Fatalf("other debt repaid too: %+v", left)
	}
	if result := a.repayDebt(withRecentText(ctx, "Сарибекян вернул 5 лари"), 7, fmt.Sprintf(`{"id":%d,"amount":5}`, open[0].ID)); strings.Contains(result, `"error"`) {
		t.Fatalf("result = %s", result)
	}
	if left, _ := debts.Get(ctx, open[0].ID, 7); left.Remaining != 1000 {
		t.Fatalf("partial repayment = %+v", left)
	}
}

func TestSaysAllRepaidAndTranslit(t *testing.T) {
	for text, want := range map[string]bool{
		"Мне володя вернул все":          true,
		"Мне сарибекян не должен больше": true,
		"Сарибекян рассчитался":          true,
		"вернул всё":                     true,
		"Сарибекян вернул 5 лари":        false,
		"Вася вернул 2000":               false,
		"Вася вернул не всё":             false,
		"вернул не полностью":            false,
	} {
		if got := saysAllRepaid(text); got != want {
			t.Fatalf("saysAllRepaid(%q) = %v", text, got)
		}
	}
	if !mentionsName("Я имел ввиду Сарибекяна", "Saribekyan") || !mentionsName("saribekyan скинул", "Сарибекян") || mentionsName("Имран вернул", "Saribekyan") {
		t.Fatal("translit name match is wrong")
	}
}

func TestForeignExpenseIsDescribedInOriginalCurrency(t *testing.T) {
	calls := []llm.ToolCall{{Function: llm.Function{Name: "add_expense"}}}
	results := []llm.Message{{Content: `{"id":159,"amount":698.14,"category":"продукты","spent_at":"2026-11-03","source":{"date":"2026-11-03","rate":31.1532,"amount":22.41,"currency":"GEL"}}`}}
	if done := completedWrites(calls, results); len(done) != 1 || done[0] != "записан расход 22.41 ₾ (698.14 ₽) «продукты» за 2026-11-03" {
		t.Fatalf("done = %v", done)
	}
}
