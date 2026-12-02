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

type followupRates struct{}

func (followupRates) Rate(_ context.Context, currency string, _ time.Time) (domain.Price, error) {
	if currency == "USD" {
		return 9_000_000_000, nil
	}
	return 3_000_000_000, nil
}

func TestCurrencyFollowupIsNarrowAndRespectsNegation(t *testing.T) {
	for _, tc := range []struct {
		text, currency string
		followup       bool
	}{
		{"это было в лари", "GEL", true}, {"не рубли, а лари", "GEL", true},
		{"это в долларах, а не в рублях", "USD", true}, {"нет, в евро", "EUR", true},
		{"исправь валюту на GEL", "GEL", true}, {"лари", "GEL", true},
		{"это было в валюте", "", true}, {"не в рублях", "", true},
		{"кофе 5 лари", "", false}, {"Иван должен мне 5 лари", "", false},
		{"а сколько это в лари?", "", false}, {"в лари или долларах", "", false},
		{"это было в лари, удали долг", "", false}, {"это было в лари?", "", false},
	} {
		currency, followup := currencyFollowup(tc.text)
		if currency != tc.currency || followup != tc.followup {
			t.Fatalf("%q = %q,%v", tc.text, currency, followup)
		}
	}
}

func TestSeparateCurrencyMessageUpdatesSameExpenseIncomeAndDebtWithoutModelCall(t *testing.T) {
	for _, kind := range []string{"expense", "income", "debt"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			store := memory.New()
			expenses := budget.New(store, time.UTC).WithRates(followupRates{})
			debts := debt.New(store, time.UTC).WithRates(followupRates{})
			args := `{"amount":5,"category":"продукты","comment":"кофе"}`
			if kind == "income" {
				args = `{"amount":5,"category":"зарплата и премии","comment":"премия"}`
			}
			if kind == "debt" {
				args = `{"amount":5,"direction":"owed_to_me","counterparty":"Иван"}`
			}
			model := &scriptedLLM{messages: []llm.Message{
				{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "first", Function: llm.Function{Name: "add_" + kind, Arguments: args}}}},
				{Role: "assistant", Content: "Записал."},
			}}
			a := New(model, expenses, time.UTC).WithDebts(debts)
			if _, err := a.Handle(ctx, 7, map[string]string{"expense": "кофе 5", "income": "премия 5", "debt": "Иван должен мне 5"}[kind]); err != nil {
				t.Fatal(err)
			}
			for _, text := range []string{"это было в лари, не в рублях", "нет, в долларах"} {
				reply, err := a.Handle(ctx, 7, text)
				if err != nil || !strings.Contains(reply, "Исправил валюту") {
					t.Fatalf("reply=%q err=%v", reply, err)
				}
			}
			user := int64(7)
			switch kind {
			case "expense":
				list, err := expenses.List(ctx, domain.ExpenseFilter{UserID: &user})
				if err != nil || list.TotalCount != 1 || list.Items[0].ID != 1 || list.TotalAmount != 45000 || list.Items[0].Comment != "кофе" || list.Items[0].Source == nil || list.Items[0].Source.Amount != 500 || list.Items[0].Source.Currency != "USD" {
					t.Fatalf("expenses=%+v %v", list, err)
				}
			case "income":
				list, err := expenses.ListIncomes(ctx, domain.IncomeFilter{UserID: &user})
				if err != nil || list.TotalCount != 1 || list.Items[0].ID != 1 || list.TotalAmount != 45000 || list.Items[0].Comment != "премия" || list.Items[0].Source == nil || list.Items[0].Source.Amount != 500 || list.Items[0].Source.Currency != "USD" {
					t.Fatalf("incomes=%+v %v", list, err)
				}
			case "debt":
				list, err := store.ListDebts(ctx, domain.DebtFilter{UserID: user})
				if err != nil || len(list) != 1 || list[0].ID != 1 || list[0].Amount != 500 || list[0].Currency != "USD" {
					t.Fatalf("debts=%+v %v", list, err)
				}
			}
			wantCalls := 1
			if kind == "debt" {
				wantCalls = 2
			}
			if len(model.seen) != wantCalls {
				t.Fatalf("corrections called the model: %d", len(model.seen))
			}
		})
	}
}

func TestCurrencyCorrectionAsksForRecordAfterMultipleWritesOrLostHistory(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	expenses := budget.New(store, time.UTC).WithRates(followupRates{})
	model := &scriptedLLM{messages: []llm.Message{
		{Role: "assistant", ToolCalls: []llm.ToolCall{
			{ID: "one", Function: llm.Function{Name: "add_expense", Arguments: `{"amount":5,"category":"продукты","comment":"кофе"}`}},
			{ID: "two", Function: llm.Function{Name: "add_expense", Arguments: `{"amount":10,"category":"транспорт","comment":"такси"}`}},
		}}, {Role: "assistant", Content: "Записал."},
	}}
	a := New(model, expenses, time.UTC)
	if _, err := a.Handle(ctx, 7, "кофе 5 и такси 10"); err != nil {
		t.Fatal(err)
	}
	for _, user := range []int64{7, 8} {
		if reply, err := a.Handle(ctx, user, "это было в лари"); err != nil || reply != currencyCorrectionQuestion {
			t.Fatalf("ambiguous reply=%q %v", reply, err)
		}
	}
	user := int64(7)
	list, err := expenses.List(ctx, domain.ExpenseFilter{UserID: &user})
	if err != nil || list.TotalCount != 2 || list.TotalAmount != 1500 || len(model.seen) != 2 {
		t.Fatalf("ambiguous correction changed records: %+v %v", list, err)
	}
}

func TestCurrencyFollowupKeepsCreationPendingWhenCurrencyWasNotYetKnown(t *testing.T) {
	store := memory.New()
	model := &scriptedLLM{messages: []llm.Message{
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "created", Function: llm.Function{Name: "add_expense", Arguments: `{"amount":5,"currency":"RUB","category":"продукты"}`}}}},
		{Role: "assistant", Content: "Записал."},
	}}
	a := New(model, budget.New(store, time.UTC).WithRates(followupRates{}), time.UTC)
	a.histories[7] = history{touched: time.Now(), messages: []llm.Message{
		{Role: "user", Content: "кофе 5"},
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "pending", Function: llm.Function{Name: "add_expense"}}}},
		{Role: "tool", ToolCallID: "pending", Content: `{"error":"нужна валюта","needs_currency":true}`},
		{Role: "assistant", Content: "В какой валюте?"},
	}}
	if _, err := a.Handle(context.Background(), 7, "это в лари"); err != nil {
		t.Fatal(err)
	}
	user := int64(7)
	list, err := store.ListExpenses(context.Background(), domain.ExpenseFilter{UserID: &user})
	if err != nil || list.TotalCount != 1 || list.TotalAmount != 15000 || len(model.seen) != 1 {
		t.Fatalf("pending creation=%+v err=%v", list, err)
	}
}

func TestCurrencyCorrectionCanAskForCurrencyAndDoesNotAbsorbNewPurchase(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	model := &scriptedLLM{messages: []llm.Message{
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "coffee", Function: llm.Function{Name: "add_expense", Arguments: `{"amount":5,"category":"продукты","comment":"кофе"}`}}}},
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "taxi", Function: llm.Function{Name: "add_expense", Arguments: `{"amount":10,"category":"транспорт","comment":"такси"}`}}}},
	}}
	a := New(model, budget.New(store, time.UTC).WithRates(followupRates{}), time.UTC)
	if _, err := a.Handle(ctx, 7, "кофе 5"); err != nil {
		t.Fatal(err)
	}
	if reply, err := a.Handle(ctx, 7, "это было в валюте"); err != nil || reply != currencyCorrectionNeeded {
		t.Fatalf("question=%q %v", reply, err)
	}
	if reply, err := a.Handle(ctx, 7, "лари"); err != nil || !strings.Contains(reply, "Исправил валюту") {
		t.Fatalf("correction=%q %v", reply, err)
	}
	if _, err := a.Handle(ctx, 7, "такси 10"); err != nil {
		t.Fatal(err)
	}
	user := int64(7)
	list, err := store.ListExpenses(ctx, domain.ExpenseFilter{UserID: &user})
	if err != nil || list.TotalCount != 2 || list.TotalAmount != 16000 || len(model.seen) != 2 {
		t.Fatalf("new purchase changed: %+v %v calls=%d", list, err, len(model.seen))
	}
	a.histories[7] = history{messages: a.histories[7].messages, touched: time.Now().Add(-time.Hour)}
	if reply, err := a.Handle(ctx, 7, "это было в лари"); err != nil || reply != currencyCorrectionQuestion {
		t.Fatalf("expired history selected a record: %q %v", reply, err)
	}
}

func TestCurrencyFollowupDoesNotInterruptAnotherCurrencyQuestion(t *testing.T) {
	model := &scriptedLLM{messages: []llm.Message{{Role: "assistant", Content: "На какой срок хотите открыть вклад?"}}}
	a := New(model, budget.New(memory.New(), time.UTC), time.UTC)
	a.histories[7] = history{touched: time.Now(), messages: []llm.Message{
		{Role: "user", Content: "открыл вклад 10000"},
		{Role: "assistant", Content: "В какой валюте?"},
	}}
	reply, err := a.Handle(context.Background(), 7, "в лари")
	if err != nil || reply == currencyCorrectionQuestion || len(model.seen) != 1 {
		t.Fatalf("another workflow was interrupted: %q %v calls=%d", reply, err, len(model.seen))
	}
}

func TestCurrencyCorrectionKeepsDebtRestrictionsAndCancelsOldPendingInvitation(t *testing.T) {
	for _, status := range []string{"pending", "confirmed", "repaid"} {
		t.Run(status, func(t *testing.T) {
			ctx := context.Background()
			store := memory.New()
			debts := debt.New(store, time.UTC).WithRates(followupRates{})
			d, err := debts.Create(ctx, domain.CreateDebt{UserID: 7, Direction: domain.OwedToMe, Counterparty: "Иван", Amount: 500})
			if err != nil {
				t.Fatal(err)
			}
			partner := int64(8)
			if status != "repaid" {
				if _, err = store.SetDebtInvite(ctx, d.ID, 7, domain.DebtInvite{InviteeID: &partner, ExpiresAt: time.Now().Add(time.Hour), Fresh: true}); err != nil {
					t.Fatal(err)
				}
				if status == "confirmed" {
					if _, err = store.AcceptDebtInvite(ctx, d.ID, partner, false); err != nil {
						t.Fatal(err)
					}
				}
			} else {
				if _, _, err = debts.Repay(ctx, domain.CreateDebtPayment{UserID: 7, DebtID: d.ID, Amount: 100}); err != nil {
					t.Fatal(err)
				}
			}
			model := &scriptedLLM{}
			a := New(model, budget.New(store, time.UTC), time.UTC).WithDebts(debts)
			a.histories[7] = history{touched: time.Now(), messages: []llm.Message{
				{Role: "user", Content: "Иван должен мне 5"},
				{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "debt", Function: llm.Function{Name: "add_debt"}}}},
				{Role: "tool", ToolCallID: "debt", Content: fmt.Sprintf(`{"id":%d,"amount":5,"currency":"RUB"}`, d.ID)},
				{Role: "assistant", Content: "Записал."},
			}}
			reply, ids, err := a.HandleWithEffects(ctx, 7, "это в лари")
			if err != nil {
				t.Fatal(err)
			}
			got, err := debts.Get(ctx, d.ID, 7)
			if err != nil {
				t.Fatal(err)
			}
			if status == "pending" {
				if got.Currency != "GEL" || got.Status != domain.DebtPersonal || got.InviteeID != nil || len(ids) != 1 {
					t.Fatalf("pending correction=%+v ids=%v reply=%s", got, ids, reply)
				}
			} else if got.Currency != "RUB" || len(ids) != 0 || !strings.Contains(reply, "Не удалось исправить") {
				t.Fatalf("restricted debt changed: %+v %s", got, reply)
			}
			if len(model.seen) != 0 {
				t.Fatal("correction used model")
			}
		})
	}
}
