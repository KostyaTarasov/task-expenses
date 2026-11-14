package assistant

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

var expenseNumber = regexp.MustCompile(`(?i)(\d+(?:[ \x{00a0}\x{202f}]\d{3})*(?:[.,]\d+)?)[ \x{00a0}\x{202f}]*(тысяч(?:а|и|у)?|тыс\.?|миллион(?:а|ов)?|млн\.?|[кk])?([\p{L}]*)`)
var expenseDate = regexp.MustCompile(`(?i)\d{4}-\d{2}-\d{2}|\d{1,2}[./]\d{1,2}[./]\d{2,4}|\d{1,2}\s+(?:января|февраля|марта|апреля|мая|июня|июля|августа|сентября|октября|ноября|декабря)(?:\s+\d{4})?`)
var expenseFollowup = regexp.MustCompile(`(?i)(?:^|[\s,])(?:сколько|покажи|посчитай|итого за|потом|затем|исправь|удали|верни|переведи)(?:[\s,.!?]|$)`)

func expenseReply(text string, calls []llm.ToolCall, results []llm.Message, now time.Time) string {
	if len(calls) != 1 || len(results) != 1 || calls[0].Function.Name != "add_expense" {
		return ""
	}
	text = strings.TrimSpace(ownWords(text))
	amounts := statedExpenseAmounts(text)
	if strings.ContainsAny(text, "?;\n") || expenseFollowup.MatchString(text) || len(amounts) > 1 && strings.Contains(" "+strings.ToLower(text)+" ", " и ") {
		return ""
	}
	var record domain.Expense
	if err := json.Unmarshal([]byte(results[0].Content), &record); err != nil || record.ID <= 0 || !record.Amount.Valid() || !record.Category.Valid() || record.SpentAt.IsZero() {
		return ""
	}
	amount, currency := record.Amount, "RUB"
	if source := record.Source; source != nil && source.Amount.Valid() && source.Currency != "" {
		amount, currency = source.Amount, source.Currency
	}
	saved := domain.MoneyText(amount, currency)
	if currency != "RUB" && record.AccountID == nil {
		saved = fmt.Sprintf(replyExpenseMainAccount, saved, domain.MoneyText(record.Amount, "RUB"))
	}
	reply := fmt.Sprintf(replyExpenseSaved, saved, record.Category)
	comment, _, _ := budget.SplitRateNote(record.Comment)
	if comment = strings.Join(strings.Fields(comment), " "); comment != "" && !strings.EqualFold(comment, string(record.Category)) {
		reply += " · " + comment
	}
	if record.SpentAt.String() != now.Format(domain.DateLayout) {
		reply += " · " + record.SpentAt.String()
	}
	return reply + "." + expenseAmountWarning(amounts, amount)
}

func expenseAmountWarning(amounts []domain.Money, saved domain.Money) string {
	if len(amounts) > 0 && !slices.Contains(amounts, saved) {
		return " " + replyExpenseAmountCheck
	}
	return ""
}

func statedExpenseAmounts(text string) []domain.Money {
	var amounts []domain.Money
	for _, match := range expenseNumber.FindAllStringSubmatch(expenseDate.ReplaceAllString(text, " "), -1) {
		amount, err := domain.ParseMoney(match[1])
		if err != nil {
			continue
		}
		multiplier := domain.Money(1)
		if match[3] == "" {
			switch suffix := strings.ToLower(match[2]); {
			case suffix == "к", suffix == "k", strings.HasPrefix(suffix, "тыс"):
				multiplier = 1000
			case strings.HasPrefix(suffix, "млн"), strings.HasPrefix(suffix, "миллион"):
				multiplier = 1_000_000
			}
		}
		if amount <= math.MaxInt64/multiplier {
			amounts = append(amounts, amount*multiplier)
		}
	}
	return amounts
}
