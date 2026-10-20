package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/config"
	"github.com/KostyaTarasov/task-expenses/internal/httpapi"
	"github.com/KostyaTarasov/task-expenses/internal/quotes"
	"github.com/KostyaTarasov/task-expenses/internal/service"
	"github.com/KostyaTarasov/task-expenses/internal/storage"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("некорректная конфигурация", "error", err)
		os.Exit(1)
	}
	if err := cfg.ValidateDatabase(); err != nil {
		slog.Error("некорректная конфигурация", "error", err)
		os.Exit(1)
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx := context.Background()
	repo, err := storage.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("не удалось открыть базу данных", "error", err)
		os.Exit(1)
	}
	defer repo.Close()
	if cfg.SeedDemo {
		if err := repo.SeedDemo(ctx, time.Now().In(cfg.Location)); err != nil {
			logger.Error("не удалось заполнить базу демонстрационными данными", "error", err)
			os.Exit(1)
		}
	}
	quoteClient := quotes.New(quotes.DefaultCoinGeckoURL, quotes.DefaultMOEXURL, 10*time.Second)
	investments := service.NewInvestments(repo, quoteClient, cfg.PriceTTL, cfg.Location).WithRates(quoteClient)
	expenses := service.New(repo, cfg.Location).WithRates(quoteClient)
	server := &http.Server{Addr: cfg.HTTPAddr, Handler: httpapi.New(expenses, investments, logger, service.NewAuth(repo, cfg.AdminIDs)), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		logger.Info("API запущен", "addr", cfg.HTTPAddr)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("работа API прервана", "error", err)
			os.Exit(1)
		}
	}()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdown); err != nil {
		logger.Error("не удалось корректно остановить сервер", "error", err)
	}
}
