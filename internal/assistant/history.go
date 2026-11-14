package assistant

import (
	"encoding/json"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
)

func forHistory(messages []llm.Message) []llm.Message {
	var out []llm.Message
	for _, message := range messages {
		if message.Role != "system" && message.Content != falseClaimNudge {
			out = append(out, message)
		}
	}
	return out
}

func trimHistory(messages []llm.Message, maxMessages int) []llm.Message {
	if len(messages) <= maxMessages {
		return messages
	}

	starts := make([]int, 0, len(messages))
	for index, message := range messages {
		if message.Role == "user" {
			starts = append(starts, index)
		}
	}
	if len(starts) == 0 {
		return nil
	}

	start := starts[0]
	for _, nextStart := range starts[1:] {
		if len(messages)-start <= maxMessages {
			break
		}
		start = nextStart
	}
	return append([]llm.Message(nil), messages[start:]...)
}

func compactHistory(messages []llm.Message, maxToolChars, maxChars int) []llm.Message {
	compacted := make([]llm.Message, len(messages))
	copy(compacted, messages)
	for i, message := range compacted {
		if message.Role == "tool" {
			compacted[i].Content = compactToolResult(message.Content, maxToolChars)
		}
	}
	for historyChars(compacted) > maxChars {
		next := -1
		for i := 1; i < len(compacted); i++ {
			if compacted[i].Role == "user" {
				next = i
				break
			}
		}
		if next < 0 {
			return boundedTurnSummary(compacted, maxChars)
		}
		compacted = compacted[next:]
	}
	return compacted
}

func historyChars(messages []llm.Message) int {
	total := 0
	for _, message := range messages {
		total += len([]rune(message.Content))
		for _, call := range message.ToolCalls {
			total += len([]rune(call.Function.Arguments))
		}
	}
	return total
}

func compactToolResult(content string, maxChars int) string {
	budget := max(maxChars*2, 1500)
	if len([]rune(content)) <= maxChars {
		return content
	}
	decoder := json.NewDecoder(strings.NewReader(content))
	decoder.UseNumber()
	var value any
	if decoder.Decode(&value) == nil {
		value = identityOnly(value)
		if summary, ok := value.(map[string]any); ok {
			summary["summary_incomplete"] = true
		} else {
			value = map[string]any{"items": value, "summary_incomplete": true}
		}
		if b, err := json.Marshal(value); err == nil && len([]rune(string(b))) <= budget {
			return string(b)
		}
		for keep := 20; keep >= 0; keep /= 2 {
			reduced := reduceSummary(value, keep)
			summary := map[string]any{"summary_incomplete": true, "data": reduced}
			if b, err := json.Marshal(summary); err == nil && len([]rune(string(b))) <= budget {
				return string(b)
			}
			if keep == 0 {
				break
			}
		}
	}
	b, _ := json.Marshal(map[string]any{"summary_incomplete": true, "error": "Результат не помещается в контекст. Запроси записи по имени или id и загрузи детали заново."})
	return string(b)
}

var identityKeys = map[string]bool{
	"id": true, "items": true, "events": true, "lots": true, "positions": true, "debts": true, "deposit": true, "holding": true, "debt": true, "payment": true, "payments": true,
	"bank": true, "comment": true, "name": true, "account": true, "ticker": true, "counterparty": true, "category": true, "kind": true,
	"amount": true, "principal": true, "balance": true, "quantity": true, "currency": true, "rate_bp": true, "state": true,
	"opened_at": true, "spent_at": true, "received_at": true, "bought_at": true, "happened_at": true, "lent_at": true, "due_at": true, "paid_at": true, "error": true,
	"direction": true, "status": true, "remaining": true, "remaining_rub": true, "repaid": true, "awaiting_confirmation": true, "confirmed": true,
	"invites": true, "outgoing": true, "settlements": true, "settlement_requests": true, "settlement_request": true, "incoming": true,
	"owed_to_me_rub": true, "i_owe_rub": true, "net_rub": true, "residual_amount": true, "residual_currency": true, "residual_direction": true, "additional_amount": true,
	"warning": true, "needs_confirmation": true, "duplicate": true, "same_person": true, "deleted": true, "left": true, "total_count": true, "more": true, "next_offset": true, "offset": true, "limit": true,
	"payments_total_count": true, "payments_more": true, "next_payment_offset": true, "summary_incomplete": true, "counts": true, "data": true, "payment_offset": true, "previous_payment_offset": true, "debt_id": true, "instruction": true, "next": true,
	"active": true, "capitalization": true, "payout": true, "started_at": true, "deposited": true, "paid_interest": true, "expenses": true, "income": true, "expense": true, "needs_currency": true,
	"asset_type": true, "type": true, "source": true, "rate": true,
	"remember_currency": true, "income_amount": true, "expense_amount": true, "saved": true, "total": true, "free_cash": true, "assets_value": true, "deposits_value": true, "invested_in_assets": true, "invested_in_deposits": true,
}

func identityOnly(value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := map[string]any{}
		for key, item := range v {
			if (identityKeys[key] || financialScalar(key, item) || strings.HasSuffix(key, "_total_count") || strings.HasSuffix(key, "_more")) && item != nil && item != "" {
				out[key] = identityOnly(item)
			}
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = identityOnly(item)
		}
		return out
	}
	return value
}

func financialScalar(key string, value any) bool {
	switch key {
	case "user_id", "created_by", "creator_id", "creditor_id", "debtor_id", "invitee_id", "counterparty_id":
		return false
	}
	switch value.(type) {
	case json.Number, bool:
		return true
	}
	return false
}

func reduceSummary(value any, keep int) any {
	switch v := value.(type) {
	case map[string]any:
		out := map[string]any{}
		for key, item := range v {
			out[key] = reduceSummary(item, keep)
			if list, ok := item.([]any); ok && len(list) > keep {
				out[key+"_total_count"] = len(list)
				out[key+"_more"] = true
			}
		}
		return out
	case []any:
		n := min(len(v), keep)
		out := make([]any, n)
		for i := range out {
			out[i] = reduceSummary(v[i], keep)
		}
		return out
	case string:
		runes := []rune(v)
		if len(runes) > 160 {
			return string(runes[:160]) + "…"
		}
	}
	return value
}

func boundedTurnSummary(messages []llm.Message, maxChars int) []llm.Message {
	type action struct {
		Name   string `json:"name"`
		Result any    `json:"result"`
	}
	names := map[string]string{}
	var actions []action
	for _, message := range messages {
		for _, call := range message.ToolCalls {
			names[call.ID] = call.Function.Name
		}
		if message.Role != "tool" {
			continue
		}
		decoder := json.NewDecoder(strings.NewReader(message.Content))
		decoder.UseNumber()
		var result any
		if decoder.Decode(&result) == nil {
			actions = append(actions, action{names[message.ToolCallID], identityOnly(result)})
		}
	}
	for keep := 4; keep >= 0; keep-- {
		for count := min(len(actions), 16); count >= 0; count-- {
			selected := actions[len(actions)-count:]
			snapshot := make([]action, len(selected))
			for i, item := range selected {
				snapshot[i] = action{item.Name, reduceSummary(item.Result, keep)}
			}
			raw, err := json.Marshal(map[string]any{"history_incomplete": true, "actions": snapshot, "instruction": "Часть истории опущена. Перед изменением уточни запись и проверь её инструментом чтения"})
			if err != nil {
				continue
			}
			summary := []llm.Message{{Role: "assistant", Content: string(raw)}}
			if historyChars(summary) <= maxChars {
				return summary
			}
		}
	}
	return nil
}
