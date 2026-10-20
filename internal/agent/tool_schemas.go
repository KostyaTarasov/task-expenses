package agent

import (
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/KostyaTarasov/task-expenses/internal/llm"
)

type jsonSchema struct {
	Type                 string                `json:"type"`
	Description          string                `json:"description,omitempty"`
	Enum                 []string              `json:"enum,omitempty"`
	Properties           map[string]jsonSchema `json:"properties,omitempty"`
	Items                *jsonSchema           `json:"items,omitempty"`
	Required             []string              `json:"required,omitempty"`
	AdditionalProperties *bool                 `json:"additionalProperties,omitempty"`
}

func tools() []llm.Tool {
	categories := make([]string, 0, len(domain.Categories))
	for _, category := range domain.Categories {
		categories = append(categories, string(category))
	}
	incomeCategories := make([]string, 0, len(domain.IncomeCategories))
	for _, category := range domain.IncomeCategories {
		incomeCategories = append(incomeCategories, string(category))
	}

	return []llm.Tool{
		{
			Type: "function",
			Function: llm.ToolFunction{
				Name:        "add_expense",
				Description: "Создать расход",
				Parameters: objectSchema(map[string]jsonSchema{
					"amount":            {Type: "number", Description: "Сумма в валюте currency"},
					"currency":          {Type: "string", Description: "Код валюты суммы: RUB (по умолчанию), USD, EUR…"},
					"category":          {Type: "string", Enum: categories},
					"spent_at":          {Type: "string", Description: "YYYY-MM-DD"},
					"comment":           {Type: "string"},
					"confirm_duplicate": {Type: "boolean", Description: "true только после подтверждения пользователя, что нужна ещё одна такая же запись"},
				}, "amount", "category"),
			},
		},
		{
			Type: "function",
			Function: llm.ToolFunction{
				Name:        "add_income",
				Description: "Создать доход",
				Parameters: objectSchema(map[string]jsonSchema{
					"amount":            {Type: "number", Description: "Сумма в валюте currency"},
					"currency":          {Type: "string", Description: "Код валюты суммы: RUB (по умолчанию), USD, EUR…"},
					"category":          {Type: "string", Enum: incomeCategories},
					"received_at":       {Type: "string", Description: "YYYY-MM-DD"},
					"comment":           {Type: "string"},
					"confirm_duplicate": {Type: "boolean", Description: "true только после подтверждения пользователя, что нужна ещё одна такая же запись"},
				}, "amount", "category"),
			},
		},
		{
			Type: "function",
			Function: llm.ToolFunction{
				Name:        "list_expenses",
				Description: "Найти расходы текущего пользователя и посчитать итог",
				Parameters: objectSchema(map[string]jsonSchema{
					"date_from": {Type: "string"},
					"date_to":   {Type: "string"},
					"category":  {Type: "string", Enum: categories},
					"query":     {Type: "string"},
					"order":     {Type: "string", Enum: []string{"by_date", "by_added"}},
					"limit":     {Type: "integer"},
				}),
			},
		},
		{
			Type: "function",
			Function: llm.ToolFunction{
				Name:        "list_incomes",
				Description: "Найти доходы текущего пользователя и посчитать итог",
				Parameters: objectSchema(map[string]jsonSchema{
					"date_from": {Type: "string"},
					"date_to":   {Type: "string"},
					"category":  {Type: "string", Enum: incomeCategories},
					"query":     {Type: "string"},
					"order":     {Type: "string", Enum: []string{"by_date", "by_added"}},
					"limit":     {Type: "integer"},
				}),
			},
		},
		{
			Type: "function",
			Function: llm.ToolFunction{
				Name:        "update_expense",
				Description: "Изменить расход текущего пользователя",
				Parameters: objectSchema(map[string]jsonSchema{
					"id":       {Type: "integer"},
					"amount":   {Type: "number", Description: "Сумма в валюте currency"},
					"currency": {Type: "string", Description: "Код валюты суммы: RUB (по умолчанию), USD, EUR…"},
					"category": {Type: "string", Enum: categories},
					"spent_at": {Type: "string"},
					"comment":  {Type: "string"},
				}, "id"),
			},
		},
		{
			Type: "function",
			Function: llm.ToolFunction{
				Name:        "update_income",
				Description: "Изменить доход текущего пользователя",
				Parameters: objectSchema(map[string]jsonSchema{
					"id":          {Type: "integer"},
					"amount":      {Type: "number", Description: "Сумма в валюте currency"},
					"currency":    {Type: "string", Description: "Код валюты суммы: RUB (по умолчанию), USD, EUR…"},
					"category":    {Type: "string", Enum: incomeCategories},
					"received_at": {Type: "string"},
					"comment":     {Type: "string"},
				}, "id"),
			},
		},
		{
			Type: "function",
			Function: llm.ToolFunction{
				Name:        "delete_expense",
				Description: "Удалить расход текущего пользователя",
				Parameters: objectSchema(map[string]jsonSchema{
					"id": {Type: "integer"},
				}, "id"),
			},
		},
		{
			Type: "function",
			Function: llm.ToolFunction{
				Name:        "delete_income",
				Description: "Удалить доход текущего пользователя",
				Parameters: objectSchema(map[string]jsonSchema{
					"id": {Type: "integer"},
				}, "id"),
			},
		},
		{
			Type: "function",
			Function: llm.ToolFunction{
				Name:        "get_balance",
				Description: "Бюджет текущего пользователя за период: доходы, расходы, сколько отложено, сколько из этого вложено в инвестиции и вклады и сколько осталось деньгами",
				Parameters: objectSchema(map[string]jsonSchema{
					"date_from": {Type: "string"},
					"date_to":   {Type: "string"},
				}),
			},
		},
	}
}

func objectSchema(properties map[string]jsonSchema, required ...string) jsonSchema {
	disallowAdditionalProperties := false
	return jsonSchema{
		Type:                 "object",
		Properties:           properties,
		Required:             required,
		AdditionalProperties: &disallowAdditionalProperties,
	}
}
