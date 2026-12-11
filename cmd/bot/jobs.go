package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/debt"
	"github.com/KostyaTarasov/task-expenses/internal/app/invest"
)

func every(ctx context.Context, interval time.Duration, logger *slog.Logger, what string, send func(context.Context) (int, error)) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if sent, err := send(ctx); err != nil {
			logger.Error("не удалось отправить "+what, "error", err)
		} else if sent > 0 {
			logger.Info("отправлены "+what, "count", sent)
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

func warmCryptoQuotes(ctx context.Context, investments *invest.Service, interval time.Duration) {
	if interval <= 0 {
		return
	}
	next := nextCryptoWarmup(time.Now(), interval, false)
	for ctx.Err() == nil {
		timer := time.NewTimer(time.Until(next))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		if ctx.Err() != nil {
			return
		}
		refreshCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		err := investments.WarmCryptoQuotes(refreshCtx, interval)
		cancel()
		next = nextCryptoWarmup(time.Now(), interval, err != nil)
	}
}

func nextCryptoWarmup(now time.Time, interval time.Duration, failed bool) time.Time {
	if failed {
		now = now.Add(max(interval, 15*time.Minute))
		if boundary := now.Truncate(interval); boundary.Equal(now) {
			return boundary
		}
	}
	return now.Truncate(interval).Add(interval)
}
