package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

var incomeCategories = names(domain.IncomeCategories)

var addIncomeTool = tool{
	spec: function("add_income", "Создать доход", objectSchema(map[string]jsonSchema{
		"amount":            {Type: "number", Description: "Сумма в валюте currency"},
		"currency":          {Type: "string", Description: "Код явно указанной валюты суммы: RUB, GEL для лари, USD, EUR… Если валюту не назвали, пропусти поле"},
		"category":          {Type: "string", Enum: incomeCategories},
		"received_at":       {Type: "string", Description: "YYYY-MM-DD"},
		"comment":           {Type: "string"},
		"account":           accountParameter,
		"confirm_duplicate": {Type: "boolean", Description: "true только после подтверждения пользователя, что нужна ещё одна такая же запись"},
	}, "amount", "category")),
	run: (*Agent).addIncome,
}

var listIncomesTool = tool{
	spec: function("list_incomes", "Найти доходы текущего пользователя и посчитать итог", objectSchema(map[string]jsonSchema{
		"date_from": {Type: "string"},
		"date_to":   {Type: "string"},
		"category":  {Type: "string", Enum: incomeCategories},
		"query":     {Type: "string"},
		"order":     {Type: "string", Enum: []string{"by_date", "by_added"}},
		"limit":     {Type: "integer"},
	})),
	run: (*Agent).listIncomes,
}

var updateIncomeTool = tool{
	spec: function("update_income", "Изменить доход текущего пользователя", objectSchema(map[string]jsonSchema{
		"id":          {Type: "integer"},
		"amount":      {Type: "number", Description: "Сумма в валюте currency"},
		"currency":    {Type: "string", Description: "Исправить валюту (GEL, USD, EUR, RUB); без amount сохраняется исходное число"},
		"category":    {Type: "string", Enum: incomeCategories},
		"received_at": {Type: "string"},
		"comment":     {Type: "string"},
		"account":     {Type: "string", Description: "Перенести на счёт с этим названием; «Основной» — на основной"},
	}, "id")),
	run: (*Agent).updateIncome,
}

var deleteIncomeTool = tool{
	spec: function("delete_income", "Удалить доход текущего пользователя", objectSchema(map[string]jsonSchema{
		"id": {Type: "integer"},
	}, "id")),
	run: (*Agent).deleteIncome,
}

type addIncomeArgs struct {
	ConfirmDuplicate bool                  `json:"confirm_duplicate"`
	Amount           json.RawMessage       `json:"amount"`
	Currency         string                `json:"currency"`
	Category         domain.IncomeCategory `json:"category"`
	ReceivedAt       *string               `json:"received_at"`
	Comment          string                `json:"comment"`
	Account          string                `json:"account"`
}

func (a *Agent) addIncome(ctx context.Context, userID int64, raw string) string {
	if a.investments != nil && mentionsOpening(userText(ctx)) {
		return toolError(fmt.Errorf("доход не записан: это стартовые накопления, их нужно записать через set_opening_balance"))
	}
	if debtor, err := a.debtorNamed(ctx, userID, ownWords(userText(ctx))); err != nil {
		return toolError(err)
	} else if debtor != "" {
		return toolError(fmt.Errorf("доход не записан: %s должен пользователю, деньги от должника — возврат долга. Найди долг через list_debts и вызови repay_debt; если это точно не возврат, спроси пользователя и запиши доход после его ответа", debtor))
	}
	var in addIncomeArgs
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	amount, err := domain.ParseMoneyJSON(in.Amount)
	if err != nil {
		return toolError(err)
	}
	date, err := parseToolDate(in.ReceivedAt, a.expenses)
	if err != nil {
		return toolError(err)
	}
	currency, account, err := a.operationPlacement(ctx, userID, in.Currency, in.Account)
	if err != nil {
		return currencyError(err)
	}
	if statementMode(ctx) && in.Category == domain.Deposits {
		return encoded(map[string]any{"skipped": true, "reason": "deposit_interest_auto", "category": in.Category, "amount": amount, "comment": in.Comment, "date": date})
	}
	income, err := a.expenses.CreateIncome(ctx, domain.CreateIncome{UserID: userID, Amount: amount, Category: in.Category, ReceivedAt: date, Comment: in.Comment, Currency: currency, AccountID: account, AllowDuplicate: in.ConfirmDuplicate})
	if err != nil {
		if statementMode(ctx) && errors.Is(err, domain.ErrDuplicate) {
			return encoded(map[string]any{"skipped": true, "reason": "duplicate", "amount": amount, "category": in.Category, "comment": in.Comment, "date": date})
		}
		return writeError(err)
	}
	return encoded(income)
}

func (a *Agent) debtorNamed(ctx context.Context, userID int64, text string) (string, error) {
	if a.debts == nil || text == "" {
		return "", nil
	}
	list, err := a.debts.List(ctx, domain.DebtFilter{UserID: userID})
	if err != nil {
		return "", err
	}
	for _, d := range slices.Concat(list.Items, list.Outgoing, list.Unsent) {
		if d.Direction == domain.OwedToMe && d.Remaining > 0 && mentionsName(text, d.Counterparty, d.Account) {
			return d.Counterparty, nil
		}
	}
	return "", nil
}

type listIncomeArgs struct {
	DateFrom *string                `json:"date_from"`
	DateTo   *string                `json:"date_to"`
	Category *domain.IncomeCategory `json:"category"`
	Query    string                 `json:"query"`
	Order    string                 `json:"order"`
	Limit    int                    `json:"limit"`
}

func (a *Agent) listIncomes(ctx context.Context, userID int64, raw string) string {
	var in listIncomeArgs
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	from, err := parseToolDate(in.DateFrom, a.expenses)
	if err != nil {
		return toolError(err)
	}
	to, err := parseToolDate(in.DateTo, a.expenses)
	if err != nil {
		return toolError(err)
	}
	f := domain.IncomeFilter{UserID: &userID, Category: in.Category, Query: in.Query, Order: in.Order, Limit: in.Limit}
	if in.DateFrom != nil {
		f.From = &from
	}
	if in.DateTo != nil {
		f.To = &to
	}
	list, err := a.expenses.ListIncomes(ctx, f)
	if err != nil {
		return toolError(err)
	}
	return encoded(list)
}

type updateIncomeArgs struct {
	ID         int64                  `json:"id"`
	Amount     json.RawMessage        `json:"amount"`
	Currency   string                 `json:"currency"`
	Category   *domain.IncomeCategory `json:"category"`
	ReceivedAt *string                `json:"received_at"`
	Comment    *string                `json:"comment"`
	Account    string                 `json:"account"`
}

func (a *Agent) updateIncome(ctx context.Context, userID int64, raw string) string {
	var in updateIncomeArgs
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	amount, account, receivedAt, err := a.updateValues(ctx, userID, in.Amount, in.Account, in.ReceivedAt)
	if err != nil {
		return toolError(err)
	}
	update := domain.UpdateIncome{Amount: amount, Currency: in.Currency, Category: in.Category, ReceivedAt: receivedAt, Comment: in.Comment, AccountID: account}
	income, err := a.expenses.UpdateIncome(ctx, in.ID, &userID, update)
	if err != nil {
		return toolError(err)
	}
	return encoded(income)
}

func (a *Agent) deleteIncome(ctx context.Context, userID int64, raw string) string {
	var in struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	income, err := a.expenses.DeleteIncome(ctx, in.ID, &userID)
	if err != nil {
		return toolError(err)
	}
	return encoded(map[string]any{"deleted": true, "income": income})
}
