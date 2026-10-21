package main

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/debt"
	"github.com/KostyaTarasov/task-expenses/internal/assistant"
	"github.com/KostyaTarasov/task-expenses/internal/config"
)

type phraseFile struct {
	Phrases []phrase `yaml:"phrases"`
}
type phrase struct {
	Text  string   `yaml:"text"`
	Calls []string `yaml:"calls"`
}
type recordingClient struct {
	inner llm.Client
	mu    sync.Mutex
	calls []string
}

func (c *recordingClient) Chat(ctx context.Context, messages []llm.Message, tools []llm.Tool) (llm.Message, error) {
	message, err := c.inner.Chat(ctx, messages, tools)
	c.mu.Lock()
	for _, call := range message.ToolCalls {
		c.calls = append(c.calls, call.Function.Name)
	}
	c.mu.Unlock()
	return message, err
}
func (c *recordingClient) reset() { c.mu.Lock(); defer c.mu.Unlock(); c.calls = nil }
func (c *recordingClient) got() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.calls...)
}

func main() {
	raw, err := os.ReadFile("testdata/phrases.yaml")
	if err != nil {
		panic(fmt.Errorf("не удалось прочитать testdata/phrases.yaml: %w", err))
	}
	var set phraseFile
	if err := yaml.Unmarshal(raw, &set); err != nil {
		panic(fmt.Errorf("не удалось разобрать testdata/phrases.yaml: %w", err))
	}
	cfg, err := config.Load()
	if err != nil {
		panic(fmt.Errorf("не удалось загрузить конфигурацию: %w", err))
	}
	if cfg.LLMBaseURL == "" || cfg.LLMModel == "" {
		panic("требуется указать LLM_BASE_URL и LLM_MODEL")
	}
	fallbackURL, fallbackKey := cfg.FallbackEndpoint()
	client := &recordingClient{inner: llm.NewOpenAI(cfg.LLMBaseURL, cfg.LLMAPIKey, cfg.LLMModel, cfg.LLMTimeout, cfg.Temperature).WithFallback(fallbackURL, fallbackKey, cfg.LLMFallbackModels)}
	store := memory.New()
	runner := assistant.New(client, budget.New(store, cfg.Location), cfg.Location).WithDebts(debt.New(store, cfg.Location))
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(len(set.Phrases))*cfg.LLMTimeout*6)
	defer cancel()
	failed := false
	for _, p := range set.Phrases {
		client.reset()
		_, err := runner.Handle(ctx, 1, p.Text)
		got := client.got()
		if err != nil || !reflect.DeepEqual(got, p.Calls) {
			fmt.Printf("ОШИБКА %q: получено %v, ожидалось %v (%v)\n", p.Text, got, p.Calls, err)
			failed = true
		} else {
			fmt.Printf("УСПЕХ %q: %v\n", p.Text, got)
		}
	}
	if failed {
		os.Exit(1)
	}
}
