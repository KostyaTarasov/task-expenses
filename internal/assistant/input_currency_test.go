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

type inputCurrencies map[int64]domain.InputCurrency

func (f inputCurrencies) InputCurrency(_ context.Context, userID int64, _ bool) (domain.InputCurrency, error) {
	return f[userID], nil
}

func (f inputCurrencies) SetInputCurrency(_ context.Context, userID int64, setting domain.InputCurrency) error {
	f[userID] = setting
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

type currencyWallets struct {
	budget.AccountRepository
	accounts []domain.AccountTotals
}

func (w *currencyWallets) ListAccounts(_ context.Context, userID *int64) ([]domain.AccountTotals, error) {
	var accounts []domain.AccountTotals
	for _, account := range w.accounts {
		if userID != nil && account.UserID == *userID {
			accounts = append(accounts, account)
		}
	}
	return accounts, nil
}

func (w *currencyWallets) CreateAccount(_ context.Context, in domain.CreateAccount) (domain.Account, error) {
	account := domain.Account{ID: int64(len(w.accounts) + 1), UserID: in.UserID, Name: in.Name, Currency: in.Currency, OpeningBalance: in.OpeningBalance}
	w.accounts = append(w.accounts, domain.AccountTotals{Account: account})
	return account, nil
}

func (w *currencyWallets) GetAccount(ctx context.Context, id int64, userID *int64) (domain.Account, error) {
	accounts, err := w.ListAccounts(ctx, userID)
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

func TestExistingUserWithoutCurrencyRemembersFirstStatedCurrency(t *testing.T) {
	ctx := context.Background()
	userID := int64(7)
	settings := inputCurrencies{userID: {Code: "", Pending: false}}
	expenses := budget.New(memory.New(), time.UTC).WithRates(followupRates{}).WithInputCurrency(settings)
	model := &scriptedLLM{messages: []llm.Message{securityResponse(securityCall("add_expense", `{"amount":5,"currency":"GEL","category":"продукты","comment":"кофе"}`))}}
	a := New(model, expenses, time.UTC)
	if reply, err := a.Handle(ctx, userID, "кофе 5 лари"); err != nil || !strings.Contains(reply, "5 ₾") {
		t.Fatalf("reply=%q err=%v", reply, err)
	}
	if got := settings[userID]; got.Code != "GEL" || got.Pending {
		t.Fatalf("first stated currency not remembered: %+v", got)
	}
	model.messages = []llm.Message{securityResponse(securityCall("add_expense", `{"amount":10,"currency":"USD","category":"продукты","comment":"чай"}`))}
	if reply, err := a.Handle(ctx, userID, "чай 10 долларов"); err != nil || !strings.Contains(reply, "10 $") {
		t.Fatalf("reply=%q err=%v", reply, err)
	}
	if got := settings[userID]; got.Code != "GEL" {
		t.Fatalf("one-time currency overwrote the default: %+v", got)
	}
}

func TestCurrencyAnswerRemembersDefaultWithoutDeferredCall(t *testing.T) {
	ctx := context.Background()
	userID := int64(7)
	settings := inputCurrencies{userID: {Pending: true}}
	expenses := budget.New(memory.New(), time.UTC).WithRates(followupRates{}).WithInputCurrency(settings)
	model := &scriptedLLM{messages: []llm.Message{
		{Role: "assistant", Content: "В какой валюте — рубли, лари или другая?"},
		{Role: "assistant", Content: "Хорошо."},
		securityResponse(securityCall("add_expense", `{"amount":6,"category":"продукты","comment":"кофе"}`)),
	}}
	a := New(model, expenses, time.UTC)
	if reply, err := a.Handle(ctx, userID, "кофе 5"); err != nil || !strings.Contains(reply, "валют") {
		t.Fatalf("reply=%q err=%v", reply, err)
	}
	if reply, err := a.Handle(ctx, userID, "лари"); err != nil || !strings.Contains(reply, "Хорошо") {
		t.Fatalf("answer reply=%q err=%v", reply, err)
	}
	if got := settings[userID]; got.Code != "GEL" {
		t.Fatalf("answer to currency question not remembered: %+v", got)
	}
	if reply, err := a.Handle(ctx, userID, "кофе 6"); err != nil || !strings.Contains(reply, "6 ₾") {
		t.Fatalf("next reply=%q err=%v", reply, err)
	}
}

func TestTurnPromptIncludesConfiguredInputCurrency(t *testing.T) {
	ctx := context.Background()
	expenses := budget.New(memory.New(), time.UTC).WithInputCurrency(inputCurrencies{7: {Code: "GEL"}})
	a := New(&scriptedLLM{}, expenses, time.UTC)
	prompt, err := a.turnPrompt(ctx, time.Now(), 7, topics{}, "кофе 5")
	if err != nil || !strings.Contains(prompt, "Валюта ввода по умолчанию — GEL") {
		t.Fatalf("prompt = %q, err = %v", prompt, err)
	}
}

func TestFirstCurrencyAndMove(t *testing.T) {
	for _, first := range []string{"кофе 5", "кофе 5 в ларих"} {
		t.Run(first, func(t *testing.T) {
			ctx := context.Background()
			userID := int64(7)
			wallets := &currencyWallets{}
			expenses := budget.New(memory.New(), time.UTC).WithRates(followupRates{}).WithAccounts(wallets).WithInputCurrency(inputCurrencies{userID: {Pending: true}})
			model := &scriptedLLM{messages: []llm.Message{securityResponse(securityCall("add_expense", `{"amount":5,"category":"продукты","comment":"кофе"}`))}}
			a := New(model, expenses, time.UTC)
			reply, err := a.Handle(ctx, userID, first)
			if err != nil {
				t.Fatal(err)
			}
			if first == "кофе 5" {
				if reply != replyChooseFirstCurrency || len(wallets.accounts) != 0 {
					t.Fatalf("first reply = %q, wallets = %+v", reply, wallets.accounts)
				}
				before, err := expenses.List(ctx, domain.ExpenseFilter{UserID: &userID})
				if err != nil || before.TotalCount != 0 {
					t.Fatalf("saved before currency choice: %+v %v", before, err)
				}
				reply, err = a.Handle(ctx, userID, "в лари")
				if err != nil {
					t.Fatal(err)
				}
			}
			if !strings.Contains(reply, "5 ₾") || len(model.seen) != 1 {
				t.Fatalf("reply = %q, model calls = %d", reply, len(model.seen))
			}
			setting, err := expenses.InputCurrency(ctx, userID)
			if err != nil || setting.Pending || setting.Code != "GEL" || setting.AccountID == nil || len(wallets.accounts) != 1 || wallets.accounts[0].OpeningBalance != 0 {
				t.Fatalf("first setting = %+v, wallets = %+v, err = %v", setting, wallets.accounts, err)
			}
			if reply, err := a.Handle(ctx, userID, "кофе 6"); err != nil || !strings.Contains(reply, "6 ₾") {
				t.Fatalf("next reply = %q, err = %v", reply, err)
			}
			model.messages = []llm.Message{securityResponse(securityCall("add_expense", `{"amount":5000,"category":"продукты","comment":"торт"}`))}
			if reply, err := a.Handle(ctx, userID, "торт 5000 драм"); err != nil || !strings.Contains(reply, "5 000 AMD") {
				t.Fatalf("one-time reply = %q, err = %v", reply, err)
			}
			current, err := expenses.InputCurrency(ctx, userID)
			if err != nil || current.Code != "GEL" || len(wallets.accounts) != 1 {
				t.Fatalf("one-time payment changed wallet: %+v, err = %v", current, err)
			}
			moved, err := expenses.SetInputCurrency(ctx, userID, "AMD", false)
			if err != nil || moved.AccountID == nil || *moved.AccountID == *setting.AccountID || len(wallets.accounts) != 2 {
				t.Fatalf("move = %+v, wallets = %+v, err = %v", moved, wallets.accounts, err)
			}
			if reply, err := a.Handle(ctx, userID, "кофе 700"); err != nil || !strings.Contains(reply, "700 AMD") {
				t.Fatalf("after move = %q, err = %v", reply, err)
			}
			list, err := expenses.List(ctx, domain.ExpenseFilter{UserID: &userID})
			if err != nil || list.TotalCount != 4 {
				t.Fatalf("expenses = %+v, err = %v", list, err)
			}
			for _, e := range list.Items {
				want := *setting.AccountID
				if e.Source.Currency == "AMD" && e.Source.Amount == 70000 {
					want = *moved.AccountID
				}
				if e.AccountID == nil || *e.AccountID != want {
					t.Fatalf("expense placed on wrong account: %+v", e)
				}
			}
		})
	}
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
			expenses := budget.New(store, time.UTC).WithRates(rates).WithAccounts(gelAccounts{}).WithInputCurrency(inputCurrencies{7: {Code: tc.preference}})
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
	expenses := budget.New(store, time.UTC).WithRates(followupRates{}).WithInputCurrency(inputCurrencies{})
	userID := int64(7)
	old, err := expenses.Create(ctx, domain.CreateExpense{UserID: userID, Amount: 1000, Category: domain.Food, Comment: "Кофе"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := expenses.SetInputCurrency(ctx, userID, "GEL", false); err != nil {
		t.Fatal(err)
	}
	a := New(&scriptedLLM{}, expenses, time.UTC)
	if reply, err := a.Handle(ctx, userID, "кофе 5"); err != nil || !strings.Contains(reply, "5 ₾ (150 ₽ по курсу ЦБ на «Основном»)") {
		t.Fatalf("reply = %q, err = %v", reply, err)
	}
	unchanged, err := expenses.Get(ctx, old.ID, &userID)
	if err != nil || unchanged.Amount != old.Amount || unchanged.Source == nil || unchanged.Source.Currency != "RUB" {
		t.Fatalf("previous expense = %+v, err = %v", unchanged, err)
	}
	list, err := expenses.List(ctx, domain.ExpenseFilter{UserID: &userID})
	if err != nil || list.TotalCount != 2 {
		t.Fatalf("expenses = %+v, err = %v", list, err)
	}
	for _, expense := range list.Items {
		if expense.ID != old.ID && (expense.AccountID != nil || expense.Amount != 15000 || expense.Source == nil || expense.Source.Currency != "GEL" || expense.Source.Amount != 500) {
			t.Fatalf("foreign expense = %+v", expense)
		}
	}
}

func TestCurrencyChoiceWithPendingAndMultipleAccounts(t *testing.T) {
	ctx := context.Background()
	userID := int64(7)
	wallets := &currencyWallets{
		accounts: []domain.AccountTotals{
			{Account: domain.Account{ID: 1, UserID: userID, Name: "TBC", Currency: "GEL"}},
			{Account: domain.Account{ID: 2, UserID: userID, Name: "BOG", Currency: "GEL"}},
		},
	}
	settings := inputCurrencies{userID: {Pending: true}}
	expenses := budget.New(memory.New(), time.UTC).WithRates(followupRates{}).WithAccounts(wallets).WithInputCurrency(settings)
	model := &scriptedLLM{messages: []llm.Message{securityResponse(securityCall("add_expense", `{"amount":5,"category":"продукты","comment":"кофе"}`))}}
	a := New(model, expenses, time.UTC)

	choiceCtx, choice := WithCurrencyChoice(ctx)
	if _, _, err := a.HandleWithEffects(choiceCtx, userID, "кофе 5"); err != nil {
		t.Fatal(err)
	}
	if !choice.Remember || len(choice.Calls) != 1 || len(choice.Currencies) < 2 {
		t.Fatalf("choice = %+v", choice)
	}

	tbcID := int64(1)
	reply, _, err := a.ApplyCurrencyChoice(ctx, userID, *choice, "GEL", true, &tbcID)
	if err != nil || !strings.Contains(reply, "<b>−5 ₾ кофе</b>\n( Продукты )") {
		t.Fatalf("ApplyCurrencyChoice reply = %q, err = %v", reply, err)
	}
	if len(wallets.accounts) != 2 {
		t.Fatalf("unexpected wallet created: %+v", wallets.accounts)
	}
	if settings[userID].Code != "GEL" || settings[userID].AccountID == nil || *settings[userID].AccountID != 1 {
		t.Fatalf("setting = %+v", settings[userID])
	}
	list, err := expenses.List(ctx, domain.ExpenseFilter{UserID: &userID})
	if err != nil || list.TotalCount != 1 || list.Items[0].AccountID == nil || *list.Items[0].AccountID != 1 {
		t.Fatalf("expenses = %+v, err = %v", list, err)
	}

	reply, err = a.Handle(ctx, userID, "кофе 8")
	if err != nil || !strings.Contains(reply, "<b>−8 ₾ кофе</b>\n( Продукты )") {
		t.Fatalf("repeat reply = %q, err = %v", reply, err)
	}
	list, _ = expenses.List(ctx, domain.ExpenseFilter{UserID: &userID})
	if list.TotalCount != 2 || list.Items[0].AccountID == nil || *list.Items[0].AccountID != 1 {
		t.Fatalf("repeat expense = %+v", list.Items)
	}
}

func TestCurrencyChoiceAmbiguousCardsPromptAndOneTimeChoice(t *testing.T) {
	ctx := context.Background()
	userID := int64(7)
	wallets := &currencyWallets{
		accounts: []domain.AccountTotals{
			{Account: domain.Account{ID: 1, UserID: userID, Name: "TBC", Currency: "GEL"}},
			{Account: domain.Account{ID: 2, UserID: userID, Name: "BOG", Currency: "GEL"}},
		},
	}
	settings := inputCurrencies{userID: {Code: "GEL"}}
	store := memory.New()
	expenses := budget.New(store, time.UTC).WithRates(followupRates{}).WithAccounts(wallets).WithInputCurrency(settings)
	_, _ = expenses.Create(ctx, domain.CreateExpense{UserID: userID, Amount: 500, Currency: "GEL", Category: domain.Food, Comment: "Кофе"})
	model := &scriptedLLM{messages: []llm.Message{securityResponse(securityCall("add_expense", `{"amount":5,"currency":"GEL","category":"продукты","comment":"кофе"}`))}}
	a := New(model, expenses, time.UTC)

	choiceCtx, choice := WithCurrencyChoice(ctx)
	reply, _, err := a.HandleWithEffects(choiceCtx, userID, "кофе 5")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(reply, "На какой счёт") || choice.Currency != "GEL" || len(choice.Accounts) != 2 || !choice.Remember {
		t.Fatalf("reply = %q, choice = %+v", reply, choice)
	}

	bogID := int64(2)
	if _, _, err := a.ApplyCurrencyChoice(ctx, userID, *choice, "GEL", choice.Remember, &bogID); err != nil {
		t.Fatal(err)
	}
	if settings[userID].AccountID == nil || *settings[userID].AccountID != 2 {
		t.Fatalf("setting = %+v; want AccountID=2", settings[userID])
	}

	settings[userID] = domain.InputCurrency{Code: ""}
	model2 := &scriptedLLM{messages: []llm.Message{securityResponse(securityCall("add_expense", `{"amount":4,"category":"продукты","comment":"чай"}`))}}
	a2 := New(model2, expenses, time.UTC)
	choiceCtx2, choice2 := WithCurrencyChoice(ctx)
	if _, _, err := a2.HandleWithEffects(choiceCtx2, userID, "чай 4"); err != nil {
		t.Fatal(err)
	}
	if !choice2.Remember {
		t.Fatalf("expected remembered choice for Code=\"\": %+v", choice2)
	}
	if _, _, err := a2.ApplyCurrencyChoice(ctx, userID, *choice2, "RUB", choice2.Remember, nil); err != nil {
		t.Fatal(err)
	}
	if settings[userID].Code != "RUB" {
		t.Fatalf("first choice should become default currency: %+v", settings[userID])
	}
}
