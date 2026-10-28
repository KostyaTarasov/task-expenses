package llm

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestContextErrorDoesNotResendSameOversizedPayloadToFallbacks(t *testing.T) {
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(400)
		_, _ = w.Write([]byte(`{"error":{"message":"maximum context length exceeded"}}`))
	}))
	defer server.Close()
	o := NewOpenAI(server.URL, "test", "first,second,third", time.Second, 0)
	ctx, usage := WithUsage(context.Background())
	_, err := o.Chat(ctx, []Message{{Role: "user", Content: "hello"}}, nil)
	if !errors.Is(err, ErrContextLimit) || calls.Load() != 1 || usage.Attempts.Load() != 1 || usage.FailedAttempts.Load() != 1 || usage.RequestBytes.Load() == 0 {
		t.Fatalf("err=%v calls=%d attempts=%d", err, calls.Load(), usage.Attempts.Load())
	}
}

func TestAuthenticationFailureSkipsModelsOnSameProvider(t *testing.T) {
	var deniedCalls atomic.Int64
	denied := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { deniedCalls.Add(1); w.WriteHeader(401) }))
	defer denied.Close()
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"готово"}}]}`))
	}))
	defer ok.Close()
	o := NewOpenAI(denied.URL, "test", "first,second", time.Second, 0).WithFallback(ok.URL, "test", "fallback")
	ctx, usage := WithUsage(context.Background())
	message, err := o.Chat(ctx, []Message{{Role: "user", Content: "hello"}}, nil)
	if err != nil || message.Content != "готово" || deniedCalls.Load() != 1 || usage.Attempts.Load() != 2 || usage.Calls.Load() != 1 {
		t.Fatalf("message=%+v err=%v attempts=%d", message, err, usage.Attempts.Load())
	}
}
