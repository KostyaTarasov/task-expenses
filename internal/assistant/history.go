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
			break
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
	if len([]rune(content)) <= maxChars {
		return content
	}
	decoder := json.NewDecoder(strings.NewReader(content))
	decoder.UseNumber()
	var value any
	if decoder.Decode(&value) == nil {
		if b, err := json.Marshal(identityOnly(value)); err == nil && len([]rune(string(b))) <= maxChars*2 {
			return string(b)
		}
	}
	return string([]rune(content)[:maxChars]) + "…"
}

var identityKeys = map[string]bool{
	"id": true, "items": true, "events": true, "lots": true, "positions": true, "debts": true, "deposit": true, "holding": true,
	"bank": true, "comment": true, "name": true, "account": true, "ticker": true, "counterparty": true, "category": true, "kind": true,
	"amount": true, "principal": true, "balance": true, "quantity": true, "currency": true, "rate_bp": true, "state": true,
	"opened_at": true, "spent_at": true, "received_at": true, "bought_at": true, "happened_at": true, "error": true,
}

func identityOnly(value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := map[string]any{}
		for key, item := range v {
			if identityKeys[key] && item != nil && item != "" {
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
