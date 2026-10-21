package assistant

import (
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
			if runes := []rune(message.Content); len(runes) > maxToolChars {
				compacted[i].Content = string(runes[:maxToolChars]) + "…"
			}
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
