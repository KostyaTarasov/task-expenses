package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/go-telegram/bot"
	"github.com/KostyaTarasov/task-expenses/internal/agent"
	"github.com/KostyaTarasov/task-expenses/internal/config"
	"github.com/KostyaTarasov/task-expenses/internal/llm"
	"github.com/KostyaTarasov/task-expenses/internal/service"
	"github.com/KostyaTarasov/task-expenses/internal/storage"
	telegramadapter "github.com/KostyaTarasov/task-expenses/internal/telegram"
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
	expenses := service.New(repo, cfg.Location)
	chat := llm.NewOpenAI(cfg.LLMBaseURL, cfg.LLMAPIKey, cfg.LLMModel, cfg.LLMTimeout, cfg.Temperature)
	handler := telegramadapter.New(agent.New(chat, expenses, cfg.Location), expenses, cfg.AllowedIDs, logger)
	b, err := bot.New(cfg.TelegramToken, bot.WithDefaultHandler(handler.Handle))
	if err != nil {
		logger.Error("не удалось создать Telegram-бота", "error", err)
		os.Exit(1)
	}
	if len(cfg.AllowedIDs) == 0 {
		logger.Warn("ALLOWED_TELEGRAM_IDS не задан: доступ разрешён всем пользователям в личных чатах")
	}
	logger.Info("Бот запущен")
	b.Start(ctx)
}
