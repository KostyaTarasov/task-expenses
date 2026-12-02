package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type statementEvalClient struct {
	responses []llm.Message
	requests  [][]llm.Message
}

func (c *statementEvalClient) Chat(_ context.Context, messages []llm.Message, _ []llm.Tool) (llm.Message, error) {
	c.requests = append(c.requests, append([]llm.Message(nil), messages...))
	if len(c.responses) == 0 {
		return llm.Message{}, fmt.Errorf("нет ответа для запроса")
	}
	response := c.responses[0]
	c.responses = c.responses[1:]
	return response, nil
}

type statementEvalRates struct{}

func (statementEvalRates) Rate(context.Context, string, time.Time) (domain.Price, error) {
	return 100000000, nil
}

func TestApplyStatementEnvironmentLoadsOnlyModelSettingsAndKeepsProcessValues(t *testing.T) {
	keys := append([]string(nil), statementEnvironmentKeys...)
	keys = append(keys, "DATABASE_URL", "TELEGRAM_BOT_TOKEN", "ADMIN_TOKEN")
	for _, key := range keys {
		unsetEnv(t, key)
	}
	t.Setenv("LLM_MODEL", "shell-model")
	values := map[string]string{
		"LLM_BASE_URL":          "https://llm.example/v1",
		"LLM_API_KEY":           "test-model-key",
		"LLM_MODEL":             "file-model",
		"LLM_FALLBACK_BASE_URL": "https://fallback.example/v1",
		"LLM_FALLBACK_API_KEY":  "test-fallback-key",
		"LLM_FALLBACK_MODELS":   "fallback-model",
		"LLM_STATEMENT_MODELS":  "statement-model",
		"LLM_VISION_MODEL":      "vision-model",
		"LLM_TIMEOUT":           "45s",
		"LLM_TEMPERATURE":       "0.2",
		"LLM_MAX_OUTPUT_TOKENS": "4096",
		"TZ":                    "Asia/Tbilisi",
		"DATABASE_URL":          "postgres://must-not-load",
		"TELEGRAM_BOT_TOKEN":    "must-not-load",
		"ADMIN_TOKEN":           "must-not-load",
	}
	if err := applyStatementEnvironment(values); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"LLM_BASE_URL":          "https://llm.example/v1",
		"LLM_API_KEY":           "test-model-key",
		"LLM_MODEL":             "shell-model",
		"LLM_FALLBACK_BASE_URL": "https://fallback.example/v1",
		"LLM_FALLBACK_API_KEY":  "test-fallback-key",
		"LLM_FALLBACK_MODELS":   "fallback-model",
		"LLM_STATEMENT_MODELS":  "statement-model",
		"LLM_VISION_MODEL":      "vision-model",
		"LLM_TIMEOUT":           "45s",
		"LLM_TEMPERATURE":       "0.2",
		"LLM_MAX_OUTPUT_TOKENS": "4096",
		"TZ":                    "Asia/Tbilisi",
	} {
		if got := os.Getenv(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	for _, key := range []string{"DATABASE_URL", "TELEGRAM_BOT_TOKEN", "ADMIN_TOKEN"} {
		if _, exists := os.LookupEnv(key); exists {
			t.Errorf("%s must not be loaded from the fixture environment", key)
		}
	}
}

func unsetEnv(t *testing.T, key string) {
	t.Helper()
	previous, exists := os.LookupEnv(key)
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if exists {
			if err := os.Setenv(key, previous); err != nil {
				t.Error(err)
			}
		} else if err := os.Unsetenv(key); err != nil {
			t.Error(err)
		}
	})
}

func TestEvaluateStatementFixtureFilesRunsOCRAndAgentInMemory(t *testing.T) {
	dir := t.TempDir()
	files := []string{filepath.Join(dir, "01.png"), filepath.Join(dir, "02.png"), filepath.Join(dir, "03.png")}
	for _, name := range files {
		if err := os.WriteFile(name, []byte("test image"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	vision := &statementEvalClient{responses: []llm.Message{
		{Role: "assistant", Content: "29.11, SPAR, 1.15 GEL, списание"},
		{Role: "assistant", Content: "29.11, SPAR, 1.15 GEL, списание\n28.11, FLT*Glovoapp, 118.83 GEL, списание"},
		{Role: "assistant", Content: "28.11, H&M, 42 GEL, списание"},
	}}
	statement := &statementEvalClient{responses: []llm.Message{
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "1", Function: llm.Function{Name: "statement_rows", Arguments: `{"operations":[{"tool":"add_expense","args":{"amount":118.83,"currency":"GEL","category":"фастфуд и перекусы","comment":"FLT*Glovoapp","spent_at":"2026-11-28"}}]}`}}}},
	}}
	var output bytes.Buffer
	if err := evaluateStatementFixtureFiles(context.Background(), files, time.UTC, &statementEvalClient{}, statement, vision, statementEvalRates{}, &output); err != nil {
		t.Fatal(err)
	}
	if len(vision.requests) != 3 || len(statement.requests) != 1 {
		t.Fatalf("OCR-запросы=%d, запросы агента=%d", len(vision.requests), len(statement.requests))
	}
	var userText string
	for _, message := range statement.requests[0] {
		if message.Role == "user" {
			userText = message.Content
		}
	}
	if strings.Count(userText, "SPAR") != 1 || !strings.Contains(userText, "FLT*Glovoapp") || !strings.Contains(userText, "H&M") {
		t.Fatalf("агент получил неверно объединённый OCR: %q", userText)
	}
	if !strings.Contains(output.String(), "Расход 118.83 GEL · фастфуд и перекусы · FLT*Glovoapp") {
		t.Fatalf("не выведена запись из временного хранилища: %s", output.String())
	}
}

func TestEvaluateStatementFixtureFilesFailsWhenAgentWritesNothing(t *testing.T) {
	dir := t.TempDir()
	files := []string{filepath.Join(dir, "01.png"), filepath.Join(dir, "02.png"), filepath.Join(dir, "03.png")}
	for _, name := range files {
		if err := os.WriteFile(name, []byte("test image"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	vision := &statementEvalClient{responses: []llm.Message{
		{Role: "assistant", Content: "01.12, SPAR, 1.15 GEL, списание"},
		{Role: "assistant", Content: "28.11, FLT*Glovoapp, 118.83 GEL, списание"},
		{Role: "assistant", Content: "28.11, H&M, 42 GEL, списание"},
	}}
	agent := &statementEvalClient{responses: []llm.Message{{Role: "assistant", Content: "Уточните сумму одной операции."}}}
	var output bytes.Buffer
	err := evaluateStatementFixtureFiles(context.Background(), files, time.UTC, agent, nil, vision, statementEvalRates{}, &output)
	if err == nil || !strings.Contains(err.Error(), "агент не записал ни одной операции") {
		t.Fatalf("ожидалась ошибка при нулевых записях, получили %v", err)
	}
}

func TestIncompleteStatementReply(t *testing.T) {
	for _, answer := range []string{
		"ИИ не смог завершить разбор этого сообщения, и сам разбор не продолжится.",
		"Из этого сообщения записана только часть операций.",
	} {
		if !incompleteStatementReply(answer) {
			t.Errorf("ответ не распознан как частичный: %q", answer)
		}
	}
	if incompleteStatementReply("Все операции выписки сохранены.") {
		t.Fatal("полный ответ распознан как частичный")
	}
}

func TestStatementFixtureFilesExist(t *testing.T) {
	for _, name := range statementFixtureFiles {
		info, err := os.Stat(filepath.Join("..", "..", name))
		if err != nil || info.Size() == 0 {
			t.Fatalf("фикстура %s недоступна: %v", name, err)
		}
	}
}
