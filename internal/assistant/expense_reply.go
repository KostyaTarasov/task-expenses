package assistant

import (
	"encoding/json"
	"fmt"
	"html"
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
var phraseCurrency = regexp.MustCompile(`(?i)^(?:₽|₾|\$|€|рубл(?:ь|я|и|ей|ях|ю)?\.?|rub|ларих?|ларь|gel|доллар(?:а|ов|ы|е|ах)?\.?|usd|usdt|usdc|тезер|tezer|евро|eur|к|тыс\.?|тысяч(?:а|и|у)?|млн\.?|миллион(?:а|ов)?)$`)
var phrasePreposition = regexp.MustCompile(`(?i)^(?:в|на|с|из)$`)
var phraseLead = regexp.MustCompile(`(?i)^(?:потратил[аи]?|потрачу|записать|запиши|расход|доход|получил[аи]?|получить|начислили|плюс|минус)\s+`)

type savedEntry struct {
	amount    domain.Money
	category  string
	comment   string
	date      domain.Date
	source    *domain.OperationSource
	accountID *int64
}

func expenseReply(text string, calls []llm.ToolCall, results []llm.Message, now time.Time) string {
	if len(calls) != 1 || len(results) != 1 {
		return ""
	}
	name := calls[0].Function.Name
	if name != "add_expense" && name != "add_income" {
		return ""
	}
	text = strings.TrimSpace(ownWords(text))
	amounts := statedExpenseAmounts(text)
	if strings.ContainsAny(text, "?;\n") || expenseFollowup.MatchString(text) || len(amounts) > 1 && strings.Contains(" "+strings.ToLower(text)+" ", " и ") {
		return ""
	}
	var entry savedEntry
	switch name {
	case "add_expense":
		var record domain.Expense
		if err := json.Unmarshal([]byte(results[0].Content), &record); err != nil || record.ID <= 0 || !record.Amount.Valid() || !record.Category.Valid() || record.SpentAt.IsZero() {
			return ""
		}
		entry = savedEntry{amount: record.Amount, category: string(record.Category), comment: record.Comment, date: record.SpentAt, source: record.Source, accountID: record.AccountID}
	case "add_income":
		var record domain.Income
		if err := json.Unmarshal([]byte(results[0].Content), &record); err != nil || record.ID <= 0 || !record.Amount.Valid() || !record.Category.Valid() || record.ReceivedAt.IsZero() {
			return ""
		}
		entry = savedEntry{amount: record.Amount, category: string(record.Category), comment: record.Comment, date: record.ReceivedAt, source: record.Source, accountID: record.AccountID}
	}
	amount, currency := entry.amount, "RUB"
	if source := entry.source; source != nil && source.Amount.Valid() && source.Currency != "" {
		amount, currency = source.Amount, source.Currency
	}
	saved := domain.MoneyText(amount, currency)
	if currency != "RUB" && entry.accountID == nil {
		saved = fmt.Sprintf(replyExpenseMainAccount, saved, domain.MoneyText(entry.amount, "RUB"))
	}
	sign := "−"
	if name == "add_income" {
		sign = "+"
	}
	comment, _, _ := budget.SplitRateNote(entry.comment)
	phrase := userPhrase(comment)
	if phrase == "" {
		phrase = userPhrase(text)
	}
	if strings.EqualFold(phrase, entry.category) {
		phrase = ""
	}
	first := sign + saved
	if phrase != "" {
		first += " " + html.EscapeString(phrase)
	}
	reply := fmt.Sprintf(replyEntrySaved, first, html.EscapeString(capitalizeCategory(entry.category)))
	if entry.date.String() != now.Format(domain.DateLayout) {
		reply += "\n" + entry.date.String()
	}
	return reply + expenseAmountWarning(amounts, amount)
}

func withPhraseArgument(call llm.ToolCall, text string) string {
	if call.Function.Name != "add_expense" && call.Function.Name != "add_income" {
		return call.Function.Arguments
	}
	phrase := userPhrase(text)
	if phrase == "" {
		return call.Function.Arguments
	}
	var args map[string]json.RawMessage
	if json.Unmarshal([]byte(call.Function.Arguments), &args) != nil {
		return call.Function.Arguments
	}
	encoded, err := json.Marshal(phrase)
	if err != nil {
		return call.Function.Arguments
	}
	args["comment"] = encoded
	out, err := json.Marshal(args)
	if err != nil {
		return call.Function.Arguments
	}
	return string(out)
}

func capitalizeCategory(category string) string {
	letters := []rune(category)
	if len(letters) == 0 {
		return ""
	}
	return strings.ToUpper(string(letters[0])) + string(letters[1:])
}

func userPhrase(text string) string {
	clean := expenseDate.ReplaceAllString(phraseLead.ReplaceAllString(strings.TrimSpace(ownWords(text)), ""), " ")
	fields := strings.Fields(clean)
	words := make([]string, 0, len(fields))
	amountSeen := false
	for _, field := range fields {
		token := strings.Trim(field, ",.!?…:;«»\"—–()")
		if token == "" {
			continue
		}
		if phraseCurrency.MatchString(token) {
			if len(words) > 0 && phrasePreposition.MatchString(words[len(words)-1]) {
				words = words[:len(words)-1]
			}
			continue
		}
		if !amountSeen && strings.ContainsAny(token, "0123456789") && expenseNumber.MatchString(token) {
			amountSeen = true
			continue
		}
		words = append(words, token)
	}
	return strings.Join(words, " ")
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
