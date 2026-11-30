package assistant

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

var expenseCategories = names(domain.Categories)

var addExpenseTool = tool{
	spec: function("add_expense", "Создать расход", objectSchema(map[string]jsonSchema{
		"amount":            {Type: "number", Description: "Сумма в валюте currency"},
		"currency":          {Type: "string", Description: "Код явно указанной валюты суммы: RUB, GEL для лари, USD, EUR… Если валюту не назвали, пропусти поле"},
		"category":          {Type: "string", Enum: expenseCategories},
		"spent_at":          {Type: "string", Description: "YYYY-MM-DD"},
		"comment":           {Type: "string"},
		"account":           accountParameter,
		"confirm_duplicate": {Type: "boolean", Description: "true только после подтверждения пользователя, что нужна ещё одна такая же запись"},
	}, "amount", "category")),
	run: (*Agent).add,
}

var listExpensesTool = tool{
	spec: function("list_expenses", "Найти расходы текущего пользователя и посчитать итог", objectSchema(map[string]jsonSchema{
		"date_from": {Type: "string"},
		"date_to":   {Type: "string"},
		"category":  {Type: "string", Enum: expenseCategories},
		"query":     {Type: "string"},
		"order":     {Type: "string", Enum: []string{"by_date", "by_added"}},
		"limit":     {Type: "integer"},
	})),
	run: (*Agent).list,
}

var updateExpenseTool = tool{
	spec: function("update_expense", "Изменить расход текущего пользователя", objectSchema(map[string]jsonSchema{
		"id":       {Type: "integer"},
		"amount":   {Type: "number", Description: "Сумма в валюте currency"},
		"currency": {Type: "string", Description: "Исправить валюту (GEL, USD, EUR, RUB); без amount сохраняется исходное число"},
		"category": {Type: "string", Enum: expenseCategories},
		"spent_at": {Type: "string"},
		"comment":  {Type: "string"},
		"account":  {Type: "string", Description: "Перенести на счёт с этим названием; «Основной» — на основной"},
	}, "id")),
	run: (*Agent).update,
}

var deleteExpenseTool = tool{
	spec: function("delete_expense", "Удалить расход текущего пользователя", objectSchema(map[string]jsonSchema{
		"id": {Type: "integer"},
	}, "id")),
	run: (*Agent).delete,
}

var getBalanceTool = tool{
	spec: function("get_balance", "Бюджет текущего пользователя за период: доходы, расходы, сколько отложено, сколько из этого вложено в инвестиции и вклады и сколько осталось деньгами", objectSchema(map[string]jsonSchema{
		"date_from": {Type: "string"},
		"date_to":   {Type: "string"},
	})),
	run: (*Agent).balance,
}

type addArgs struct {
	ConfirmDuplicate bool            `json:"confirm_duplicate"`
	Amount           json.RawMessage `json:"amount"`
	Currency         string          `json:"currency"`
	Category         domain.Category `json:"category"`
	SpentAt          *string         `json:"spent_at"`
	Comment          string          `json:"comment"`
	Account          string          `json:"account"`
}

func (a *Agent) add(ctx context.Context, userID int64, raw string) string {
	var in addArgs
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	amount, err := domain.ParseMoneyJSON(in.Amount)
	if err != nil {
		return toolError(err)
	}
	date, err := parseToolDate(in.SpentAt, a.expenses)
	if err != nil {
		return toolError(err)
	}
	in.Category = householdCategory(ctx, in.Category, in.Comment)
	if !explicitCategoryInText(ctx) && a.expenses != nil {
		if remembered, ok := a.expenses.RememberedCategory(ctx, userID, in.Comment); ok {
			in.Category = remembered
		}
	}
	currency, account, err := a.operationPlacement(ctx, userID, in.Currency, in.Account)
	if err != nil {
		return currencyError(err)
	}
	e, err := a.expenses.Create(ctx, domain.CreateExpense{UserID: userID, Amount: amount, Category: in.Category, SpentAt: date, Comment: in.Comment, Currency: currency, AccountID: account, AllowDuplicate: in.ConfirmDuplicate})
	if err != nil {
		if statementMode(ctx) && errors.Is(err, domain.ErrDuplicate) {
			return encoded(map[string]any{"skipped": true, "reason": "duplicate", "amount": amount, "category": in.Category, "comment": in.Comment, "date": date})
		}
		return writeError(err)
	}
	return encoded(e)
}

type listArgs struct {
	DateFrom *string          `json:"date_from"`
	DateTo   *string          `json:"date_to"`
	Category *domain.Category `json:"category"`
	Query    string           `json:"query"`
	Order    string           `json:"order"`
	Limit    int              `json:"limit"`
}

func (a *Agent) list(ctx context.Context, userID int64, raw string) string {
	var in listArgs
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
	f := domain.ExpenseFilter{UserID: &userID, Category: in.Category, Query: in.Query, Order: in.Order, Limit: in.Limit}
	if in.DateFrom != nil {
		f.From = &from
	}
	if in.DateTo != nil {
		f.To = &to
	}
	list, err := a.expenses.List(ctx, f)
	if err != nil {
		return toolError(err)
	}
	return encoded(list)
}

type updateArgs struct {
	ID       int64            `json:"id"`
	Amount   json.RawMessage  `json:"amount"`
	Currency string           `json:"currency"`
	Category *domain.Category `json:"category"`
	SpentAt  *string          `json:"spent_at"`
	Comment  *string          `json:"comment"`
	Account  string           `json:"account"`
}

func (a *Agent) update(ctx context.Context, userID int64, raw string) string {
	var in updateArgs
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	amount, account, spentAt, err := a.updateValues(ctx, userID, in.Amount, in.Account, in.SpentAt)
	if err != nil {
		return toolError(err)
	}
	u := domain.UpdateExpense{Amount: amount, Currency: in.Currency, Category: in.Category, SpentAt: spentAt, Comment: in.Comment, AccountID: account}
	e, err := a.expenses.Update(ctx, in.ID, &userID, u)
	if err != nil {
		return toolError(err)
	}
	return encoded(e)
}

func (a *Agent) delete(ctx context.Context, userID int64, raw string) string {
	var in struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	e, err := a.expenses.Delete(ctx, in.ID, &userID)
	if err != nil {
		return toolError(err)
	}
	return encoded(map[string]any{"deleted": true, "expense": e})
}

type balanceArgs struct {
	DateFrom *string `json:"date_from"`
	DateTo   *string `json:"date_to"`
}

func (a *Agent) balance(ctx context.Context, userID int64, raw string) string {
	var in balanceArgs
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
	f := domain.SummaryFilter{UserID: &userID}
	if in.DateFrom != nil {
		f.From = &from
	}
	if in.DateTo != nil {
		f.To = &to
	}
	summary, err := a.expenses.Summary(ctx, f)
	if err != nil {
		return toolError(err)
	}
	if a.investments == nil {
		return encoded(summary)
	}
	budget, err := a.investments.Budget(ctx, &userID, f.From, f.To, summary)
	if err != nil {
		return toolError(err)
	}
	return encoded(budget)
}
