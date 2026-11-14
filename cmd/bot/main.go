package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/adapters/logfile"
	"github.com/KostyaTarasov/task-expenses/internal/adapters/postgres"
	"github.com/KostyaTarasov/task-expenses/internal/adapters/quotes"
	"github.com/KostyaTarasov/task-expenses/internal/app/auth"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/credit"
	"github.com/KostyaTarasov/task-expenses/internal/app/debt"
	"github.com/KostyaTarasov/task-expenses/internal/app/feedback"
	"github.com/KostyaTarasov/task-expenses/internal/app/gift"
	"github.com/KostyaTarasov/task-expenses/internal/app/invest"
	"github.com/KostyaTarasov/task-expenses/internal/app/profile"
	"github.com/KostyaTarasov/task-expenses/internal/app/receipt"
	"github.com/KostyaTarasov/task-expenses/internal/app/subscription"
	"github.com/KostyaTarasov/task-expenses/internal/app/widget"
	"github.com/KostyaTarasov/task-expenses/internal/assistant"
	"github.com/KostyaTarasov/task-expenses/internal/config"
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
	if err := cfg.ValidateBot(); err != nil {
		slog.Error("некорректная конфигурация", "error", err)
		os.Exit(1)
	}
	logger, err := logfile.NewLogger(cfg.LogDir, "bot")
	if err != nil {
		logger.Warn("логи пишутся только в stdout", "error", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	repo, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("не удалось открыть базу данных", "error", err)
		os.Exit(1)
	}
	defer repo.Close()
	quoteClient := quotes.New(quotes.DefaultCoinGeckoURL, quotes.DefaultMOEXURL, 10*time.Second).WithLogger(logger)
	// Один кэш курсов ЦБ на все сервисы: курс на дату скачивается один раз, а не в каждом сервисе заново.
	rates := budget.SharedRates(quoteClient, cfg.Location)
	expenses := budget.New(repo, cfg.Location).WithRates(rates).WithAccounts(repo).WithInputCurrency(repo)
	fallbackURL, fallbackKey := cfg.FallbackEndpoint()
	chat := llm.NewOpenAI(cfg.LLMBaseURL, cfg.LLMAPIKey, cfg.LLMModel, cfg.LLMTimeout, cfg.Temperature).WithOutputLimit(cfg.LLMMaxOutputTokens).WithFallback(fallbackURL, fallbackKey, cfg.LLMFallbackModels).WithLogger(logger)
	investments := invest.New(repo, quoteClient, cfg.PriceTTL, cfg.Location).WithRates(rates).WithAccounts(expenses).WithLogger(logger).WithPriceHistory(repo, quoteClient)
	expenses.WithInvestmentResults(investments)
	debts := debt.New(repo, cfg.Location).WithRates(rates).WithAccounts(expenses)
	credits := credit.New(repo, cfg.Location)
	investments.WithDebts(debts)
	runner := assistant.New(chat, expenses, cfg.Location).WithEffects(repo).WithInvestments(investments).WithDebts(debts).WithCredits(credits).WithLogger(logger)
	var speech assistant.Transcriber
	if cfg.LLMSpeechModel != "" {
		speech = llm.NewOpenAI(cfg.LLMBaseURL, cfg.LLMAPIKey, cfg.LLMSpeechModel, cfg.LLMTimeout, 0).WithLogger(logger)
	}
	var vision llm.Client
	if cfg.LLMVisionModel != "" {
		vision = llm.NewOpenAI(cfg.LLMBaseURL, cfg.LLMAPIKey, cfg.LLMVisionModel, cfg.LLMTimeout, cfg.Temperature).WithLogger(logger)
	}
	const waitingForAI = 32
	receipts := receipt.New(repo).WithAccounts(expenses).WithRates(rates).WithLocation(cfg.Location).WithShareDebts(debts)
	handler := telegramadapter.New(runner, expenses, logger).WithPanel(auth.New(repo, cfg.AdminIDs), cfg.PanelURL).WithMenu(investments).WithDebts(debts).WithCredits(credits).
		WithMedia(assistant.NewMedia(speech, vision)).WithAIQueue(cfg.LLMConcurrency, waitingForAI).WithFeedback(feedback.New(repo)).WithWidgets(widget.New(repo).WithSwitchedOff(cfg.WidgetsDisabled)).WithReceipts(receipts).WithAIUsage(repo).WithProfile(profile.New(repo)).WithSubscriptions(subscription.New(repo)).WithGifts(gift.New(repo))
	b, err := bot.New(cfg.TelegramToken, bot.WithDefaultHandler(handler.Handle), bot.WithNotAsyncHandlers())
	if err != nil {
		logger.Error("не удалось создать Telegram-бота", "error", err)
		os.Exit(1)
	}
	notifier := telegramadapter.NewNotifier(b, logger)
	expenses.WithLimitNotifications(repo, notifier).WithWeeklyDigest(repo, notifier, receipts, credits)
	debts.WithNotifier(notifier)
	credits.WithNotifier(notifier)
	investments.WithMaturityReminders(repo, notifier)
	if me, err := b.GetMe(ctx); err != nil {
		logger.Warn("не удалось узнать имя бота, ссылки-приглашения для долгов недоступны", "error", err)
	} else {
		handler.WithBotUsername(me.Username)
	}
	for _, commandScope := range []struct {
		name  string
		scope models.BotCommandScope
	}{
		{name: "по умолчанию", scope: &models.BotCommandScopeDefault{}},
		{name: "личные чаты", scope: &models.BotCommandScopeAllPrivateChats{}},
	} {
		updated, err := b.SetMyCommands(ctx, &bot.SetMyCommandsParams{
			Commands: telegramadapter.BotCommands,
			Scope:    commandScope.scope,
		})
		if err != nil {
			logger.Warn("не удалось обновить меню команд бота", "scope", commandScope.name, "error", err)
		} else if !updated {
			logger.Warn("Telegram не подтвердил обновление меню команд бота", "scope", commandScope.name)
		}
	}
	if _, err := b.SetMyDescription(ctx, &bot.SetMyDescriptionParams{Description: telegramadapter.BotDescription}); err != nil {
		logger.Warn("не удалось обновить описание бота", "error", err)
	}
	if _, err := b.SetMyShortDescription(ctx, &bot.SetMyShortDescriptionParams{ShortDescription: telegramadapter.BotShortDescription}); err != nil {
		logger.Warn("не удалось обновить краткое описание бота", "error", err)
	}
	var menuButton models.InputMenuButton = models.MenuButtonCommands{Type: models.MenuButtonTypeCommands}
	if strings.HasPrefix(cfg.PanelURL, "https://") {
		menuButton = models.MenuButtonWebApp{Type: models.MenuButtonTypeWebApp, Text: telegramadapter.PanelButton, WebApp: models.WebAppInfo{URL: cfg.PanelURL + "/app"}}
	}
	if _, err := b.SetChatMenuButton(ctx, &bot.SetChatMenuButtonParams{MenuButton: menuButton}); err != nil {
		logger.Warn("не удалось установить кнопку меню", "error", err)
	}
	logger.Info("Бот запущен")
	if err := handler.Run(ctx, b, repo, cfg.LLMConcurrency+4, func(jobCtx context.Context) { remindDebts(jobCtx, debts, logger) }, func(jobCtx context.Context) { handler.RunReceiptReminders(jobCtx, b) }, func(jobCtx context.Context) { remindCredits(jobCtx, credits, logger) }, func(jobCtx context.Context) { remindDeposits(jobCtx, investments, logger) }, func(jobCtx context.Context) { remindWeeklyDigest(jobCtx, expenses, logger) }, func(jobCtx context.Context) { syncPriceHistory(jobCtx, investments, logger) }, func(jobCtx context.Context) { watchCategoryLimits(jobCtx, expenses, logger) }, func(jobCtx context.Context) { handler.RunSubscriptionReminders(jobCtx, notifier) }); err != nil {
		logger.Error("бот остановлен", "error", err)
	}

}

func remindWeeklyDigest(ctx context.Context, expenses *budget.Service, logger *slog.Logger) {
	ticker := time.NewTicker(10 * time.Minute)
	defer ticker.Stop()
	for {
		sent, err := expenses.SendWeeklyDigests(ctx)
		if err != nil {
			logger.Error("не удалось отправить итоги недели", "error", err)
		} else if sent > 0 {
			logger.Info("отправлены итоги недели", "users", sent)
		}
		if _, err := expenses.SendEntryReminders(ctx); err != nil {
			logger.Error("не удалось отправить напоминания об учёте", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func watchCategoryLimits(ctx context.Context, expenses *budget.Service, logger *slog.Logger) {
	retry := time.Second
	for ctx.Err() == nil {
		if err := expenses.RunLimitNotifications(ctx); err != nil && ctx.Err() == nil {
			logger.Error("не удалось обработать предупреждения о лимитах", "error", err)
		}
		if ctx.Err() != nil {
			return
		}
		timer := time.NewTimer(retry)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		retry = min(retry*2, time.Minute)
	}
}

func remindCredits(ctx context.Context, credits *credit.Service, logger *slog.Logger) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		sent, err := credits.SendReminders(ctx)
		if err != nil {
			logger.Error("не удалось отправить напоминания о кредитах", "error", err)
		} else if sent > 0 {
			logger.Info("отправлены напоминания о кредитах", "payments", sent)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func remindDeposits(ctx context.Context, investments *invest.Service, logger *slog.Logger) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		sent, err := investments.SendMaturityReminders(ctx)
		if err != nil {
			logger.Error("не удалось отправить напоминания об окончании вкладов", "error", err)
		} else if sent > 0 {
			logger.Info("отправлены напоминания об окончании вкладов", "deposits", sent)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func syncPriceHistory(ctx context.Context, investments *invest.Service, logger *slog.Logger) {
	for {
		wait := 3 * time.Hour
		if err := investments.SyncPriceHistory(ctx); err != nil {
			wait = 20 * time.Minute
			logger.Warn("история цен загружена не полностью, повторю позже", "error", err, "retry_in", wait.String())
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func remindDebts(ctx context.Context, debts *debt.Service, logger *slog.Logger) {
	const firstRetry, maxRetry = 10 * time.Minute, time.Hour
	retry := firstRetry
	for {
		sent, err := debts.SendReminders(ctx)
		wait := time.Until(debts.NextReminder())
		if err != nil {
			logger.Error("не удалось разослать напоминания о долгах, повторю позже", "error", err, "retry_in", retry.String())
			wait, retry = retry, min(retry*2, maxRetry)
		} else {
			retry = firstRetry
			if sent > 0 {
				logger.Info("разосланы напоминания о долгах", "users", sent)
			}
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
