package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/adapters/quotes"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/assistant"
	"github.com/KostyaTarasov/task-expenses/internal/config"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/joho/godotenv"
)

const statementEvaluationUserID int64 = 1

var statementFixtureFiles = []string{
	"testdata/statement/01.png",
	"testdata/statement/02.png",
	"testdata/statement/03.png",
}

var statementEnvironmentKeys = []string{
	"LLM_BASE_URL",
	"LLM_API_KEY",
	"LLM_MODEL",
	"LLM_FALLBACK_BASE_URL",
	"LLM_FALLBACK_API_KEY",
	"LLM_FALLBACK_MODELS",
	"LLM_STATEMENT_MODELS",
	"LLM_VISION_MODEL",
	"LLM_TIMEOUT",
	"LLM_TEMPERATURE",
	"LLM_MAX_OUTPUT_TOKENS",
	"TZ",
}

var errStatementEnvironment = errors.New(".env недоступен или содержит некорректный формат")

func runStatementFixtures() error {
	if err := loadStatementEnvironment(); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if cfg.LLMBaseURL == "" || cfg.LLMModel == "" || cfg.LLMVisionModel == "" {
		return fmt.Errorf("для проверки выписки задай LLM_BASE_URL, LLM_MODEL и LLM_VISION_MODEL через окружение")
	}
	fallbackURL, fallbackKey := cfg.FallbackEndpoint()
	newAgentClient := func(models string) *recordingClient {
		return &recordingClient{inner: llm.NewOpenAI(cfg.LLMBaseURL, cfg.LLMAPIKey, models, cfg.LLMTimeout, cfg.Temperature).WithOutputLimit(cfg.LLMMaxOutputTokens).WithFallback(fallbackURL, fallbackKey, cfg.LLMFallbackModels)}
	}
	regular := newAgentClient(cfg.LLMModel)
	var statement llm.Client
	var statementMetrics *recordingClient
	if cfg.LLMStatementModels != "" {
		statementMetrics = newAgentClient(cfg.LLMStatementModels)
		statement = statementMetrics
	}
	vision := &recordingClient{inner: llm.NewOpenAI(cfg.LLMBaseURL, cfg.LLMAPIKey, cfg.LLMVisionModel, cfg.LLMTimeout, cfg.Temperature).WithFallback(fallbackURL, fallbackKey, cfg.LLMFallbackModels)}
	quoteClient := quotes.New(quotes.DefaultCoinGeckoURL, quotes.DefaultMOEXURL, 10*time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), cfg.LLMTimeout*15)
	defer cancel()
	agentModels := cfg.LLMStatementModels
	if agentModels == "" {
		agentModels = cfg.LLMModel
	}
	if err := writeStatementOutput(os.Stdout, "Ручной прогон: %d скриншота; используются модели и курс ЦБ, Telegram и рабочая база не используются.\n", len(statementFixtureFiles)); err != nil {
		return err
	}
	if err := writeStatementOutput(os.Stdout, "OCR: %s\nАгент: %s\n", cfg.LLMVisionModel, agentModels); err != nil {
		return err
	}
	err = evaluateStatementFixtureFiles(ctx, statementFixtureFiles, cfg.Location, regular, statement, vision, budget.SharedRates(quoteClient, cfg.Location), os.Stdout)
	if writeErr := writeStatementOutput(os.Stdout, "OCR модели: %s\nАгент модели %s: %s\n", vision.metrics(), cfg.LLMModel, regular.metrics()); writeErr != nil {
		err = errors.Join(err, writeErr)
	}
	if statementMetrics != nil {
		if writeErr := writeStatementOutput(os.Stdout, "Агент модели %s: %s\n", cfg.LLMStatementModels, statementMetrics.metrics()); writeErr != nil {
			err = errors.Join(err, writeErr)
		}
	}
	return err
}

func loadStatementEnvironment() error {
	values, err := godotenv.Read()
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("прочитать LLM-настройки для eval: %w", errStatementEnvironment)
	}
	return applyStatementEnvironment(values)
}

func applyStatementEnvironment(values map[string]string) error {
	for _, key := range statementEnvironmentKeys {
		if _, exists := os.LookupEnv(key); exists {
			continue
		}
		if value, exists := values[key]; exists {
			if err := os.Setenv(key, value); err != nil {
				return fmt.Errorf("установить переменную окружения %s: %w", key, err)
			}
		}
	}
	return nil
}

func evaluateStatementFixtureFiles(ctx context.Context, files []string, location *time.Location, regular, statement, vision llm.Client, rates budget.Rates, output io.Writer) error {
	if len(files) != len(statementFixtureFiles) {
		return fmt.Errorf("нужно ровно %d скриншота, получено %d", len(statementFixtureFiles), len(files))
	}
	store := memory.New()
	expenses := budget.New(store, location).WithRates(rates)
	runner := assistant.New(regular, expenses, location)
	if statement != nil {
		runner.WithStatementClient(statement)
	}
	media := assistant.NewMedia(nil, vision)
	photos := make([]string, 0, len(files))
	var ocrErrors []error
	for _, name := range files {
		data, err := os.ReadFile(name)
		if err != nil {
			return fmt.Errorf("прочитать фикстуру %s: %w", name, err)
		}
		readCtx, _ := llm.WithUsage(assistant.WithPhotoIntent(ctx, "statement"))
		text, truncated, err := media.Photo(readCtx, data, "image/png", "Запиши операции из выписки по фото.")
		if err != nil || strings.TrimSpace(text) == "" {
			if err == nil {
				err = fmt.Errorf("распознавание вернуло пустой текст")
			}
			if writeErr := writeStatementOutput(output, "\n--- %s: ошибка OCR ---\n%s\n", filepath.Base(name), err); writeErr != nil {
				return writeErr
			}
			photos = append(photos, "")
			ocrErrors = append(ocrErrors, err)
			continue
		}
		if err := writeStatementOutput(output, "\n--- OCR %s ---\n%s\n", filepath.Base(name), text); err != nil {
			return err
		}
		if truncated {
			if err := writeStatementOutput(output, "OCR-текст обрезан лимитом длины\n"); err != nil {
				return err
			}
		}
		photos = append(photos, text)
	}
	combined := assistant.CombineStatementPhotos(photos)
	if combined == "" {
		return errors.Join(append(ocrErrors, fmt.Errorf("ни один скриншот не дал пригодного текста"))...)
	}
	agentCtx, _ := llm.WithUsage(assistant.WithPhotoIntent(ctx, "statement"))
	answer, agentErr := runner.ProcessStatement(agentCtx, statementEvaluationUserID, combined, nil)
	if err := writeStatementOutput(output, "\n--- Итог агента ---\n%s\n", answer); err != nil {
		return err
	}
	if incompleteStatementReply(answer) {
		agentErr = errors.Join(agentErr, fmt.Errorf("агент не завершил обработку выписки"))
	}
	entries, err := printStatementEntries(ctx, store, output)
	if err != nil {
		agentErr = errors.Join(agentErr, err)
	}
	if err == nil && entries == 0 {
		agentErr = errors.Join(agentErr, fmt.Errorf("агент не записал ни одной операции"))
	}
	if len(ocrErrors) > 0 {
		agentErr = errors.Join(agentErr, fmt.Errorf("не распознано скриншотов: %d из %d", len(ocrErrors), len(files)))
	}
	return agentErr
}

func incompleteStatementReply(answer string) bool {
	answer = strings.ToLower(answer)
	return strings.Contains(answer, "разбор не продолжится") || strings.Contains(answer, "записана только часть операций")
}

func printStatementEntries(ctx context.Context, store *memory.Repository, output io.Writer) (int, error) {
	userID := statementEvaluationUserID
	expenses, err := store.ListExpenses(ctx, domain.ExpenseFilter{UserID: &userID})
	if err != nil {
		return 0, fmt.Errorf("прочитать тестовые расходы: %w", err)
	}
	incomes, err := store.ListIncomes(ctx, domain.IncomeFilter{UserID: &userID})
	if err != nil {
		return 0, fmt.Errorf("прочитать тестовые доходы: %w", err)
	}
	if err := writeStatementOutput(output, "\n--- Временное хранилище: расходов %d, доходов %d ---\n", len(expenses.Items), len(incomes.Items)); err != nil {
		return 0, err
	}
	for _, entry := range expenses.Items {
		amount, currency := entry.Amount, "RUB"
		if entry.Source != nil {
			amount, currency = entry.Source.Amount, entry.Source.Currency
		}
		if err := writeStatementOutput(output, "Расход %s %s · %s · %s\n", amount, currency, entry.Category, entry.Comment); err != nil {
			return 0, err
		}
	}
	for _, entry := range incomes.Items {
		amount, currency := entry.Amount, "RUB"
		if entry.Source != nil {
			amount, currency = entry.Source.Amount, entry.Source.Currency
		}
		if err := writeStatementOutput(output, "Доход %s %s · %s · %s\n", amount, currency, entry.Category, entry.Comment); err != nil {
			return 0, err
		}
	}
	return len(expenses.Items) + len(incomes.Items), nil
}

func writeStatementOutput(output io.Writer, format string, args ...any) error {
	if _, err := fmt.Fprintf(output, format, args...); err != nil {
		return fmt.Errorf("вывести результат проверки выписки: %w", err)
	}
	return nil
}
