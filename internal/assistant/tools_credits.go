package assistant

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

var addCreditTool = tool{
	spec: function("add_credit", "Создать график ежемесячного платежа по кредиту", objectSchema(map[string]jsonSchema{
		"name":    {Type: "string", Description: "Короткое название: ипотека, автокредит и т. п."},
		"amount":  {Type: "number", Description: "Размер ежемесячного платежа в рублях"},
		"due_day": {Type: "integer", Description: "День месяца, до которого нужно внести платёж, от 1 до 31"},
	}, "name", "amount", "due_day")),
	run: (*Agent).addCredit,
}

var listCreditsTool = tool{
	spec: function("list_credits", "Показать графики платежей по кредитам текущего пользователя", objectSchema(map[string]jsonSchema{
		"include_inactive": {Type: "boolean"},
	})),
	run: (*Agent).listCredits,
}

var updateCreditTool = tool{
	spec: function("update_credit", "Изменить, приостановить или возобновить график платежа по кредиту текущего пользователя", objectSchema(map[string]jsonSchema{
		"id":      {Type: "integer"},
		"name":    {Type: "string"},
		"amount":  {Type: "number", Description: "Ежемесячный платёж в рублях"},
		"due_day": {Type: "integer", Description: "День платежа от 1 до 31"},
		"active":  {Type: "boolean", Description: "false — приостановить напоминания, true — возобновить"},
	}, "id")),
	run: (*Agent).updateCredit,
}

var deleteCreditTool = tool{
	spec: function("delete_credit", "Удалить график платежа по кредиту текущего пользователя навсегда; уже записанные расходы по нему остаются", objectSchema(map[string]jsonSchema{
		"id": {Type: "integer"},
	}, "id")),
	run: (*Agent).deleteCredit,
}

func (a *Agent) addCredit(ctx context.Context, userID int64, raw string) string {
	var in struct {
		Name   string          `json:"name"`
		Amount json.RawMessage `json:"amount"`
		DueDay int             `json:"due_day"`
	}
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	currency := mentionedCurrency(userText(ctx))
	if currency != "" && currency != "RUB" {
		return toolError(fmt.Errorf("%w: сумма платежа по кредиту сейчас должна быть в рублях", domain.ErrValidation))
	}
	amount, err := domain.ParseMoneyJSON(in.Amount)
	if err != nil {
		return toolError(err)
	}
	credit, err := a.credits.Create(ctx, domain.CreateCredit{UserID: userID, Name: in.Name, Amount: amount, DueDay: in.DueDay})
	if err != nil {
		return toolError(err)
	}
	return encoded(credit)
}

func (a *Agent) listCredits(ctx context.Context, userID int64, raw string) string {
	var in struct {
		IncludeInactive bool `json:"include_inactive"`
	}
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	credits, err := a.credits.List(ctx, userID, in.IncludeInactive)
	if err != nil {
		return toolError(err)
	}
	return encoded(map[string]any{"items": credits})
}

func (a *Agent) updateCredit(ctx context.Context, userID int64, raw string) string {
	var in struct {
		ID     int64           `json:"id"`
		Name   *string         `json:"name"`
		Amount json.RawMessage `json:"amount"`
		DueDay *int            `json:"due_day"`
		Active *bool           `json:"active"`
	}
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	update := domain.UpdateCredit{Name: in.Name, DueDay: in.DueDay, Active: in.Active}
	if in.Amount != nil {
		amount, err := domain.ParseMoneyJSON(in.Amount)
		if err != nil {
			return toolError(err)
		}
		update.Amount = &amount
	}
	credit, err := a.credits.Update(ctx, in.ID, userID, update)
	if err != nil {
		return toolError(err)
	}
	return encoded(credit)
}

func (a *Agent) deleteCredit(ctx context.Context, userID int64, raw string) string {
	var in struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	credit, err := a.credits.Delete(ctx, in.ID, userID)
	if err != nil {
		return toolError(err)
	}
	return encoded(map[string]any{"deleted": credit})
}
