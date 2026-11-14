package assistant

import (
	"encoding/json"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
)

type currencyQuestionResult struct {
	Ask      bool `json:"needs_currency"`
	Remember bool `json:"remember_currency"`
}

func currencyQuestionFrom(result string) currencyQuestionResult {
	var question currencyQuestionResult
	if err := json.Unmarshal([]byte(result), &question); err != nil {
		return currencyQuestionResult{}
	}
	return question
}

func pendingCurrencyCall(history []llm.Message, text string) (*llm.ToolCall, string) {
	code, _ := currencyFollowup(text)
	if code == "" {
		code = strings.ToUpper(strings.TrimSpace(text))
	}
	if !budget.ValidCurrency(code) {
		return nil, ""
	}
	if len(history) == 0 || history[len(history)-1].Role != "assistant" ||
		!strings.HasSuffix(history[len(history)-1].Content, replyChooseFirstCurrency) {
		return nil, ""
	}
	var waiting string
	var resume *llm.ToolCall
	questions := 0
	for i := len(history) - 2; i >= 0 && history[i].Role != "user"; i-- {
		message := history[i]
		if message.Role == "tool" && currencyQuestionFrom(message.Content).Remember {
			questions++
			waiting = message.ToolCallID
		}
		for _, call := range message.ToolCalls {
			if waiting != "" && call.ID == waiting {
				call.ID += "-currency"
				resume = &call
			}
		}
	}
	if questions != 1 {
		return nil, code
	}
	return resume, code
}
