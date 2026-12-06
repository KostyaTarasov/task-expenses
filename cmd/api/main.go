package main

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/logfile"
	"github.com/KostyaTarasov/task-expenses/internal/adapters/postgres"
	"github.com/KostyaTarasov/task-expenses/internal/adapters/quotes"
	"github.com/KostyaTarasov/task-expenses/internal/app/auth"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/credit"
	"github.com/KostyaTarasov/task-expenses/internal/app/debt"
	"github.com/KostyaTarasov/task-expenses/internal/app/feedback"
	"github.com/KostyaTarasov/task-expenses/internal/app/invest"
	"github.com/KostyaTarasov/task-expenses/internal/app/receipt"
	"github.com/KostyaTarasov/task-expenses/internal/app/widget"
	"github.com/KostyaTarasov/task-expenses/internal/config"
	"github.com/KostyaTarasov/task-expenses/internal/transport/httpapi"
	telegramadapter "github.com/KostyaTarasov/task-expenses/internal/transport/telegram"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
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
	logger, err := logfile.NewLogger(cfg.LogDir, "api")
	if err != nil {
		logger.Warn("логи пишутся только в stdout", "error", err)
	}
	ctx := context.Background()
	repo, err := postgres.Open(ctx, cfg.DatabaseURL)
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
	quoteClient := quotes.New(quotes.DefaultCoinGeckoURL, quotes.DefaultMOEXURL, 10*time.Second).WithLogger(logger).WithCoinMarketCap(quotes.DefaultCoinMarketCapURL, cfg.CoinMarketCapAPIKey)
	rates := budget.SharedRates(quoteClient, cfg.Location).WithHistory(repo, quoteClient)
	expenses := budget.New(repo, cfg.Location).WithRates(rates).WithAccounts(repo).WithInputCurrency(repo).WithLanguage(repo)
	expenses.WithSavingsGoals(repo).WithWeeklyDigest(repo, nil, nil, nil)
	debts := debt.New(repo, cfg.Location).WithRates(rates).WithAccounts(expenses)
	credits := credit.New(repo, cfg.Location)
	investments := invest.New(repo, quoteClient, cfg.PriceTTL, cfg.Location).WithLogger(logger).WithRates(rates).WithDebts(debts).WithAccounts(expenses).WithPriceHistory(repo, quoteClient)
	expenses.WithInvestmentResults(investments)
	handler := http.NewServeMux()
	options := []httpapi.Option{httpapi.WithWidgets(widget.New(repo))}
	receipts := receipt.New(repo).WithAccounts(expenses).WithRates(rates).WithLocation(cfg.Location).WithShareDebts(debts)
	if cfg.TelegramToken != "" {
		telegram, err := bot.New(cfg.TelegramToken, bot.WithSkipGetMe())
		if err != nil {
			logger.Error("не удалось подготовить отправку файлов в Telegram", "error", err)
			os.Exit(1)
		}
		options = append(options, httpapi.WithDocumentSender(func(ctx context.Context, chatID int64, name string, data []byte) error {
			_, err := telegram.SendDocument(ctx, &bot.SendDocumentParams{ChatID: chatID, Document: &models.InputFileUpload{Filename: name, Data: bytes.NewReader(data)}})
			return err
		}))
		if cfg.TelegramBotUsername != "" {
			language := func(ctx context.Context, userID int64) string { lang, _ := expenses.Language(ctx, userID); return lang }
			debts.WithNotifier(telegramadapter.NewNotifier(telegram, logger).WithLanguage(language))
			receiptBot := telegramadapter.New(nil, expenses, logger).
				WithPanel(auth.New(repo, cfg.AdminIDs).WithBotToken(cfg.TelegramToken), cfg.PanelURL).
				WithReceipts(receipts).WithDebts(debts).WithBotUsername(cfg.TelegramBotUsername)
			options = append(options,
				httpapi.WithReceiptInvitationSender(receiptBot.ReceiptInvitationSender(telegram)),
				httpapi.WithReceiptInvitationPreparer(receiptBot.ReceiptInvitationPreparer(telegram)),
				httpapi.WithReceiptContactPreparer(receiptBot.ReceiptContactPreparer(telegram)),
				httpapi.WithReceiptDeleted(receiptBot.ReceiptDeletedNotifier(telegram)),
			)
			receipts.WithShareChanged(telegramadapter.ReceiptShareNotifier(telegram, cfg.TelegramBotUsername, logger, language))
			receipts.WithOwnerUpdated(receiptBot.ReceiptOwnerUpdater(telegram))
		}
	}
	handler.Handle("/", httpapi.NewWithReceipts(expenses, investments, debts, logger, auth.New(repo, cfg.AdminIDs).WithBotToken(cfg.TelegramToken), cfg.TelegramBotUsername, credits, feedback.New(repo), receipts, options...))
	handler.Handle("/api/admin/", adminHandler(ctx, cfg, logger))
	// Таймауты не дают медленным соединениям держать сервер; запись — с запасом на выгрузку в Excel с котировками.
	server := &http.Server{
		Addr: cfg.HTTPAddr, Handler: handler,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 2 * time.Minute, IdleTimeout: 2 * time.Minute,
	}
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

// adminHandler — служебный SQL и логи по ADMIN_TOKEN, в обход сессий панели.
func adminHandler(ctx context.Context, cfg config.Config, logger *slog.Logger) http.Handler {
	var sql httpapi.AdminSQL
	if cfg.AdminToken != "" && cfg.AdminDatabaseURL != "" {
		admin, err := postgres.OpenAdminSQL(ctx, cfg.AdminDatabaseURL)
		if err != nil {
			logger.Error("служебный SQL недоступен", "error", err)
		} else {
			sql = admin
		}
	}
	var logs httpapi.AdminLogs
	if cfg.LogDir != "" {
		logs = logfile.Reader{Dir: cfg.LogDir}
	}
	return httpapi.NewAdmin(cfg.AdminToken, sql, logs, logger)
}
