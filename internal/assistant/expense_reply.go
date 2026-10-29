package assistant

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

var simpleExpenseText = regexp.MustCompile(`(?i)^(?:расход|потратил|потратила|запиши расход)\s+([0-9]+(?:[.,][0-9]{1,2})?)\s+(лари|gel|₾|рублей|рубля|рубль|руб|rub|₽|долларов|доллара|доллар|usd|\$|евро|eur|€)\s+на\s+(.+?)\.?$`)

func expenseReply(text string, calls []llm.ToolCall, results []llm.Message, now time.Time) string {
	match := simpleExpenseText.FindStringSubmatch(strings.TrimSpace(text))
	if match == nil || len(calls) != 1 || len(results) != 1 || calls[0].Function.Name != "add_expense" {
		return ""
	}
	amount, err := domain.ParseMoney(match[1])
	if err != nil || !amount.Valid() {
		return ""
	}
	var record domain.Expense
	if json.Unmarshal([]byte(results[0].Content), &record) != nil || record.ID <= 0 || record.Source == nil {
		return ""
	}
	source := record.Source
	if source.Amount != amount || source.Currency != mentionedCurrency(match[2]) || !strings.EqualFold(string(record.Category), match[3]) || record.SpentAt.Format("2006-01-02") != now.Format("2006-01-02") {
		return ""
	}
	unit := map[string]string{"RUB": "₽", "GEL": "₾", "USD": "$", "EUR": "€"}[source.Currency]
	return fmt.Sprintf("Записано: %s %s на %s.", strings.ReplaceAll(source.Amount.String(), ".", ","), unit, record.Category)
}
