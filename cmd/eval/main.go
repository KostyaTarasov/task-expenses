package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math/big"
	"os"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/debt"
	"github.com/KostyaTarasov/task-expenses/internal/assistant"
	"github.com/KostyaTarasov/task-expenses/internal/config"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"gopkg.in/yaml.v3"
)

type phraseFile struct {
	Phrases []phrase `yaml:"phrases"`
}
type expectedEntry struct {
	Amount       string `yaml:"amount"`
	Category     string `yaml:"category"`
	Currency     string `yaml:"currency"`
	Counterparty string `yaml:"counterparty"`
	Direction    string `yaml:"direction"`
}
type expectedState struct {
	Expenses []expectedEntry `yaml:"expenses"`
	Incomes  []expectedEntry `yaml:"incomes"`
	Debts    []expectedEntry `yaml:"debts"`
}
type phrase struct {
	Text         string          `yaml:"text"`
	Turns        []string        `yaml:"turns"`
	Calls        []string        `yaml:"calls"`
	Arguments    []string        `yaml:"arguments"`
	SeedExpenses []expectedEntry `yaml:"seed_expenses"`
	Expected     expectedState   `yaml:"expected"`
}
type recordingClient struct {
	inner llm.Client
	mu    sync.Mutex
	calls []llm.ToolCall
	usage map[*llm.Usage]bool
}

func (c *recordingClient) Chat(ctx context.Context, messages []llm.Message, tools []llm.Tool) (llm.Message, error) {
	message, err := c.inner.Chat(ctx, messages, tools)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, message.ToolCalls...)
	if usage := llm.ContextUsage(ctx); usage != nil {
		if c.usage == nil {
			c.usage = map[*llm.Usage]bool{}
		}
		c.usage[usage] = true
	}
	return message, err
}
func (c *recordingClient) OutputLimit() int {
	if client, ok := c.inner.(interface{ OutputLimit() int }); ok {
		return client.OutputLimit()
	}
	return 8192
}
func (c *recordingClient) reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = nil
	c.usage = map[*llm.Usage]bool{}
}
func (c *recordingClient) got() []llm.ToolCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]llm.ToolCall(nil), c.calls...)
}
func (c *recordingClient) metrics() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var prompts, completion, calls, attempts, limits, timeouts int64
	for usage := range c.usage {
		prompts += usage.PromptTokens.Load()
		completion += usage.CompletionTokens.Load()
		calls += usage.Calls.Load()
		attempts += usage.Attempts.Load()
		limits += usage.RateLimits.Load()
		timeouts += usage.Timeouts.Load()
	}
	return fmt.Sprintf("llm_calls=%d attempts=%d prompt_tokens=%d completion_tokens=%d 429=%d timeouts=%d", calls, attempts, prompts, completion, limits, timeouts)
}
func checkCalls(p phrase, calls []llm.ToolCall) error {
	names := []string{}
	for _, call := range calls {
		names = append(names, call.Function.Name)
	}
	if !reflect.DeepEqual(names, p.Calls) {
		return fmt.Errorf("инструменты: получено %v, ожидалось %v", names, p.Calls)
	}
	if len(p.Arguments) > 0 && len(p.Arguments) != len(calls) {
		return fmt.Errorf("число ожиданий аргументов не совпало")
	}
	for i, expected := range p.Arguments {
		decode := func(raw string) (map[string]any, error) {
			decoder := json.NewDecoder(strings.NewReader(raw))
			decoder.UseNumber()
			var value map[string]any
			err := decoder.Decode(&value)
			return value, err
		}
		want, err := decode(expected)
		if err != nil {
			return err
		}
		got, err := decode(calls[i].Function.Arguments)
		if err != nil {
			return err
		}
		for key, value := range want {
			if !sameArgument(value, got[key]) {
				return fmt.Errorf("%s: аргумент %s=%v, ожидалось %v", calls[i].Function.Name, key, got[key], value)
			}
		}
	}
	return nil
}
func sameArgument(want, got any) bool {
	a, ok := want.(json.Number)
	if ok {
		b, ok := got.(json.Number)
		if !ok {
			return false
		}
		first, firstOK := new(big.Rat).SetString(string(a))
		second, secondOK := new(big.Rat).SetString(string(b))
		return firstOK && secondOK && first.Cmp(second) == 0
	}
	return reflect.DeepEqual(want, got)
}

func checkState(ctx context.Context, store *memory.Repository, p phrase, user int64) error {
	expenses, err := store.ListExpenses(ctx, domain.ExpenseFilter{UserID: &user})
	if err != nil {
		return err
	}
	incomes, err := store.ListIncomes(ctx, domain.IncomeFilter{UserID: &user})
	if err != nil {
		return err
	}
	debts, err := store.ListDebts(ctx, domain.DebtFilter{UserID: user, IncludeClosed: true})
	if err != nil {
		return err
	}
	match := func(wants []expectedEntry, items []expectedEntry) error {
		if len(wants) != len(items) {
			return fmt.Errorf("число записей: %d, ожидалось %d", len(items), len(wants))
		}
		used := map[int]bool{}
		for _, want := range wants {
			found := -1
			for i, got := range items {
				if used[i] {
					continue
				}
				if want.Amount != got.Amount || want.Category != "" && want.Category != got.Category || want.Currency != "" && want.Currency != got.Currency || want.Counterparty != "" && want.Counterparty != got.Counterparty || want.Direction != "" && want.Direction != got.Direction {
					continue
				}
				found = i
				break
			}
			if found < 0 {
				return fmt.Errorf("не найдена ожидаемая запись %+v среди %+v", want, items)
			}
			used[found] = true
		}
		return nil
	}
	var expenseItems, incomeItems, debtItems []expectedEntry
	for _, entry := range expenses.Items {
		expenseItems = append(expenseItems, expectedEntry{Amount: entry.Amount.String(), Category: string(entry.Category), Currency: "RUB"})
	}
	for _, entry := range incomes.Items {
		incomeItems = append(incomeItems, expectedEntry{Amount: entry.Amount.String(), Category: string(entry.Category), Currency: "RUB"})
	}
	for _, entry := range debts {
		debtItems = append(debtItems, expectedEntry{Amount: entry.Amount.String(), Currency: entry.Currency, Counterparty: entry.Counterparty, Direction: string(entry.ViewedBy(user).Direction)})
	}
	if err := match(p.Expected.Expenses, expenseItems); err != nil {
		return fmt.Errorf("расходы: %w", err)
	}
	if err := match(p.Expected.Incomes, incomeItems); err != nil {
		return fmt.Errorf("доходы: %w", err)
	}
	if err := match(p.Expected.Debts, debtItems); err != nil {
		return fmt.Errorf("долги: %w", err)
	}
	all, err := store.ListExpenses(ctx, domain.ExpenseFilter{})
	if err != nil {
		return err
	}
	allIncome, err := store.ListIncomes(ctx, domain.IncomeFilter{})
	if err != nil {
		return err
	}
	if all.TotalCount != expenses.TotalCount || allIncome.TotalCount != incomes.TotalCount {
		return fmt.Errorf("запись попала другому пользователю")
	}
	return nil
}
func main() {
	filter := flag.String("filter", "", "Регулярное выражение для выбора сценариев")
	limit := flag.Int("limit", 5, "Максимум сценариев за запуск; 0 — все")
	pause := flag.Duration("pause", 0, "Пауза перед каждым сообщением, кроме первого, чтобы не упираться в лимит токенов в минуту")
	statementFixtures := flag.Bool("statement-fixtures", false, "Вручную проверить три скриншота выписки реальными моделями; записи только в памяти")
	flag.Parse()
	if *statementFixtures {
		if err := runStatementFixtures(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	matcher, err := regexp.Compile(*filter)
	if err != nil || *limit < 0 {
		panic("неверный filter или limit")
	}
	raw, err := os.ReadFile("testdata/phrases.yaml")
	if err != nil {
		panic(err)
	}
	var set phraseFile
	if err := yaml.Unmarshal(raw, &set); err != nil {
		panic(err)
	}
	cfg, err := config.Load()
	if err != nil {
		panic(err)
	}
	if cfg.LLMBaseURL == "" || cfg.LLMModel == "" {
		panic("требуется указать LLM_BASE_URL и LLM_MODEL")
	}
	fallbackURL, fallbackKey := cfg.FallbackEndpoint()
	client := &recordingClient{inner: llm.NewOpenAI(cfg.LLMBaseURL, cfg.LLMAPIKey, cfg.LLMModel, cfg.LLMTimeout, cfg.Temperature).WithOutputLimit(cfg.LLMMaxOutputTokens).WithFallback(fallbackURL, fallbackKey, cfg.LLMFallbackModels)}
	failed := false
	processed := 0
	var wait time.Duration
	for index, p := range set.Phrases {
		if !matcher.MatchString(p.Text + strings.Join(p.Turns, " ")) {
			continue
		}
		if *limit > 0 && processed >= *limit {
			break
		}
		processed++
		client.reset()
		store := memory.New()
		expenses := budget.New(store, cfg.Location)
		runner := assistant.New(client, expenses, cfg.Location).WithDebts(debt.New(store, cfg.Location))
		ctx, cancel := context.WithTimeout(context.Background(), cfg.LLMTimeout*6*time.Duration(max(1, len(p.Turns))))
		user := int64(index + 1)
		started := time.Now()
		for _, seed := range p.SeedExpenses {
			amount, parseErr := domain.ParseMoney(seed.Amount)
			if parseErr != nil {
				panic(parseErr)
			}
			if _, err := expenses.Create(ctx, domain.CreateExpense{UserID: user, Amount: amount, Category: domain.Category(seed.Category), Comment: "такси", AllowDuplicate: true}); err != nil {
				panic(err)
			}
		}
		turns := p.Turns
		if len(turns) == 0 {
			turns = []string{p.Text}
		}
		var resultErr error
		for _, text := range turns {
			time.Sleep(wait)
			wait = *pause
			if _, resultErr = runner.Handle(ctx, user, text); resultErr != nil {
				break
			}
		}
		if resultErr == nil {
			resultErr = errors.Join(checkCalls(p, client.got()), checkState(ctx, store, p, user))
		}
		status := "УСПЕХ"
		if resultErr != nil {
			failed = true
			status = "ОШИБКА"
		}
		fmt.Printf("%s %q: ms=%d %s (%v)\n", status, turns, time.Since(started).Milliseconds(), client.metrics(), resultErr)
		cancel()
	}
	if processed == 0 {
		fmt.Println("Не найдено подходящих сценариев")
		os.Exit(1)
	}
	if failed {
		os.Exit(1)
	}
}
