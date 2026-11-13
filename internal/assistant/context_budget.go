package assistant

import (
	"encoding/json"
	"errors"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
)

const maxModelContextChars = 80000
const modelOutputReserveChars = 16384

func modelMessages(messages []llm.Message, toolsets ...[]llm.Tool) ([]llm.Message, error) {
	var tools []llm.Tool
	if len(toolsets) > 0 {
		tools = toolsets[0]
	}
	return modelMessagesWithReserve(messages, tools, modelOutputReserveChars)
}

func modelMessagesWithReserve(messages []llm.Message, tools []llm.Tool, reserve int) ([]llm.Message, error) {
	out := append([]llm.Message(nil), messages...)
	for i := range out {
		if out[i].Role == "tool" {
			out[i].Content = compactToolResult(out[i].Content, 4000)
		}
	}
	for modelRequestChars(out, tools)+reserve > maxModelContextChars {
		firstUser, nextUser := -1, -1
		for i, message := range out {
			if message.Role != "user" || message.Content == falseClaimNudge {
				continue
			}
			if firstUser < 0 {
				firstUser = i
			} else {
				nextUser = i
				break
			}
		}
		if nextUser < 0 {
			return nil, errors.New("слишком большой запрос: уточни человека или запись; уже выполненные действия сохраняются")
		}
		out = append(out[:firstUser:firstUser], out[nextUser:]...)
	}
	return out, nil
}

func modelRequestChars(messages []llm.Message, tools []llm.Tool) int {
	raw, err := json.Marshal(struct {
		Messages []llm.Message `json:"messages"`
		Tools    []llm.Tool    `json:"tools,omitempty"`
	}{messages, tools})
	if err != nil {
		return maxModelContextChars
	}
	return utf8.RuneCount(raw)
}
