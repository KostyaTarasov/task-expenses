package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const currencyCorrectionQuestion = "Какую запись исправить? Назови покупку или человека и сумму. Новую запись я не добавлял."
const currencyCorrectionNeeded = "В какой валюте была сумма? Например, лари, доллары или евро."

var currencyCorrectionSequence atomic.Uint64

func currencyFollowup(text string) (string, bool) {
	if strings.IndexFunc(text, unicode.IsDigit) >= 0 || strings.Contains(text, "?") || strings.Contains(text, photoMarker) {
		return "", false
	}
	words := strings.FieldsFunc(strings.ReplaceAll(strings.ToLower(text), "ё", "е"), func(r rune) bool {
		return !unicode.IsLetter(r) && !strings.ContainsRune("₽$€₾₸֏₺฿£", r)
	})
	if len(words) == 0 || len(words) > 18 {
		return "", false
	}
	allowed := " это было был была были в не а нет ой там же валюта валюту валюте на исправь исправьте поправь поправьте я имел имела имелось виду сумма долг расход доход указал указала ошибся ошиблась уточнение точнее извини извините пожалуйста надо нужно "
	currency, seen, negative := "", false, false
	for _, word := range words {
		if word == "валюта" || word == "валюте" || word == "валюту" {
			seen = true
		}
		switch word {
		case "не":
			negative = true
		case "а":
			negative = false
		}
		if code := mentionedCurrency(word); code != "" {
			seen = true
			if !negative {
				if currency != "" && currency != code {
					return "", false
				}
				currency = code
			}
		} else if !strings.Contains(allowed, " "+word+" ") {
			return "", false
		}
	}
	return currency, seen
}

func correctionTarget(history []llm.Message) (string, int64, bool) {
	start := len(history)
	for start > 0 {
		start--
		if history[start].Role == "user" {
			break
		}
	}
	if start == len(history) {
		return "", 0, false
	}
	last := history[len(history)-1].Content
	if last == currencyCorrectionNeeded || strings.HasPrefix(last, "Не удалось исправить валюту") {
		return correctionTarget(history[:start])
	}
	names := map[string]string{}
	name, id, count, pending, failed, otherWorkflow := "", int64(0), 0, false, false, false
	for _, message := range history[start:] {
		for _, call := range message.ToolCalls {
			if _, writes := writeTools[call.Function.Name]; writes {
				names[call.ID] = call.Function.Name
			}
		}
		operation := names[message.ToolCallID]
		if message.Role != "tool" || operation == "" {
			continue
		}
		switch operation {
		case "add_expense", "update_expense", "add_income", "update_income", "add_debt", "update_debt", "split_bill":
		default:
			otherWorkflow = true
		}
		var result struct {
			ID            int64           `json:"id"`
			Error         json.RawMessage `json:"error"`
			NeedsCurrency bool            `json:"needs_currency"`
		}
		if json.Unmarshal([]byte(message.Content), &result) != nil || len(result.Error) > 0 && string(result.Error) != "null" {
			pending = pending || result.NeedsCurrency
			failed = true
			continue
		}
		switch operation {
		case "add_expense", "update_expense":
			operation = "update_expense"
		case "add_income", "update_income":
			operation = "update_income"
		case "add_debt", "update_debt":
			operation = "update_debt"
		default:
			failed = true
			continue
		}
		if result.ID <= 0 {
			failed = true
		} else if operation != name || result.ID != id {
			name, id, count = operation, result.ID, count+1
		}
	}
	askedCurrency := history[len(history)-1].Role == "assistant" && strings.Contains(strings.ToLower(last), "валют") && strings.Contains(last, "?")
	if count == 0 && (pending || otherWorkflow || askedCurrency) {
		return "", 0, true
	}
	if count != 1 || failed {
		return "", 0, false
	}
	return name, id, false
}

func (a *Agent) correctCurrency(ctx context.Context, userID int64, text string, history []llm.Message, now time.Time) (string, []int64, bool) {
	currency, followup := currencyFollowup(text)
	if !followup {
		return "", nil, false
	}
	name, id, pending := correctionTarget(history)
	if pending {
		return "", nil, false
	}
	newHistory := append(append([]llm.Message(nil), history...), llm.Message{Role: "user", Content: text})
	reply := currencyCorrectionQuestion
	if id > 0 && currency == "" {
		reply = currencyCorrectionNeeded
	}
	var debtIDs []int64
	if id > 0 && currency != "" {
		var value any
		var err error
		fingerprint := fmt.Sprintf("currency:%s:%d:%s", name, id, currency)
		stored := a.persistentEffect(ctx, userID, fingerprint, func(effectCtx context.Context) string {
			ctx = effectCtx
			switch name {
			case "update_expense":
				value, err = a.expenses.Update(ctx, id, &userID, domain.UpdateExpense{Currency: currency})
			case "update_income":
				value, err = a.expenses.UpdateIncome(ctx, id, &userID, domain.UpdateIncome{Currency: currency})
			case "update_debt":
				if a.debts == nil {
					return toolError(fmt.Errorf("%w: долги недоступны", domain.ErrValidation))
				}
				var debt domain.Debt
				debt, err = a.debts.Update(ctx, id, userID, domain.UpdateDebt{Currency: currency})
				value = debt
				if err == nil && debt.Status == domain.DebtPersonal {
					debtIDs = []int64{debt.ID}
				}
			}
			if err != nil {
				return encoded(map[string]any{"error": err.Error(), "validation": errors.Is(err, domain.ErrValidation) || errors.Is(err, domain.ErrNotFound) || errors.Is(err, domain.ErrDebtNotFound)})
			}
			return encoded(value)
		})
		if err == nil {
			var failure struct {
				Error      string `json:"error"`
				Validation bool   `json:"validation"`
			}
			if decodeErr := json.Unmarshal([]byte(stored), &failure); decodeErr != nil {
				err = decodeErr
			} else if failure.Error != "" {
				err = errors.New(failure.Error)
				if failure.Validation {
					err = fmt.Errorf("%w: %s", domain.ErrValidation, failure.Error)
				}
			} else {
				switch name {
				case "update_expense":
					var record domain.Expense
					err = json.Unmarshal([]byte(stored), &record)
					value = record
				case "update_income":
					var record domain.Income
					err = json.Unmarshal([]byte(stored), &record)
					value = record
				case "update_debt":
					var record domain.Debt
					err = json.Unmarshal([]byte(stored), &record)
					value = record
					if record.Status == domain.DebtPersonal {
						debtIDs = []int64{record.ID}
					}
				}
			}
		}
		if err != nil {
			reply = "Не удалось исправить валюту. Проверь запись в боте или веб-панели перед повтором."
			if errors.Is(err, domain.ErrValidation) || errors.Is(err, domain.ErrNotFound) || errors.Is(err, domain.ErrDebtNotFound) {
				reply = "Не удалось исправить валюту: " + withoutIDs(humanize(err.Error()))
			}
			a.logger.Warn("не удалось уточнить валюту записи", "error", err, "user_id", userID)
		} else {
			args := fmt.Sprintf(`{"id":%d,"currency":%q}`, id, currency)
			call := llm.ToolCall{ID: fmt.Sprintf("currency-%d", currencyCorrectionSequence.Add(1)), Type: "function", Function: llm.Function{Name: name, Arguments: args}}
			result := llm.Message{Role: "tool", ToolCallID: call.ID, Content: encoded(value)}
			newHistory = append(newHistory, llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{call}}, result)
			var amount domain.Money
			switch record := value.(type) {
			case domain.Expense:
				amount = record.Amount
				if record.Source != nil && record.Source.Currency != "RUB" && record.Source.Amount.Valid() {
					amount = record.Source.Amount
				} else if _, original, code := budget.SplitRateNote(record.Comment); code != "" {
					amount = original
				}
			case domain.Income:
				amount = record.Amount
				if record.Source != nil && record.Source.Currency != "RUB" && record.Source.Amount.Valid() {
					amount = record.Source.Amount
				} else if _, original, code := budget.SplitRateNote(record.Comment); code != "" {
					amount = original
				}
			case domain.Debt:
				amount = record.Amount
			}
			unit := map[string]string{"RUB": "₽", "GEL": "лари", "USD": "$", "EUR": "€"}[currency]
			reply = fmt.Sprintf("Исправил валюту: %s %s.\n", amount, unit) + strings.Join(completedWrites([]llm.ToolCall{call}, []llm.Message{result}), "\n")
			if len(debtIDs) > 0 {
				reply += "\nОтправь исправленный долг кнопками ниже."
			}
			reply = fixAmounts(humanize(reply))
		}
	}
	newHistory = append(newHistory, llm.Message{Role: "assistant", Content: reply})
	a.save(userID, newHistory, now)
	return reply, debtIDs, true
}
