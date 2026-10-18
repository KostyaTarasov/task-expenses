package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Function struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}
type ToolCall struct {
	ID       string   `json:"id"`
	Type     string   `json:"type"`
	Function Function `json:"function"`
}
type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}
type Tool struct {
	Type     string       `json:"type"`
	Function ToolFunction `json:"function"`
}
type ToolFunction struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Parameters  any    `json:"parameters"`
}
type Client interface {
	Chat(context.Context, []Message, []Tool) (Message, error)
}
type OpenAI struct {
	baseURL, key, model string
	timeout             time.Duration
	temperature         float64
	client              *http.Client
}

func NewOpenAI(baseURL, key, model string, timeout time.Duration, temperature float64) *OpenAI {
	return &OpenAI{baseURL: strings.TrimRight(baseURL, "/"), key: key, model: model, timeout: timeout, temperature: temperature, client: &http.Client{Timeout: timeout}}
}

type request struct {
	Model       string    `json:"model"`
	Messages    []Message `json:"messages"`
	Tools       []Tool    `json:"tools,omitempty"`
	Temperature float64   `json:"temperature"`
}
type response struct {
	Choices []struct {
		Message Message `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (o *OpenAI) Chat(ctx context.Context, messages []Message, tools []Tool) (Message, error) {
	body, err := json.Marshal(request{Model: o.model, Messages: messages, Tools: tools, Temperature: o.temperature})
	if err != nil {
		return Message{}, err
	}
	url := o.baseURL
	if !strings.HasSuffix(url, "/chat/completions") {
		url += "/chat/completions"
	}
	var last error
	for attempt := 0; attempt < 2; attempt++ {
		if attempt == 1 {
			select {
			case <-ctx.Done():
				return Message{}, ctx.Err()
			case <-time.After(250 * time.Millisecond):
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
		if err != nil {
			return Message{}, err
		}
		req.Header.Set("Content-Type", "application/json")
		if o.key != "" {
			req.Header.Set("Authorization", "Bearer "+o.key)
		}
		res, err := o.client.Do(req)
		if err != nil {
			last = err
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(res.Body, 2<<20))
		res.Body.Close()
		if readErr != nil {
			return Message{}, readErr
		}
		if res.StatusCode == 429 || res.StatusCode >= 500 {
			last = fmt.Errorf("ошибка LLM: HTTP-статус %d", res.StatusCode)
			continue
		}
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			return Message{}, fmt.Errorf("ошибка LLM: HTTP-статус %d: %s", res.StatusCode, strings.TrimSpace(string(raw)))
		}
		var out response
		if err := json.Unmarshal(raw, &out); err != nil {
			return Message{}, fmt.Errorf("не удалось разобрать ответ LLM: %w", err)
		}
		if out.Error != nil {
			return Message{}, fmt.Errorf("ошибка LLM: %s", out.Error.Message)
		}
		if len(out.Choices) == 0 {
			return Message{}, fmt.Errorf("LLM не вернула варианты ответа")
		}
		return out.Choices[0].Message, nil
	}
	return Message{}, last
}
