package llm

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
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
	if strings.Join(models, ",") != "busy:free,busy:free,gone:free,good:free" {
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
	_, err := NewOpenAI(server.URL, "key", "a:free,b:free", time.Second, 0).Chat(context.Background(), nil, nil)
	if !errors.Is(err, ErrDailyLimit) || !errors.Is(err, ErrRateLimited) || calls != 1 {
		t.Fatalf("err = %v, calls = %d", err, calls)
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
	openrouter := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`))
	}))
	defer openrouter.Close()
	client := NewOpenAI(groq.URL, "groq-key", "a,b", time.Second, 0).WithFallback(openrouter.URL, "or-key", "c:free")
	message, err := client.Chat(context.Background(), nil, nil)
	if err != nil || message.Content != "ok" || groqCalls != 2 || auth != "Bearer or-key" {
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
	message, err := NewOpenAI(server.URL, "", "a,b", 5*time.Second, 0).Chat(context.Background(), nil, nil)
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
