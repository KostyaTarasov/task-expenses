package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/credit"
	"github.com/KostyaTarasov/task-expenses/internal/app/debt"
	"github.com/KostyaTarasov/task-expenses/internal/app/invest"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestCompactedDebtStateIsValidAndKeepsFinancialMeaning(t *testing.T) {
	input := `{"items":[{"id":17,"direction":"i_owe","status":"pending","amount":50,"remaining":30,"repaid":20,"awaiting_confirmation":5,"currency":"GEL","payments":[{"id":19,"amount":20,"confirmed":false}]}],"created_at":"` + strings.Repeat("x", 2000) + `"}`
	got := compactToolResult(input, 400)
	if !json.Valid([]byte(got)) {
		t.Fatal(got)
	}
	for _, fragment := range []string{`"direction":"i_owe"`, `"status":"pending"`, `"remaining":30`, `"repaid":20`, `"awaiting_confirmation":5`, `"id":19`, `"confirmed":false`} {
		if !strings.Contains(got, fragment) {
			t.Fatalf("lost %s: %s", fragment, got)
		}
	}
}

func TestCompactionKeepsFinancialTotalsAndDropsPartyIDs(t *testing.T) {
	input := `{"total_amount":55.5,"assets_value":123,"accrued_interest":7,"active":false,"user_id":17,"creditor_id":8,"created_at":"` + strings.Repeat("x", 5000) + `"}`
	got := compactToolResult(input, 400)
	for _, field := range []string{`"total_amount":55.5`, `"assets_value":123`, `"accrued_interest":7`, `"active":false`} {
		if !strings.Contains(got, field) {
			t.Fatalf("lost %s: %s", field, got)
		}
	}
	if strings.Contains(got, "user_id") || strings.Contains(got, "creditor_id") {
		t.Fatalf("party identity leaked: %s", got)
	}
}

func TestModelContextKeepsCurrentTurnAndToolPairs(t *testing.T) {
	messages := []llm.Message{{Role: "system", Content: "security"}, {Role: "user", Content: strings.Repeat("старый вопрос", 5000)}, {Role: "assistant", Content: "old"}, {Role: "user", Content: "текущий вопрос"}, {Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "c"}}}, {Role: "tool", ToolCallID: "c", Content: `{"id":8,"status":"pending"}`}}
	got, err := modelMessages(messages)
	if err != nil || len(got) != 4 || got[0].Content != "security" || got[1].Content != "текущий вопрос" || got[2].ToolCalls[0].ID != got[3].ToolCallID {
		t.Fatalf("context=%+v err=%v", got, err)
	}
	if messages[1].Content == "текущий вопрос" {
		t.Fatal("input modified")
	}
	if _, err = modelMessages([]llm.Message{{Role: "system", Content: "security"}, {Role: "user", Content: strings.Repeat("я", maxModelContextChars)}}); err == nil {
		t.Fatal("oversized current intent silently truncated")
	}
}

func TestDebtListFiltersBeyondFirstPageAndKeepsFullTotals(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	debts := debt.New(repo, time.UTC)
	for i := 0; i < 60; i++ {
		name := fmt.Sprintf("Человек %d", i)
		d, err := debts.Create(ctx, domain.CreateDebt{UserID: 1, Direction: domain.OwedToMe, Counterparty: name, Amount: 100 + domain.Money(i)})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = repo.SetDebtInvite(ctx, d.ID, 1, domain.DebtInvite{InviteeID: ptrDebtUser(2)}); err != nil {
			t.Fatal(err)
		}
		if _, err = repo.AcceptDebtInvite(ctx, d.ID, 2, false); err != nil {
			t.Fatal(err)
		}
	}
	a := New(&scriptedLLM{}, budget.New(&memoryRepo{}, time.UTC), time.UTC).WithDebts(debts)
	var page struct {
		Items []struct {
			Counterparty string `json:"counterparty"`
		} `json:"items"`
		TotalCount int         `json:"total_count"`
		More       bool        `json:"more"`
		Owed       json.Number `json:"owed_to_me_rub"`
	}
	if err := json.Unmarshal([]byte(a.listDebts(ctx, 1, `{}`)), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 20 || page.TotalCount != 60 || !page.More || page.Owed.String() != "77.70" {
		t.Fatalf("page=%+v", page)
	}
	if err := json.Unmarshal([]byte(a.listDebts(ctx, 1, `{"counterparty":"Человек 59"}`)), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].Counterparty != "Человек 59" || page.Owed.String() != "1.59" {
		t.Fatalf("filtered=%+v", page)
	}
	if result := a.listDebts(ctx, 3, `{"id":1}`); !strings.Contains(result, "error") {
		t.Fatalf("cross user details: %s", result)
	}
}

func ptrDebtUser(id int64) *int64 { return &id }

func TestDebtDetailsExposeBothDirectionsOfPaymentPagination(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	debts := debt.New(repo, time.UTC)
	d, err := debts.Create(ctx, domain.CreateDebt{UserID: 1, Counterparty: "Вася", Direction: domain.OwedToMe, Amount: 100000})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 32; i++ {
		if _, err = repo.AddDebtPayment(ctx, domain.CreateDebtPayment{DebtID: d.ID, UserID: 1, Amount: 100, Confirmed: true, PaidAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	a := New(&scriptedLLM{}, budget.New(&memoryRepo{}, time.UTC), time.UTC).WithDebts(debts)
	var page struct {
		Payments []struct {
			ID int64 `json:"id"`
		} `json:"payments"`
		Total    int  `json:"payments_total_count"`
		More     bool `json:"payments_more"`
		Previous int  `json:"previous_payment_offset"`
		Next     int  `json:"next_payment_offset"`
	}
	if err = json.Unmarshal([]byte(a.listDebts(ctx, 1, fmt.Sprintf(`{"id":%d}`, d.ID))), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Payments) != 20 || page.Total != 32 || !page.More || page.Previous != 0 {
		t.Fatalf("latest page=%+v", page)
	}
	if err = json.Unmarshal([]byte(a.listDebts(ctx, 1, fmt.Sprintf(`{"id":%d,"payment_offset":0}`, d.ID))), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Payments) != 20 || page.Total != 32 || !page.More || page.Next != 20 {
		t.Fatalf("first page=%+v", page)
	}
}

func TestFullRequestBudgetIncludesToolSchemas(t *testing.T) {
	messages := []llm.Message{{Role: "system", Content: "security"}, {Role: "user", Content: "покажи расходы"}}
	tools := []llm.Tool{{Type: "function", Function: llm.ToolFunction{Name: "list_expenses", Description: strings.Repeat("я", maxModelContextChars)}}}
	if _, err := modelMessages(messages, tools); err == nil {
		t.Fatal("oversized schemas not counted")
	}
	a := New(&scriptedLLM{}, budget.New(memory.New(), time.UTC), time.UTC).WithDebts(debt.New(memory.New(), time.UTC)).WithInvestments(invest.New(nil, nil, time.Minute, time.UTC)).WithCredits(credit.New(nil, time.UTC))
	prompt, err := systemPrompt(time.Now(), time.UTC, "", domain.DefaultLanguage())
	if err != nil {
		t.Fatal(err)
	}
	messages[0].Content = prompt + investmentsPrompt.RU + depositsPrompt.RU + assetsPrompt.RU + debtsPrompt.RU + creditsPrompt.RU + accountsPrompt.RU
	if _, err = modelMessages(messages, a.tools(topics{deposits: true, assets: true, debts: true, credits: true, accounts: true})); err != nil {
		t.Fatal("normal complete toolset no longer fits", err)
	}
}
func TestSingleTurnHistoryIsStrictlyBoundedAndValid(t *testing.T) {
	messages := []llm.Message{{Role: "user", Content: "кофе"}, {Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "a", Function: llm.Function{Name: "add_expense", Arguments: `{"amount":5,"comment":"` + strings.Repeat("x", 10000) + `"}`}}}}, {Role: "tool", ToolCallID: "a", Content: `{"id":7,"amount":5,"currency":"GEL","user_id":17}`}}
	got := compactHistory(messages, 600, 6000)
	if historyChars(got) > 6000 || len(got) == 0 {
		t.Fatalf("budget ignored: %d", historyChars(got))
	}
	if !strings.Contains(got[0].Content, `"id":7`) || !strings.Contains(got[0].Content, `"currency":"GEL"`) || strings.Contains(got[0].Content, "user_id") {
		t.Fatalf("unsafe summary: %+v", got)
	}
	if !json.Valid([]byte(got[0].Content)) {
		t.Fatal("truncated JSON")
	}
}

func TestIndependentExpenseDoesNotCarryFinishedTopics(t *testing.T) {
	history := []llm.Message{{Role: "user", Content: "кредит вклад акции долг перевод"}, {Role: "assistant", Content: "Все разделы показаны"}}
	a := New(&scriptedLLM{}, budget.New(memory.New(), time.UTC), time.UTC).WithDebts(debt.New(memory.New(), time.UTC)).WithCredits(credit.New(nil, time.UTC)).WithInvestments(invest.New(nil, nil, time.Minute, time.UTC))
	old := a.topicsFor("кофе 350", history)
	current := a.topicsFor("кофе 350", routingHistory("кофе 350", history))
	if current != (topics{}) {
		t.Fatalf("finished topics retained: %+v", current)
	}
	full, _ := json.Marshal(a.tools(old))
	narrow, _ := json.Marshal(a.tools(current))
	t.Logf("schemas: %d -> %d bytes", len(full), len(narrow))
	if len(narrow)*2 >= len(full) {
		t.Fatalf("schema reduction absent: %d -> %d", len(full), len(narrow))
	}
	history = append(history, llm.Message{Role: "assistant", Content: "Какую сумму долга записать?"})
	retained := a.topicsFor("5", routingHistory("5", history))
	if !retained.debts {
		t.Fatal("pending debt context lost")
	}
}

func TestAssetRoutingRecognizesTokenizedStocksAndFractionalLots(t *testing.T) {
	for _, positive := range []string{
		"купил 2 NVDAx за 325 долларов",
		"списали 30$, получил 0,182673 NVDAx",
		"купил 0.0045 AAVE за 20$",
		"купил 0,125 XMR за 25$",
	} {
		if !mentionsAssets(positive) {
			t.Errorf("mentionsAssets(%q) = false; want true", positive)
		}
	}
	for _, negative := range []string{
		"кофе 350",
		"купил 1 iPhone за 999,99 USD",
		"молоко 0,5 л 120",
	} {
		if mentionsAssets(negative) {
			t.Errorf("mentionsAssets(%q) = true; want false", negative)
		}
	}
}
