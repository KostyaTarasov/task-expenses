package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/debt"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type inputCurrencies map[int64]string

func (f inputCurrencies) InputCurrency(_ context.Context, userID int64) (string, error) {
	return f[userID], nil
}

func (f inputCurrencies) SetInputCurrency(_ context.Context, userID int64, currency string) error {
	f[userID] = currency
	return nil
}

func (gelAccounts) GetAccount(ctx context.Context, id int64, userID *int64) (domain.Account, error) {
	accounts, err := (gelAccounts{}).ListAccounts(ctx, userID)
	if err != nil {
		return domain.Account{}, err
	}
	for _, account := range accounts {
		if account.ID == id {
			return account.Account, nil
		}
	}
	return domain.Account{}, domain.ErrAccountNotFound
}

func TestBotInputCurrency(t *testing.T) {
	expenseTool := `{"amount":10,"category":"продукты","comment":"торт"`
	debtTool := `{"amount":5,"direction":"owed_to_me","counterparty":"Имран"`
	for _, tc := range []struct {
		name, tool, text, args, preference, want string
		accountID                                int64
	}{
		{"трата", "add_expense", "купил торт за 10", expenseTool + `,"currency":"RUB"}`, "GEL", "GEL", 1},
		{"долг", "add_debt", "мне должен Имран 5", debtTool + `}`, "GEL", "GEL", 1},
		{"доход", "add_income", "зарплата 10", `{"amount":10,"category":"зарплата и премии"}`, "GEL", "GEL", 1},
		{"рубли явно", "add_expense", "купил торт за 10 рублей", expenseTool + `,"currency":"GEL"}`, "GEL", "RUB", 0},
		{"тенге явно", "add_expense", "купил торт за 10 тенге", expenseTool + `}`, "GEL", "KZT", 0},
		{"код явно", "add_expense", "купил торт за 10 GBP", expenseTool + `,"currency":"GBP"}`, "GEL", "GBP", 0},
		{"счёт явно", "add_expense", "купил торт за 10 с BOG", expenseTool + `,"account":"BOG","currency":"RUB"}`, "USD", "GEL", 1},
		{"валюта и счёт явно", "add_expense", "купил торт за 10 долларов с BOG", expenseTool + `,"account":"BOG"}`, "GEL", "USD", 1},
		{"основной счёт явно", "add_expense", "купил торт за 10 с основного счёта", expenseTool + `,"account":"Основной"}`, "GEL", "RUB", 0},
		{"рубли как настройка", "add_debt", "мне должен Имран 5", debtTool + `}`, "RUB", "RUB", 0},
		{"разделение", "split_bill", "торт за 10 на двоих", `{"total":10,"people":2,"category":"продукты"}`, "GEL", "GEL", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			store := memory.New()
			rates := followupRates{}
			expenses := budget.New(store, time.UTC).WithRates(rates).WithAccounts(gelAccounts{}).WithInputCurrency(inputCurrencies{7: tc.preference})
			debts := debt.New(store, time.UTC).WithRates(rates).WithAccounts(expenses)
			model := &scriptedLLM{messages: []llm.Message{
				{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "1", Function: llm.Function{Name: tc.tool, Arguments: tc.args}}}},
				{Role: "assistant", Content: "Готово."},
			}}
			a := New(model, expenses, time.UTC).WithDebts(debts)
			if _, err := a.Handle(ctx, 7, tc.text); err != nil {
				t.Fatal(err)
			}
			var result struct {
				ID           int64
				AccountID    *int64 `json:"account_id"`
				Source       *domain.OperationSource
				Currency     string
				Expense      *domain.Expense
				Error        string
				MoneyAccount *int64 `json:"money_account_id"`
			}
			for _, message := range a.histories[7].messages {
				if message.Role == "tool" {
					if err := json.Unmarshal([]byte(message.Content), &result); err != nil {
						t.Fatal(err)
					}
					break
				}
			}
			id, accountID, currency := result.ID, result.AccountID, result.Currency
			if result.Expense != nil {
				id, accountID = result.Expense.ID, result.Expense.AccountID
			}
			if tc.tool == "add_debt" {
				accountID = result.MoneyAccount
			}
			if result.Source != nil {
				currency = result.Source.Currency
			}
			if currency == "" {
				currency = "RUB"
			}
			if id == 0 || currency != tc.want || tc.accountID == 0 && accountID != nil || tc.accountID != 0 && (accountID == nil || *accountID != tc.accountID) {
				t.Fatalf("result = %+v; want currency %s, account %d", result, tc.want, tc.accountID)
			}
		})
	}
}

func TestRepeatedExpenseUsesInputCurrencyOverHistory(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	expenses := budget.New(store, time.UTC).WithRates(followupRates{}).WithInputCurrency(inputCurrencies{7: "GEL"})
	if _, err := expenses.Create(ctx, domain.CreateExpense{UserID: 7, Amount: 1000, Category: domain.Food, Comment: "Кофе"}); err != nil {
		t.Fatal(err)
	}
	a := New(&scriptedLLM{}, expenses, time.UTC)
	if reply, err := a.Handle(ctx, 7, "кофе 5"); err != nil || !strings.Contains(reply, "5 ₾") {
		t.Fatalf("reply = %q, err = %v", reply, err)
	}
}
