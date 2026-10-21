package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode"
)

var ErrRateLimited = errors.New("ошибка LLM: превышен лимит запросов")

var ErrDailyLimit = fmt.Errorf("%w: суточный лимит бесплатных моделей", ErrRateLimited)

const maxRetryWait = 10 * time.Second

type RateLimitError struct {
	RetryAfter time.Duration
	Details    string
}

func (e *RateLimitError) Error() string {
	return fmt.Sprintf("%v: повторить через %v: %s", ErrRateLimited, e.RetryAfter, e.Details)
}

func (e *RateLimitError) Unwrap() error { return ErrRateLimited }

var ErrDegenerate = errors.New("ошибка LLM: модель зациклилась")

var errAccountDailyLimit = fmt.Errorf("%w: на весь аккаунт", ErrDailyLimit)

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
type endpoint struct {
	baseURL, key, model string
}

type OpenAI struct {
	endpoints   []endpoint
	timeout     time.Duration
	temperature float64
	client      *http.Client
}

func NewOpenAI(baseURL, key, model string, timeout time.Duration, temperature float64) *OpenAI {
	o := &OpenAI{timeout: timeout, temperature: temperature, client: &http.Client{Timeout: timeout}}
	return o.WithFallback(baseURL, key, model)
}

func (o *OpenAI) WithFallback(baseURL, key, models string) *OpenAI {
	for _, name := range strings.Split(models, ",") {
		if name = strings.TrimSpace(name); name != "" {
			o.endpoints = append(o.endpoints, endpoint{baseURL: strings.TrimRight(baseURL, "/"), key: key, model: name})
		}
	}
	return o
}

func (o *OpenAI) Chat(ctx context.Context, messages []Message, tools []Tool) (Message, error) {
	if len(o.endpoints) == 0 {
		return Message{}, fmt.Errorf("ошибка LLM: модель не задана")
	}
	var failures []error
	exhausted := map[string]bool{}
	allLimits, allDaily := true, true
	var soonest time.Duration
	for _, e := range o.endpoints {
		if exhausted[e.baseURL] {
			continue
		}
		message, err := o.chat(ctx, e, messages, tools)
		if err == nil && degenerate(message.Content) {
			err = ErrDegenerate
		}
		if err == nil {
			return message, nil
		}
		if ctx.Err() != nil {
			return Message{}, err
		}
		if len(o.endpoints) == 1 {
			return Message{}, err
		}
		if errors.Is(err, errAccountDailyLimit) {
			exhausted[e.baseURL] = true
		}
		allLimits = allLimits && errors.Is(err, ErrRateLimited)
		var limited *RateLimitError
		if errors.As(err, &limited) && limited.RetryAfter > 0 && (soonest == 0 || limited.RetryAfter < soonest) {
			soonest = limited.RetryAfter
		}
		allDaily = allDaily && errors.Is(err, ErrDailyLimit)
		failures = append(failures, fmt.Errorf("%s: %v", e.model, err))
	}
	details := errors.Join(failures...)
	switch {
	case allDaily:
		return Message{}, fmt.Errorf("%w: %v", ErrDailyLimit, details)
	case allLimits:
		return Message{}, &RateLimitError{RetryAfter: soonest, Details: details.Error()}
	default:
		return Message{}, fmt.Errorf("ошибка LLM: ни одна модель не ответила: %v", details)
	}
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

func (o *OpenAI) chat(ctx context.Context, e endpoint, messages []Message, tools []Tool) (Message, error) {
	body, err := json.Marshal(request{Model: e.model, Messages: messages, Tools: tools, Temperature: o.temperature})
	if err != nil {
		return Message{}, err
	}
	url := e.baseURL
	if !strings.HasSuffix(url, "/chat/completions") {
		url += "/chat/completions"
	}
	var last error
	delay := 250 * time.Millisecond
	for attempt := 0; attempt < 2; attempt++ {
		if attempt == 1 {
			select {
			case <-ctx.Done():
				return Message{}, ctx.Err()
			case <-time.After(delay):
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
		if err != nil {
			return Message{}, err
		}
		req.Header.Set("Content-Type", "application/json")
		if e.key != "" {
			req.Header.Set("Authorization", "Bearer "+e.key)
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
		if res.StatusCode == 429 {
			if strings.Contains(string(raw), "free-models-per-day") {
				return Message{}, errAccountDailyLimit
			}
			if dailyLimit(string(raw)) {
				return Message{}, ErrDailyLimit
			}
			wait := retryAfter(res.Header.Get("Retry-After"))
			if wait > 0 && wait <= maxRetryWait {
				delay = wait
			}
			last = &RateLimitError{RetryAfter: wait, Details: "HTTP-статус 429: " + snippet(raw)}
			continue
		}
		if res.StatusCode >= 500 {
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

func dailyLimit(body string) bool {
	body = strings.ToLower(body)
	for _, marker := range []string{"per-day", "per day", "(rpd)", "(tpd)"} {
		if strings.Contains(body, marker) {
			return true
		}
	}
	return false
}

func degenerate(content string) bool {
	words := strings.FieldsFunc(strings.ToLower(content), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	run := 1
	for i := 1; i < len(words); i++ {
		if words[i] == words[i-1] && len([]rune(words[i])) > 1 && strings.IndexFunc(words[i], unicode.IsLetter) >= 0 {
			run++
			if run >= 3 {
				return true
			}
			continue
		}
		run = 1
	}
	return false
}

func retryAfter(value string) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	wait, err := time.ParseDuration(value + "s")
	if err != nil || wait < 0 {
		return 0
	}
	return wait
}

func snippet(raw []byte) string {
	text := []rune(strings.TrimSpace(string(raw)))
	if len(text) > 200 {
		return string(text[:200]) + "…"
	}
	return string(text)
}
