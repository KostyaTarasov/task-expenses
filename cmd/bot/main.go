package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/agent"
	"github.com/KostyaTarasov/task-expenses/internal/config"
	"github.com/KostyaTarasov/task-expenses/internal/llm"
	"github.com/KostyaTarasov/task-expenses/internal/quotes"
	"github.com/KostyaTarasov/task-expenses/internal/service"
	"github.com/KostyaTarasov/task-expenses/internal/storage"
	telegramadapter "github.com/KostyaTarasov/task-expenses/internal/telegram"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("некорректная конфигурация", "error", err)
		os.Exit(1)
	}
	if err := cfg.ValidateBot(); err != nil {
		slog.Error("некорректная конфигурация", "error", err)
		os.Exit(1)
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	repo, err := storage.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("не удалось открыть базу данных", "error", err)
		os.Exit(1)
	}
	defer repo.Close()
	quoteClient := quotes.New(quotes.DefaultCoinGeckoURL, quotes.DefaultMOEXURL, 10*time.Second)
	expenses := service.New(repo, cfg.Location).WithRates(quoteClient)
	fallbackURL, fallbackKey := cfg.FallbackEndpoint()
	chat := llm.NewOpenAI(cfg.LLMBaseURL, cfg.LLMAPIKey, cfg.LLMModel, cfg.LLMTimeout, cfg.Temperature).WithFallback(fallbackURL, fallbackKey, cfg.LLMFallbackModels)
	investments := service.NewInvestments(repo, quoteClient, cfg.PriceTTL, cfg.Location).WithRates(quoteClient)
	runner := agent.New(chat, expenses, cfg.Location).WithInvestments(investments).WithLogger(logger)
	handler := telegramadapter.New(runner, expenses, cfg.AllowedIDs, logger).WithPanel(service.NewAuth(repo, cfg.AdminIDs), cfg.PanelURL)
	b, err := bot.New(cfg.TelegramToken, bot.WithDefaultHandler(handler.Handle))
	if err != nil {
		logger.Error("не удалось создать Telegram-бота", "error", err)
		os.Exit(1)
	}
	if _, err := b.SetMyCommands(ctx, &bot.SetMyCommandsParams{Commands: []models.BotCommand{{Command: "panel", Description: "Открыть веб-панель"}}}); err != nil {
		logger.Warn("не удалось обновить меню команд бота", "error", err)
	}
	if len(cfg.AllowedIDs) == 0 {
		logger.Warn("ALLOWED_TELEGRAM_IDS не задан: доступ разрешён всем пользователям в личных чатах")
	}
	logger.Info("Бот запущен")
	b.Start(ctx)
}
