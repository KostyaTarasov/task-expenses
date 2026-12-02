package llm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestOpenAIChatSendsRequestAndDecodesToolCall(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %q, want POST", r.Method)
		}
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path = %q, want /v1/chat/completions", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Errorf("authorization = %q, want Bearer test-key", got)
		}

		var got request
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode request: %v", err)
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		if got.Model != "test-model" || got.Temperature != 0.25 || len(got.Messages) != 1 || len(got.Tools) != 1 {
			t.Errorf("unexpected request payload: %+v", got)
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"call-1","type":"function","function":{"name":"add_expense","arguments":"{}"}}]}}]}`))
	}))
	defer server.Close()

	client := NewOpenAI(server.URL+"/v1/", "test-key", "test-model", time.Second, 0.25)
	got, err := client.Chat(context.Background(), []Message{{Role: "user", Content: "test"}}, []Tool{{Type: "function"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.ToolCalls) != 1 || got.ToolCalls[0].Function.Name != "add_expense" {
		t.Fatalf("unexpected response: %+v", got)
	}
}

func TestGeminiToolSignatureStaysOnCurrentCall(t *testing.T) {
	var reply response
	err := json.Unmarshal([]byte(`{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"current","type":"function","function":{"name":"add_expense","arguments":"{}"},"extra_content":{"google":{"thought_signature":"current-signature"}}}]}}]}`), &reply)
	if err != nil {
		t.Fatal(err)
	}
	current := reply.Choices[0].Message
	prior := Message{Role: "assistant", ToolCalls: []ToolCall{{ID: "prior", ExtraContent: json.RawMessage(`{"google":{"thought_signature":"prior-signature"}}`)}}}
	messages := []Message{
		{Role: "user", Content: "предыдущая команда"}, prior, {Role: "tool", ToolCallID: "prior", Content: "{}"},
		{Role: "user", Content: "кофе 350"}, current, {Role: "tool", ToolCallID: "current", Content: "{}"},
	}
	for _, tt := range []struct {
		baseURL string
		keep    bool
	}{
		{"https://api.groq.com/openai/v1", false},
		{"https://generativelanguage.googleapis.com/v1beta/openai", true},
	} {
		got := (endpoint{baseURL: tt.baseURL}).requestMessages(messages)
		if len(got[1].ToolCalls[0].ExtraContent) != 0 || got[1].ToolCalls[0].ID != "prior" || got[5].ToolCallID != "current" {
			t.Fatalf("%s: tool history was changed incorrectly: %+v", tt.baseURL, got)
		}
		wire, err := json.Marshal(got[4])
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(wire), `"thought_signature":"current-signature"`) != tt.keep {
			t.Errorf("%s: unexpected signature in %s", tt.baseURL, wire)
		}
	}
}

func TestOpenRouterProviderDeniesDataCollection(t *testing.T) {
	cases := []struct {
		baseURL string
		model   string
		deny    bool
	}{
		{"https://openrouter.ai/api/v1", "google/gemma-4-31b-it", true},
		{"https://openrouter.ai/api/v1", "google/gemma-4-31b-it:free", false},
		{"https://api.groq.com/openai/v1", "openai/gpt-oss-120b", false},
	}
	for _, tc := range cases {
		policy := (endpoint{baseURL: tc.baseURL, model: tc.model}).providerPolicy()
		got := policy != nil && policy.DataCollection == "deny"
		if got != tc.deny {
			t.Fatalf("baseURL=%q model=%q deny=%v, want %v", tc.baseURL, tc.model, got, tc.deny)
		}
	}
}

func TestOpenAIChatReturnsAPIError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"message":"invalid request"}}`))
	}))
	defer server.Close()

	client := NewOpenAI(server.URL, "", "test-model", time.Second, 0)
	_, err := client.Chat(context.Background(), nil, nil)
	if err == nil || err.Error() != `ошибка LLM: HTTP-статус 400: {"error":{"message":"invalid request"}}` {
		t.Fatalf("error = %v, want API status and body", err)
	}
}

func TestOpenAIChatFallsBackToNextModel(t *testing.T) {
	var models []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		models = append(models, body.Model)
		switch body.Model {
		case "busy:free":
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"message":"busy:free is temporarily rate-limited upstream"}}`))
		case "gone:free":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"message":"No endpoints found"}}`))
		default:
			_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`))
		}
	}))
	defer server.Close()
	client := NewOpenAI(server.URL, "key", "busy:free, gone:free ,good:free", time.Second, 0)
	message, err := client.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil)
	if err != nil || message.Content != "ok" {
		t.Fatalf("message = %+v, err = %v", message, err)
	}
	if strings.Join(models, ",") != "busy:free,gone:free,good:free" {
		t.Fatalf("models tried = %v", models)
	}
}

func TestOpenAIChatStopsOnDailyLimit(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"Rate limit exceeded: free-models-per-day"}}`))
	}))
	defer server.Close()
	client := NewOpenAI(server.URL, "key", "a:free,b:free", time.Second, 0)
	_, err := client.Chat(context.Background(), nil, nil)
	if !errors.Is(err, ErrDailyLimit) || !errors.Is(err, ErrRateLimited) || calls != 1 {
		t.Fatalf("err = %v, calls = %d", err, calls)
	}
	now := time.Now()
	client.now = func() time.Time { return now }
	if _, err := client.Chat(context.Background(), nil, nil); !errors.Is(err, ErrDailyLimit) || calls != 1 {
		t.Fatalf("second request: err = %v, calls = %d; want the provider paused", err, calls)
	}
	now = now.Add(dailyPause + time.Second)
	if _, err := client.Chat(context.Background(), nil, nil); !errors.Is(err, ErrDailyLimit) || calls != 2 {
		t.Fatalf("after the pause: err = %v, calls = %d; want one check of the provider", err, calls)
	}
}

func TestOpenAIChatSwitchesProviderAfterDailyLimit(t *testing.T) {
	var groqCalls int
	groq := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		groqCalls++
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"Rate limit reached for model on tokens per day (TPD)"}}`))
	}))
	defer groq.Close()
	var auth string
	var imageFallback bool
	openrouter := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		var body struct {
			Messages []struct {
				Content []struct {
					Type string `json:"type"`
				} `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode fallback image request: %v", err)
		} else {
			imageFallback = len(body.Messages) == 1 && len(body.Messages[0].Content) == 2 && body.Messages[0].Content[1].Type == "image_url"
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`))
	}))
	defer openrouter.Close()
	client := NewOpenAI(groq.URL, "groq-key", "a,b", time.Second, 0).WithFallback(openrouter.URL, "or-key", "c:free")
	message, err := client.Chat(context.Background(), []Message{{Role: "user", Content: "Прочитай", Images: []string{"data:image/png;base64,AA=="}}}, nil)
	if err != nil || message.Content != "ok" || groqCalls != 2 || auth != "Bearer or-key" || !imageFallback {
		t.Fatalf("message = %+v, err = %v, groq calls = %d, auth = %q", message, err, groqCalls, auth)
	}
}

func TestOpenAIChatSkipsDegenerateAnswer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Model == "loop" {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"Записал — только только только"}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"Записал зарплату 150 000 ₽."}}]}`))
	}))
	defer server.Close()
	message, err := NewOpenAI(server.URL, "", "loop,good", time.Second, 0).Chat(context.Background(), nil, nil)
	if err != nil || message.Content != "Записал зарплату 150 000 ₽." {
		t.Fatalf("message = %+v, err = %v", message, err)
	}
	if !degenerate("да да да") || degenerate("кофе 350 и такси 1200, итого 1550 ₽") || degenerate("на счёте 10 000 000 000 ₽") {
		t.Fatal("degenerate detection is wrong")
	}
}

func TestOpenAIChatReportsDailyLimitOnlyWhenAllModelsAreOut(t *testing.T) {
	groq := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		_, _ = w.Write([]byte(`{"error":{"message":"Request too large for model on tokens per minute (TPM): Limit 8000, Requested 9100"}}`))
	}))
	defer groq.Close()
	openrouter := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"Rate limit exceeded: free-models-per-day"}}`))
	}))
	defer openrouter.Close()
	_, err := NewOpenAI(groq.URL, "", "a,b", time.Second, 0).WithFallback(openrouter.URL, "", "c:free").Chat(context.Background(), nil, nil)
	if err == nil || errors.Is(err, ErrDailyLimit) || errors.Is(err, ErrRateLimited) {
		t.Fatalf("err = %v; want a generic failure, not a daily limit", err)
	}
	for _, part := range []string{"a: ", "b: ", "c:free: ", "413"} {
		if !strings.Contains(err.Error(), part) {
			t.Fatalf("err = %v; want details for every model (%q)", err, part)
		}
	}
	_, err = NewOpenAI(openrouter.URL, "", "x:free,y:free", time.Second, 0).Chat(context.Background(), nil, nil)
	if !errors.Is(err, ErrDailyLimit) {
		t.Fatalf("err = %v; want daily limit", err)
	}
}

func TestOpenAIChatWaitsRetryAfterOnRateLimit(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"message":"Rate limit reached on tokens per minute (TPM)"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`))
	}))
	defer server.Close()
	start := time.Now()
	message, err := NewOpenAI(server.URL, "", "a", 5*time.Second, 0).Chat(context.Background(), nil, nil)
	if err != nil || message.Content != "ok" || calls != 2 {
		t.Fatalf("message = %+v, err = %v, calls = %d", message, err, calls)
	}
	if elapsed := time.Since(start); elapsed < time.Second {
		t.Fatalf("retried after %v; want to wait Retry-After", elapsed)
	}
	if retryAfter("2.5") != 2500*time.Millisecond || retryAfter("") != 0 || retryAfter("abc") != 0 {
		t.Fatal("retryAfter parsing is wrong")
	}
}

func TestOpenAIChatDoesNotHoldQueueWhileWaitingForRateLimit(t *testing.T) {
	var calls atomic.Int32
	firstCall := make(chan struct{})
	var once sync.Once
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			once.Do(func() { close(firstCall) })
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"message":"Rate limit reached on tokens per minute (TPM)"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`))
	}))
	defer server.Close()
	client := NewOpenAI(server.URL, "", "a", 2*time.Second, 0)
	firstDone := make(chan error, 1)
	go func() {
		_, err := client.Chat(context.Background(), nil, nil)
		firstDone <- err
	}()
	<-firstCall
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	secondDone := make(chan error, 1)
	started := time.Now()
	go func() {
		_, err := client.Chat(ctx, nil, nil)
		secondDone <- err
	}()
	select {
	case err := <-secondDone:
		if !errors.Is(err, ErrRateLimited) {
			t.Fatalf("второй запрос вернул %v; ожидался лимит охлаждающейся модели", err)
		}
		if time.Since(started) > 500*time.Millisecond {
			t.Fatalf("второй запрос задержался на %v из-за чужого Retry-After", time.Since(started))
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("второй запрос ждал чужой Retry-After под общей блокировкой")
	}
	select {
	case err := <-firstDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("первый запрос не завершился после Retry-After")
	}
}

func TestOpenAIChatRetriesUntilRateLimitedModelFrees(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		if calls <= 2 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"message":"Rate limit reached on tokens per minute (TPM)"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`))
	}))
	defer server.Close()
	message, err := NewOpenAI(server.URL, "", "a", time.Second, 0).Chat(context.Background(), nil, nil)
	if err != nil || message.Content != "ok" || calls != 3 {
		t.Fatalf("message = %+v, err = %v, calls = %d", message, err, calls)
	}
}

func TestOpenAIChatCapsFastRateLimitRetries(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.Header().Set("Retry-After", "0.001")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"Rate limit reached on tokens per minute (TPM)"}}`))
	}))
	defer server.Close()
	_, err := NewOpenAI(server.URL, "", "a", time.Second, 0).Chat(context.Background(), nil, nil)
	if !errors.Is(err, ErrRateLimited) || calls != maxRetryAttempts+1 {
		t.Fatalf("err = %v, calls = %d; want rate limit after %d calls", err, calls, maxRetryAttempts+1)
	}
}

func TestOpenAIChatPausesRateLimitedModelForEveryone(t *testing.T) {
	var mu sync.Mutex
	calls := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		calls[body.Model]++
		mu.Unlock()
		switch body.Model {
		case "minute":
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"message":"Rate limit reached on tokens per minute (TPM)"}}`))
		case "daily":
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"message":"Rate limit reached for model on requests per day (RPD)"}}`))
		default:
			_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`))
		}
	}))
	defer server.Close()
	client := NewOpenAI(server.URL, "", "minute,daily,good", time.Second, 0)
	var clockMu sync.Mutex
	now := time.Now()
	client.now = func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		clockMu.Lock()
		now = now.Add(d)
		clockMu.Unlock()
	}
	chat := func() {
		t.Helper()
		if message, err := client.Chat(context.Background(), nil, nil); err != nil || message.Content != "ok" {
			t.Fatalf("message = %+v, err = %v", message, err)
		}
	}
	want := func(minute, daily, good int) {
		t.Helper()
		mu.Lock()
		defer mu.Unlock()
		if calls["minute"] != minute || calls["daily"] != daily || calls["good"] != good {
			t.Fatalf("calls = %v; want minute=%d daily=%d good=%d", calls, minute, daily, good)
		}
	}

	chat()
	want(1, 1, 1)
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := client.Chat(context.Background(), nil, nil); err != nil {
				t.Errorf("concurrent request: %v", err)
			}
		}()
	}
	wg.Wait()
	want(1, 1, 11)

	advance(31 * time.Second)
	chat()
	want(2, 1, 12)

	advance(dailyPause)
	chat()
	want(3, 2, 13)
}

func TestOpenAIChatReportsPausedModelsAsRateLimit(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"Rate limit reached on tokens per minute (TPM)"}}`))
	}))
	defer server.Close()
	client := NewOpenAI(server.URL, "", "a,b", time.Second, 0)
	now := time.Now()
	client.now = func() time.Time { return now }
	if _, err := client.Chat(context.Background(), nil, nil); !errors.Is(err, ErrRateLimited) || calls != 2 {
		t.Fatalf("err = %v, calls = %d", err, calls)
	}
	now = now.Add(20 * time.Second)
	_, err := client.Chat(context.Background(), nil, nil)
	var limited *RateLimitError
	if !errors.As(err, &limited) || limited.RetryAfter != 40*time.Second || calls != 2 {
		t.Fatalf("err = %v, calls = %d; want both models skipped with 40s left", err, calls)
	}
}

func TestOpenAIChatLogsTokenUsage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}],` +
			`"usage":{"prompt_tokens":5200,"completion_tokens":40,"prompt_tokens_details":{"cached_tokens":4096}}}`))
	}))
	defer server.Close()
	var logs strings.Builder
	client := NewOpenAI(server.URL, "", "a", time.Second, 0).WithLogger(slog.New(slog.NewTextHandler(&logs, nil)))
	ctx, usage := WithUsage(context.Background())
	for range 2 {
		if _, err := client.Chat(ctx, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	if usage.Calls.Load() != 2 || usage.PromptTokens.Load() != 10400 || usage.CachedTokens.Load() != 8192 || usage.CompletionTokens.Load() != 80 {
		t.Fatalf("usage = %d calls, %d prompt, %d cached, %d completion", usage.Calls.Load(), usage.PromptTokens.Load(), usage.CachedTokens.Load(), usage.CompletionTokens.Load())
	}
	for _, part := range []string{"model=a", "prompt_tokens=5200", "cached_tokens=4096", "completion_tokens=40"} {
		if !strings.Contains(logs.String(), part) {
			t.Fatalf("log = %q; want %q", logs.String(), part)
		}
	}
}

func TestOpenAIChatReportsSoonestRetryAfter(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Retry-After", map[string]string{"a": "120", "b": "45"}[body.Model])
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"Rate limit reached on tokens per minute (TPM)"}}`))
	}))
	defer server.Close()
	_, err := NewOpenAI(server.URL, "", "a,b", time.Second, 0).Chat(context.Background(), nil, nil)
	var limited *RateLimitError
	if !errors.As(err, &limited) || limited.RetryAfter != 45*time.Second || !errors.Is(err, ErrRateLimited) || errors.Is(err, ErrDailyLimit) {
		t.Fatalf("err = %v", err)
	}
}

func TestMessageWithImagesSendsContentParts(t *testing.T) {
	withImage, err := json.Marshal(Message{Role: "user", Content: "что на фото", Images: []string{"data:image/jpeg;base64,AA=="}})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"role":"user","content":[{"type":"text","text":"что на фото"},{"type":"image_url","image_url":{"url":"data:image/jpeg;base64,AA=="}}]}`
	if string(withImage) != want {
		t.Fatalf("message = %s; want %s", withImage, want)
	}
	plain, err := json.Marshal(Message{Role: "user", Content: "кофе 350"})
	if err != nil || string(plain) != `{"role":"user","content":"кофе 350"}` {
		t.Fatalf("message = %s, %v", plain, err)
	}
}

func TestOpenAITranscribeSendsAudioForm(t *testing.T) {
	var models []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/transcriptions" || r.Header.Get("Authorization") != "Bearer key" {
			t.Errorf("path = %q, authorization = %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("parse form: %v", err)
			return
		}
		models = append(models, r.FormValue("model"))
		if r.FormValue("model") == "busy" {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			t.Errorf("file: %v", err)
			return
		}
		data, _ := io.ReadAll(file)
		if header.Filename != "voice.ogg" || string(data) != "OggS" || r.FormValue("language") != "ru" || r.FormValue("prompt") != "рубли, USDT" {
			t.Errorf("form: file=%q data=%q language=%q prompt=%q", header.Filename, data, r.FormValue("language"), r.FormValue("prompt"))
		}
		_, _ = w.Write([]byte(`{"text":" кофе 350 "}`))
	}))
	defer server.Close()

	client := NewOpenAI(server.URL+"/v1/chat/completions", "key", "busy,whisper", time.Second, 0)
	text, err := client.Transcribe(context.Background(), Audio{Data: []byte("OggS"), Name: "voice.ogg", Language: "ru", Prompt: "рубли, USDT"})
	if err != nil || text != "кофе 350" {
		t.Fatalf("Transcribe = %q, %v", text, err)
	}
	if strings.Join(models, ",") != "busy,whisper" {
		t.Fatalf("models = %q; want fallback after 429", models)
	}
}

func TestOutputLimitRejectsTruncatedToolCommands(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input request
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Error(err)
		}
		if input.MaxTokens != 1024 {
			t.Errorf("output limit=%d", input.MaxTokens)
		}
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"length","message":{"role":"assistant","tool_calls":[{"id":"1","type":"function","function":{"name":"add_expense","arguments":"{\"amount\":5}"}}]}}]}`))
	}))
	defer server.Close()
	client := NewOpenAI(server.URL, "test-key", "test-model", time.Second, 0).WithOutputLimit(1024)
	message, err := client.Chat(context.Background(), []Message{{Role: "user", Content: "test"}}, nil)
	if err == nil || len(message.ToolCalls) > 0 {
		t.Fatal("truncated command reached agent")
	}
}

func TestOpenAIQueueSerializesRequests(t *testing.T) {
	var inFlight, maxInFlight atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		cur := inFlight.Add(1)
		for {
			m := maxInFlight.Load()
			if cur <= m || maxInFlight.CompareAndSwap(m, cur) {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
		inFlight.Add(-1)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`))
	}))
	defer server.Close()
	o := NewOpenAI(server.URL, "", "a", 5*time.Second, 0)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = o.Chat(context.Background(), nil, nil) }()
	}
	wg.Wait()
	if maxInFlight.Load() != 1 {
		t.Fatalf("max in-flight = %d, want 1", maxInFlight.Load())
	}
}

func TestOpenAIQueueNoCrossTalk(t *testing.T) {
	var mu sync.Mutex
	var bodies []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(body))
		mu.Unlock()
		time.Sleep(5 * time.Millisecond)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`))
	}))
	defer server.Close()
	o := NewOpenAI(server.URL, "", "a", 5*time.Second, 0)
	var wg sync.WaitGroup
	for i := range 4 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, _ = o.Chat(context.Background(), []Message{{Role: "user", Content: "USER-" + string(rune('0'+i))}}, nil)
		}(i)
	}
	wg.Wait()
	if len(bodies) != 4 {
		t.Fatalf("requests = %d, want 4", len(bodies))
	}
	for _, body := range bodies {
		if strings.Count(body, "USER-") != 1 {
			t.Fatalf("cross-talk in body: %s", body)
		}
	}
}
