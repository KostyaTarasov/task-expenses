package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
