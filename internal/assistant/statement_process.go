package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const (
	statementRowsToolName = "statement_rows"
	statementMaxWait      = 4 * time.Minute
	statementRetryMin     = time.Second
	statementRetryMax     = 60 * time.Second
	statementMaxRows      = maxStatementOperations
)

type statementOperation struct {
	Tool string          `json:"tool"`
	Args json.RawMessage `json:"args"`
}

type statementSkipped struct {
	Line   string `json:"line"`
	Reason string `json:"reason"`
}

type statementRowsArgs struct {
	Operations []statementOperation `json:"operations"`
	Skipped    []statementSkipped   `json:"skipped"`
}

var statementRowsTool = function(statementRowsToolName, "Вернуть разобранные операции банковской выписки без сохранения", objectSchema(map[string]jsonSchema{
	"operations": {Type: "array", Description: "Все читаемые операции выписки", Items: &jsonSchema{Type: "object", Properties: map[string]jsonSchema{
		"tool": {Type: "string", Enum: []string{"add_expense", "add_income"}},
		"args": {Type: "object"},
	}, Required: []string{"tool", "args"}}},
	"skipped": {Type: "array", Description: "Нечитаемые или неоднозначные строки, которые нельзя сохранить", Items: &jsonSchema{Type: "object", Properties: map[string]jsonSchema{
		"line":   {Type: "string", Description: "Исходный фрагмент строки"},
		"reason": {Type: "string", Description: "Почему строка не сохранена"},
	}}},
}, "operations"))

func (a *Agent) extractStatement(ctx context.Context, userID int64, text string, notify func(time.Duration)) (statementRowsArgs, error) {
	client := a.client
	if a.statement != nil {
		client = a.statement
	}
	prompt, err := render(a.userLanguage(ctx, userID), "statement_rows.tmpl", struct{ Categories, IncomeCategories string }{
		Categories:       joinCategories(domain.Categories),
		IncomeCategories: joinCategories(domain.IncomeCategories),
	})
	if err != nil {
		return statementRowsArgs{}, err
	}
	messages := []llm.Message{{Role: "system", Content: prompt}, {Role: "user", Content: text}}
	reserve := modelOutputReserveChars
	if c, ok := client.(interface{ OutputLimit() int }); ok {
		reserve = c.OutputLimit() * 2
	}
	modelInput, err := modelMessagesWithReserve(messages, []llm.Tool{statementRowsTool}, reserve)
	if err != nil {
		return statementRowsArgs{}, err
	}
	tools := []llm.Tool{statementRowsTool}

	var waited time.Duration
	for {
		response, err := client.Chat(ctx, modelInput, tools)
		if err == nil {
			rows, perr := parseStatementRows(response)
			if perr != nil {
				return statementRowsArgs{}, nil
			}
			return rows, nil
		}
		if ctx.Err() != nil {
			return statementRowsArgs{}, ctx.Err()
		}
		var limited *llm.RateLimitError
		if !errors.As(err, &limited) || !errors.Is(err, llm.ErrRateLimited) {
			return statementRowsArgs{}, err
		}
		wait := limited.RetryAfter
		if wait <= 0 {
			wait = statementRetryMin
		}
		wait = min(max(wait, statementRetryMin), statementRetryMax)
		if waited+wait > statementMaxWait {
			return statementRowsArgs{}, err
		}
		notify(wait)
		select {
		case <-ctx.Done():
			return statementRowsArgs{}, ctx.Err()
		case <-time.After(wait):
		}
		waited += wait
	}
}

func parseStatementRows(response llm.Message) (statementRowsArgs, error) {
	var raw []byte
	for _, call := range response.ToolCalls {
		if call.Function.Name == statementRowsToolName && len(strings.TrimSpace(call.Function.Arguments)) > 0 {
			raw = []byte(call.Function.Arguments)
			break
		}
	}
	if raw == nil {
		raw = []byte(strings.TrimSpace(response.Content))
	}
	if len(raw) == 0 {
		return statementRowsArgs{}, fmt.Errorf("модель не вернула операции выписки")
	}
	raw = trimJSON(raw)
	var rows statementRowsArgs
	if err := json.Unmarshal(raw, &rows); err != nil {
		return statementRowsArgs{}, fmt.Errorf("разобрать ответ модели по выписке: %w", err)
	}
	if len(rows.Operations) > statementMaxRows {
		return statementRowsArgs{}, fmt.Errorf("слишком много операций выписки: %d", len(rows.Operations))
	}
	return rows, nil
}

func trimJSON(raw []byte) []byte {
	s := strings.TrimSpace(string(raw))
	if start := strings.Index(s, "{"); start >= 0 {
		s = s[start:]
	}
	if i := strings.Index(s, "```"); i >= 0 {
		s = strings.TrimSpace(strings.TrimPrefix(s[:i], "```json"))
	}
	if end := strings.LastIndex(s, "}"); end >= 0 {
		s = s[:end+1]
	}
	return []byte(s)
}
