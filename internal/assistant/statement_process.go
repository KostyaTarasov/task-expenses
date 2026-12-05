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

func (a *Agent) ProcessStatement(ctx context.Context, userID int64, text string, notify func(time.Duration)) (string, error) {
	release, epoch := a.userLock(userID)
	defer release()

	notifyWait := notify
	if notifyWait == nil {
		notifyWait = func(time.Duration) {}
	}

	started := time.Now()
	ctx, usage := llm.WithUsage(ctx)
	defer func() {
		a.logger.Info("выписка разобрана", "user_id", userID, "ms", time.Since(started).Milliseconds(),
			"llm_calls", usage.Calls.Load(), "llm_attempts", usage.Attempts.Load(), "llm_failed_attempts", usage.FailedAttempts.Load(),
			"llm_429", usage.RateLimits.Load(), "llm_timeouts", usage.Timeouts.Load())
	}()

	now := a.now().In(a.location)
	ctx = context.WithValue(ctx, effectTurnKey{}, &effectTurn{})
	ctx = withUserText(ctx, text)
	ctx = WithPhotoIntent(ctx, "statement")
	ctx, security := a.beginSecurity(ctx, userID, text, now, epoch)
	defer func() { a.saveSecurity(userID, security, a.now()) }()
	ctx = withTurnText(ctx, text, nil, false)

	rows, err := a.extractStatement(ctx, userID, text, notifyWait)
	if err != nil {
		return "", err
	}

	done, failed := a.saveStatement(ctx, userID, rows.Operations, now)
	ocrFailed := OCRFailed(ctx)

	var b strings.Builder
	if len(done) == 0 {
		b.WriteString(replyStatementUnreadable)
	} else {
		intro := replyStatementSaved
		if failed > 0 || len(done) < len(rows.Operations) || ocrFailed > 0 {
			intro = replyPartial
		}
		b.WriteString(doneList(intro, done))
	}
	if ocrFailed > 0 {
		fmt.Fprintf(&b, "\n⚠️ Не удалось распознать скриншотов: %d. Пришли их ещё раз.", ocrFailed)
	}
	for _, skipped := range rows.Skipped {
		line := strings.TrimSpace(skipped.Line)
		reason := strings.TrimSpace(skipped.Reason)
		if line == "" && reason == "" {
			continue
		}
		b.WriteString("\n⚠️ Пропущено: ")
		if line != "" {
			b.WriteString(line)
			b.WriteString(" — ")
		}
		b.WriteString(reason)
	}
	reply := b.String()
	a.save(userID, []llm.Message{{Role: "user", Content: text}, {Role: "assistant", Content: reply}}, now)
	return reply, nil
}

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

func (a *Agent) saveStatement(ctx context.Context, userID int64, operations []statementOperation, now time.Time) (done []string, failed int) {
	calls := make([]llm.ToolCall, 0, len(operations))
	results := make([]llm.Message, 0, len(operations))
	for i, op := range operations {
		name := op.Tool
		if name != "add_expense" && name != "add_income" {
			failed++
			a.logger.Warn("операция выписки пропущена: неизвестный инструмент", "user_id", userID, "step", i+1, "tool", name)
			continue
		}
		args := strings.TrimSpace(string(op.Args))
		if args == "" {
			args = "{}"
		}
		call := llm.ToolCall{ID: fmt.Sprintf("statement-%d", i+1), Function: llm.Function{Name: name, Arguments: args}}
		result, _ := a.executeOnce(ctx, userID, call)
		calls = append(calls, call)
		results = append(results, llm.Message{Role: "tool", ToolCallID: call.ID, Content: result})
	}
	recordCreatedEntries(ctx, calls, results)
	done = writtenToday(calls, results, now)
	for i, result := range results {
		if len(writtenToday(calls[i:i+1], results[i:i+1], now)) == 0 {
			failed++
			a.logger.Warn("операция выписки не сохранена", "user_id", userID, "tool", calls[i].Function.Name, "result", result.Content)
		}
	}
	return done, failed
}
