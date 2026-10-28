package assistant

import (
	"fmt"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
)

const maxModelContextChars = 36000

func modelMessages(messages []llm.Message) ([]llm.Message, error) {
	out := append([]llm.Message(nil), messages...)
	for i := range out {
		if out[i].Role == "tool" {
			out[i].Content = compactToolResult(out[i].Content, 4000)
		}
	}
	for historyChars(out) > maxModelContextChars {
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
			return nil, fmt.Errorf("Слишком большой запрос: уточните человека или запись. Уже выполненные действия сохраняются")
		}
		out = append(out[:firstUser:firstUser], out[nextUser:]...)
	}
	return out, nil
}
