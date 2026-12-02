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
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "1", Function: llm.Function{Name: "add_expense", Arguments: `{"amount":118.83,"currency":"GEL","category":"фастфуд и перекусы","comment":"FLT*Glovoapp","spent_at":"2026-11-28"}`}}}},
		{Role: "assistant", Content: "Готово"},
	}}
	var output bytes.Buffer
	if err := evaluateStatementFixtureFiles(context.Background(), files, time.UTC, &statementEvalClient{}, statement, vision, statementEvalRates{}, &output); err != nil {
		t.Fatal(err)
	}
	if len(vision.requests) != 3 || len(statement.requests) != 2 {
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

func TestStatementFixtureFilesExist(t *testing.T) {
	for _, name := range statementFixtureFiles {
		info, err := os.Stat(filepath.Join("..", "..", name))
		if err != nil || info.Size() == 0 {
			t.Fatalf("фикстура %s недоступна: %v", name, err)
		}
	}
}
