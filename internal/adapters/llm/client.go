package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
)

var ErrContextLimit = errors.New("ошибка LLM: превышен размер контекста; сузь запрос")
var ErrAuthentication = errors.New("ошибка LLM: проверь доступ к провайдеру")

var ErrRateLimited = errors.New("ошибка LLM: превышен лимит запросов")

var ErrDailyLimit = fmt.Errorf("%w: суточный лимит бесплатных моделей", ErrRateLimited)

const maxRetryWait = 30 * time.Second

const maxRetryAttempts = 10

// После 429 модель ставится на паузу, и запросы всех пользователей сразу идут следующей: на Retry-After,
// а без него — на minutePause или, после суточного лимита, на dailyPause, затем одна проверка, не вернулся ли
// лимит. Дольше maxPause не ждём, даже если провайдер просит.
const (
	minutePause = 10 * time.Second
	dailyPause  = 15 * time.Minute
	maxPause    = time.Hour
)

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
	ID           string          `json:"id"`
	Type         string          `json:"type"`
	Function     Function        `json:"function"`
	ExtraContent json.RawMessage `json:"extra_content,omitempty"`
}
type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Images     []string   `json:"-"`
}

func (m Message) MarshalJSON() ([]byte, error) {
	type plain Message
	if len(m.Images) == 0 {
		return json.Marshal(plain(m))
	}
	type imageURL struct {
		URL string `json:"url"`
	}
	type part struct {
		Type     string    `json:"type"`
		Text     string    `json:"text,omitempty"`
		ImageURL *imageURL `json:"image_url,omitempty"`
	}
	parts := []part{{Type: "text", Text: m.Content}}
	for _, image := range m.Images {
		parts = append(parts, part{Type: "image_url", ImageURL: &imageURL{URL: image}})
	}
	return json.Marshal(struct {
		plain
		Content []part `json:"content"`
	}{plain(m), parts})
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

// Usage копит ответы модели и токены всех запросов в одном контексте: агент заводит его на каждое сообщение.
type Usage struct {
	Calls, PromptTokens, CachedTokens, CompletionTokens                            atomic.Int64
	Attempts, FailedAttempts, RateLimits, Timeouts, RequestBytes, InvalidResponses atomic.Int64
}

type usageKey struct{}

func WithUsage(ctx context.Context) (context.Context, *Usage) {
	if usage, ok := ctx.Value(usageKey{}).(*Usage); ok && usage != nil {
		return ctx, usage
	}
	usage := &Usage{}
	return context.WithValue(ctx, usageKey{}, usage), usage
}

type Client interface {
	Chat(context.Context, []Message, []Tool) (Message, error)
}
type endpoint struct {
	baseURL, key, model string
}

func (e endpoint) id() string { return e.baseURL + " " + e.model }

// pause — до какого времени не отправлять запросы модели или всему провайдеру; daily — исчерпан суточный лимит.
type pause struct {
	until time.Time
	daily bool
}

type OpenAI struct {
	maxOutputTokens int
	endpoints       []endpoint
	timeout         time.Duration
	temperature     float64
	client          *http.Client
	logger          *slog.Logger
	now             func() time.Time

	mu     sync.Mutex
	pauses map[string]pause

	queueMu sync.Mutex
}

func NewOpenAI(baseURL, key, model string, timeout time.Duration, temperature float64) *OpenAI {
	o := &OpenAI{timeout: timeout, temperature: temperature, client: &http.Client{Timeout: timeout},
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)), now: time.Now, pauses: map[string]pause{}}
	return o.WithFallback(baseURL, key, model)
}

func (o *OpenAI) WithLogger(logger *slog.Logger) *OpenAI {
	o.logger = logger
	return o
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
	return o.complete(ctx, func(e endpoint) (Message, error) { return o.chat(ctx, e, messages, tools) })
}

type Audio struct {
	Data                   []byte
	Name, Language, Prompt string
}

func (o *OpenAI) Transcribe(ctx context.Context, audio Audio) (string, error) {
	message, err := o.complete(ctx, func(e endpoint) (Message, error) {
		text, err := o.transcribe(ctx, e, audio)
		return Message{Role: "assistant", Content: text}, err
	})
	return message.Content, err
}

func (o *OpenAI) complete(ctx context.Context, call func(endpoint) (Message, error)) (Message, error) {
	if len(o.endpoints) == 0 {
		return Message{}, fmt.Errorf("ошибка LLM: модель не задана")
	}
	chat := func() (Message, error) {
		o.queueMu.Lock()
		defer o.queueMu.Unlock()
		return o.chatAny(ctx, call)
	}
	message, err := chat()
	waited := time.Duration(0)
	retries := 0
	for err != nil {
		var limited *RateLimitError
		if !errors.As(err, &limited) || limited.RetryAfter <= 0 {
			return message, err
		}
		wait := max(limited.RetryAfter, time.Millisecond)
		if retries >= maxRetryAttempts || waited+wait > maxRetryWait {
			return message, err
		}
		select {
		case <-ctx.Done():
			return message, err
		case <-time.After(wait):
		}
		waited += wait
		retries++
		message, err = chat()
	}
	return message, err
}

// chatAny пробует модели по порядку, пропуская те, что на паузе, и возвращает первый нормальный ответ.
func (o *OpenAI) chatAny(ctx context.Context, call func(endpoint) (Message, error)) (Message, error) {
	var failures []error
	exhausted := map[string]bool{}
	allLimits, allDaily := true, true
	var soonest time.Duration
	for _, e := range o.endpoints {
		if exhausted[e.baseURL] {
			continue
		}
		var message Message
		err := o.paused(e)
		if err == nil {
			message, err = call(e)
		}
		if err == nil && degenerate(message.Content) {
			err = ErrDegenerate
		}
		if err == nil {
			return message, nil
		}
		if ctx.Err() != nil || errors.Is(err, ErrContextLimit) {
			return Message{}, err
		}
		if errors.Is(err, ErrAuthentication) {
			exhausted[e.baseURL] = true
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

// paused возвращает ошибку лимита, если модель или весь её провайдер ещё на паузе после 429.
func (o *OpenAI) paused(e endpoint) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	now := o.now()
	if p, ok := o.pauses[e.baseURL]; ok && now.Before(p.until) {
		return errAccountDailyLimit
	}
	p, ok := o.pauses[e.id()]
	if !ok || !now.Before(p.until) {
		return nil
	}
	if p.daily {
		return ErrDailyLimit
	}
	return &RateLimitError{RetryAfter: p.until.Sub(now), Details: "модель на паузе после 429"}
}

// limited ставит модель на паузу после 429 и возвращает ошибку лимита. Суточный лимит аккаунта OpenRouter
// останавливает всего провайдера, остальные — только эту модель.
func (o *OpenAI) limited(e endpoint, body []byte, retry time.Duration) error {
	key, daily, scope := e.id(), true, "модель"
	var err error
	switch {
	case strings.Contains(string(body), "free-models-per-day"):
		key, scope, err = e.baseURL, "провайдер", errAccountDailyLimit
	case dailyLimit(string(body)):
		err = ErrDailyLimit
	default:
		daily = false
	}
	wait := retry
	switch {
	case wait <= 0 && daily:
		wait = dailyPause
	case wait <= 0:
		wait = minutePause
	}
	wait = min(wait, maxPause)
	if !daily {
		err = &RateLimitError{RetryAfter: wait, Details: "HTTP-статус 429: " + snippet(body)}
	}
	o.mu.Lock()
	o.pauses[key] = pause{until: o.now().Add(wait), daily: daily}
	o.mu.Unlock()
	o.logger.Warn("модель LLM на паузе после 429", "model", e.model, "scope", scope, "daily", daily, "pause", wait.String())
	return err
}

type providerPolicy struct {
	DataCollection string `json:"data_collection,omitempty"`
}

type request struct {
	MaxTokens   int             `json:"max_tokens"`
	Model       string          `json:"model"`
	Messages    []Message       `json:"messages"`
	Tools       []Tool          `json:"tools,omitempty"`
	Temperature float64         `json:"temperature"`
	Provider    *providerPolicy `json:"provider,omitempty"`
}

func (e endpoint) providerPolicy() *providerPolicy {
	if strings.Contains(strings.ToLower(e.baseURL), "openrouter.ai") && !strings.HasSuffix(strings.ToLower(e.model), ":free") {
		return &providerPolicy{DataCollection: "deny"}
	}
	return nil
}

type response struct {
	Choices []struct {
		Message      Message `json:"message"`
		FinishReason string  `json:"finish_reason"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
	Usage struct {
		PromptTokens        int `json:"prompt_tokens"`
		CompletionTokens    int `json:"completion_tokens"`
		PromptTokensDetails struct {
			CachedTokens int `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
	} `json:"usage"`
}

func (e endpoint) requestMessages(messages []Message) []Message {
	signedFrom := len(messages)
	if strings.TrimSuffix(e.baseURL, "/chat/completions") == "https://generativelanguage.googleapis.com/v1beta/openai" {
		for i, message := range slices.Backward(messages) {
			if message.Role == "user" {
				signedFrom = i
				break
			}
		}
	}
	var filtered []Message
	for i, message := range messages[:signedFrom] {
		if !slices.ContainsFunc(message.ToolCalls, func(call ToolCall) bool { return len(call.ExtraContent) > 0 }) {
			continue
		}
		if filtered == nil {
			filtered = slices.Clone(messages)
		}
		calls := slices.Clone(message.ToolCalls)
		for j := range calls {
			calls[j].ExtraContent = nil
		}
		filtered[i].ToolCalls = calls
	}
	if filtered != nil {
		return filtered
	}
	return messages
}

func (o *OpenAI) chat(ctx context.Context, e endpoint, messages []Message, tools []Tool) (Message, error) {
	body, err := json.Marshal(request{Model: e.model, Messages: e.requestMessages(messages), Tools: tools, Temperature: o.temperature, MaxTokens: o.outputLimit(), Provider: e.providerPolicy()})
	if err != nil {
		return Message{}, err
	}
	started := time.Now()
	raw, err := o.post(ctx, e, "/chat/completions", "application/json", body)
	if err != nil {
		return Message{}, err
	}
	var out response
	if err := json.Unmarshal(raw, &out); err != nil {
		if usage, ok := ctx.Value(usageKey{}).(*Usage); ok {
			usage.InvalidResponses.Add(1)
		}
		return Message{}, fmt.Errorf("не удалось разобрать ответ LLM: %w", err)
	}
	if out.Error != nil {
		if usage, ok := ctx.Value(usageKey{}).(*Usage); ok {
			usage.InvalidResponses.Add(1)
		}
		if contextLimit([]byte(out.Error.Message)) {
			return Message{}, ErrContextLimit
		}
		return Message{}, fmt.Errorf("ошибка LLM: %s", out.Error.Message)
	}
	if len(out.Choices) == 0 {
		if usage, ok := ctx.Value(usageKey{}).(*Usage); ok {
			usage.InvalidResponses.Add(1)
		}
		return Message{}, fmt.Errorf("LLM не вернула варианты ответа")
	}
	// cached_tokens — часть промпта, которую провайдер взял из кэша: у Groq она дешевле и не входит в лимиты.
	o.logger.Info("ответ LLM", "model", e.model, "ms", time.Since(started).Milliseconds(), "prompt_tokens", out.Usage.PromptTokens,
		"cached_tokens", out.Usage.PromptTokensDetails.CachedTokens, "completion_tokens", out.Usage.CompletionTokens)
	if usage, ok := ctx.Value(usageKey{}).(*Usage); ok {
		usage.Calls.Add(1)
		usage.PromptTokens.Add(int64(out.Usage.PromptTokens))
		usage.CachedTokens.Add(int64(out.Usage.PromptTokensDetails.CachedTokens))
		usage.CompletionTokens.Add(int64(out.Usage.CompletionTokens))
	}
	if out.Choices[0].FinishReason == "length" {
		return Message{}, fmt.Errorf("ответ модели превысил лимит длины; незавершённые команды не выполнены")
	}
	return out.Choices[0].Message, nil
}

func (o *OpenAI) transcribe(ctx context.Context, e endpoint, audio Audio) (string, error) {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	fields := [][2]string{{"model", e.model}, {"language", audio.Language}, {"prompt", audio.Prompt}, {"response_format", "json"}, {"temperature", "0"}}
	for _, field := range fields {
		if field[1] == "" {
			continue
		}
		if err := form.WriteField(field[0], field[1]); err != nil {
			return "", err
		}
	}
	file, err := form.CreateFormFile("file", audio.Name)
	if err != nil {
		return "", err
	}
	if _, err := file.Write(audio.Data); err != nil {
		return "", err
	}
	if err := form.Close(); err != nil {
		return "", err
	}
	started := time.Now()
	raw, err := o.post(ctx, e, "/audio/transcriptions", form.FormDataContentType(), body.Bytes())
	if err != nil {
		return "", err
	}
	var out struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("не удалось разобрать ответ распознавания речи: %w", err)
	}
	o.logger.Info("речь распознана", "model", e.model, "ms", time.Since(started).Milliseconds(), "bytes", len(audio.Data))
	if usage, ok := ctx.Value(usageKey{}).(*Usage); ok {
		usage.Calls.Add(1)
	}
	return strings.TrimSpace(out.Text), nil
}

func (o *OpenAI) post(ctx context.Context, e endpoint, path, contentType string, body []byte) ([]byte, error) {
	url := strings.TrimSuffix(e.baseURL, "/chat/completions") + path
	var last error
	for attempt := 0; attempt < 2; attempt++ {
		if attempt == 1 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(250 * time.Millisecond):
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", contentType)
		if e.key != "" {
			req.Header.Set("Authorization", "Bearer "+e.key)
		}
		res, err := o.attempt(ctx, e, req, len(body))
		if err != nil {
			last = err
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(res.Body, 2<<20))
		if err := res.Body.Close(); err != nil {
			o.logger.WarnContext(ctx, "не удалось закрыть тело ответа LLM")
		}
		if readErr != nil {
			if usage, ok := ctx.Value(usageKey{}).(*Usage); ok {
				usage.FailedAttempts.Add(1)
				var timed interface{ Timeout() bool }
				if errors.Is(readErr, context.DeadlineExceeded) || errors.As(readErr, &timed) && timed.Timeout() {
					usage.Timeouts.Add(1)
				}
			}
			return nil, readErr
		}
		if res.StatusCode == 429 {
			return nil, o.limited(e, raw, retryAfter(res.Header.Get("Retry-After")))
		}
		if res.StatusCode >= 500 {
			last = fmt.Errorf("ошибка LLM: HTTP-статус %d", res.StatusCode)
			continue
		}
		if res.StatusCode == 401 || res.StatusCode == 403 {
			return nil, fmt.Errorf("%w: HTTP-статус %d", ErrAuthentication, res.StatusCode)
		}
		if (res.StatusCode == 400 || res.StatusCode == 413 || res.StatusCode == 422) && contextLimit(raw) {
			return nil, ErrContextLimit
		}
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			return nil, fmt.Errorf("ошибка LLM: HTTP-статус %d: %s", res.StatusCode, snippet(raw))
		}
		return raw, nil
	}
	return nil, last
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

func contextLimit(raw []byte) bool {
	lower := strings.ToLower(string(raw))
	for _, marker := range []string{"context_length", "context length", "maximum context", "context window", "too many tokens", "reduce the length", "input is too long", "tokens per request"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func (o *OpenAI) attempt(ctx context.Context, e endpoint, req *http.Request, size int) (*http.Response, error) {
	started := time.Now()
	usage, _ := ctx.Value(usageKey{}).(*Usage)
	if usage != nil {
		usage.Attempts.Add(1)
		usage.RequestBytes.Add(int64(size))
	}
	res, err := o.client.Do(req)
	status := 0
	if res != nil {
		status = res.StatusCode
	}
	timedOut := errors.Is(err, context.DeadlineExceeded)
	var netErr interface{ Timeout() bool }
	if errors.As(err, &netErr) {
		timedOut = timedOut || netErr.Timeout()
	}
	if usage != nil {
		if err != nil || status >= 400 {
			usage.FailedAttempts.Add(1)
		}
		if status == 429 {
			usage.RateLimits.Add(1)
		}
		if timedOut {
			usage.Timeouts.Add(1)
		}
	}
	host := ""
	if parsed, parseErr := url.Parse(e.baseURL); parseErr == nil {
		host = parsed.Hostname()
	}
	o.logger.Info("попытка LLM", "provider", host, "model", e.model, "status", status, "ms", time.Since(started).Milliseconds(), "request_bytes", size, "timeout", timedOut)
	return res, err
}

func (o *OpenAI) WithOutputLimit(tokens int) *OpenAI {
	o.maxOutputTokens = tokens
	return o
}

func (o *OpenAI) outputLimit() int {
	if o.maxOutputTokens > 0 {
		return o.maxOutputTokens
	}
	return 8192
}

func ContextUsage(ctx context.Context) *Usage {
	usage, _ := ctx.Value(usageKey{}).(*Usage)
	return usage
}
func (o *OpenAI) OutputLimit() int { return o.outputLimit() }
