package assistant

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

var repeatedExpense = regexp.MustCompile(`(?i)^([\p{L}]+(?:[ -][\p{L}]+){0,4}) +([0-9]+(?:[ \x{00a0}\x{202f}][0-9]{3})*(?:[.,][0-9]{1,2})?)(?: *([кk]|₽|\$|€|₾|руб(?:ль|ля|лей)?\.?|rub|usdt|usd|eur|gel|лари|доллар(?:а|ов)?|евро|юсдт|тезер))?$`)
var expenseContextWords = regexp.MustCompile(`(?i)(?:^| )(?:не|вчера|позавчера|сегодня|завтра|вместо|отмени|поправь|исправь|удали|сколько|по|на|за|перевод|переведи|долг|должен|вернул|зарплата|премия|доход)(?: |$)`)

func (a *Agent) repeatExpense(ctx context.Context, userID int64, text string, history []llm.Message, now time.Time) (string, bool) {
	if a.expenses == nil {
		return "", false
	}
	match := repeatedExpense.FindStringSubmatch(strings.TrimSpace(text))
	if match == nil || expenseContextWords.MatchString(match[1]) || asksToCorrect(text) {
		return "", false
	}
	amountText, suffix := match[2], strings.ToLower(match[3])
	if suffix == "к" || suffix == "k" {
		amountText += "к"
	}
	amount, err := domain.ParseMoney(amountText)
	if err != nil {
		return "", false
	}
	comment := strings.Join(strings.Fields(match[1]), " ")
	stated := mentionedCurrency(suffix)
	if stated == "" {
		setting, err := a.expenses.InputCurrency(ctx, userID)
		if err != nil || setting.Pending {
			return "", false
		}
		stated = setting.Code
	}
	category, currency, found := a.expenses.RememberedExpense(ctx, userID, comment, stated)
	if !found {
		return "", false
	}
	ctx = withCurrency(ctx, stated)
	if _, _, err := a.operationPlacement(ctx, userID, currency, ""); err != nil {
		return "", false
	}
	args := encoded(addArgs{Amount: json.RawMessage(amount.String()), Category: category, Currency: currency, Comment: comment})
	call := llm.ToolCall{ID: "repeat-expense", Type: "function", Function: llm.Function{Name: "add_expense", Arguments: args}}
	calls := []llm.ToolCall{call}
	results, freshCalls, freshResults := a.runCalls(ctx, userID, calls)
	recordCreatedEntries(ctx, freshCalls, freshResults)
	messages := append(append([]llm.Message(nil), history...),
		llm.Message{Role: "user", Content: text}, llm.Message{Role: "assistant", ToolCalls: calls})
	messages = append(messages, results...)
	reply := expenseReply(text, calls, results, now)
	if reply == "" {
		var failure struct {
			Duplicate bool `json:"duplicate"`
		}
		reply = replyNotSaved
		if json.Unmarshal([]byte(results[0].Content), &failure) == nil && failure.Duplicate {
			reply = replyRepeatExpenseDuplicate
		}
	}
	return a.saveReply(userID, messages, reply, now), true
}
