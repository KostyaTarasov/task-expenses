package budget

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type LimitEventRepository interface {
	NotificationsEnabled(context.Context, int64) (bool, error)
	ClaimLimitEvent(context.Context, string, time.Time, time.Time) (domain.CategoryLimitEvent, bool, error)
	FinishLimitEvent(context.Context, domain.CategoryLimitEvent, string, int, time.Time) error
	SentLimitLevel(context.Context, domain.CategoryLimitEvent) (int, error)
	CategoryLimitSpent(context.Context, int64, domain.Category, time.Time, time.Time) (domain.Money, error)
	WatchLimitEvents(context.Context, func(context.Context) error) error
}

type LimitNotifier interface {
	NotifyCategoryLimit(context.Context, domain.CategoryLimitNotification) error
}

func (s *Service) WithLimitNotifications(store LimitEventRepository, notifier LimitNotifier) *Service {
	s.limitEvents, s.limitNotifier = store, notifier
	return s
}

func limitLevel(spent, limit domain.Money) int {
	if limit <= 0 {
		return 0
	}
	if spent >= limit {
		return 100
	}
	if spent >= limit-limit/5 {
		return 80
	}
	return 0
}

func (s *Service) limitMonth() time.Time {
	now := s.now().In(s.location)
	return time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, s.location)
}

func (s *Service) CategoryLimitStatuses(ctx context.Context, userID int64) (domain.CategoryLimitStatuses, error) {
	if userID <= 0 {
		return domain.CategoryLimitStatuses{}, fmt.Errorf("%w: требуется ID владельца лимита", domain.ErrValidation)
	}
	from := s.limitMonth()
	to := from.AddDate(0, 1, -1)
	result := domain.CategoryLimitStatuses{Month: domain.Date{Time: from}, Items: []domain.CategoryLimitStatus{}}
	limits, err := s.repo.CategoryLimits(ctx, &userID)
	if err != nil {
		return result, err
	}
	for _, limit := range limits {
		if limit.UserID != userID {
			return result, fmt.Errorf("%w: владелец лимита не совпадает с пользователем", domain.ErrValidation)
		}
		if limit.Amount > 0 && limit.Category.Valid() {
			result.Items = append(result.Items, domain.CategoryLimitStatus{Category: limit.Category, Limit: limit.Amount, Currency: normalizeCurrency(limit.Currency)})
		}
	}
	spent := map[string]map[string]domain.Money{}
	for i := range result.Items {
		item := &result.Items[i]
		for _, code := range []string{"RUB", item.Currency} {
			if spent[code] == nil {
				if spent[code], err = s.categorySpent(ctx, userID, from, to, code, ""); err != nil {
					return result, err
				}
			}
		}
		item.Spent = spent[item.Currency][string(item.Category)]
		item.SpentRUB = spent["RUB"][string(item.Category)]
		item.Remaining = item.Limit - item.Spent
		item.Level = limitLevel(item.Spent, item.Limit)
	}
	slices.SortFunc(result.Items, func(a, b domain.CategoryLimitStatus) int {
		if a.Level != b.Level {
			return b.Level - a.Level
		}
		return cmp.Compare(a.Category, b.Category)
	})
	return result, nil
}

func (s *Service) categorySpent(ctx context.Context, userID int64, from, to time.Time, currency, category string) (map[string]domain.Money, error) {
	filter := domain.SummaryFilter{UserID: &userID, From: &from, To: &to}
	var rows []domain.OperationTotal
	if currency == "RUB" {
		var err error
		if rows, err = s.repo.OperationTotals(ctx, filter, false); err != nil {
			return nil, err
		}
	} else {
		details, err := s.repo.OperationDetails(ctx, domain.OperationFilter{SummaryFilter: filter, Category: category}, false)
		if err != nil {
			return nil, err
		}
		values, err := s.convertOperations(ctx, details, currency)
		if err != nil {
			return nil, err
		}
		for i, row := range details {
			row.Amount = values[i].Amount
			rows = append(rows, row.OperationTotal)
		}
	}
	spent := map[string]domain.Money{}
	for _, row := range rows {
		if category != "" && row.Category != category {
			continue
		}
		amount := spent[row.Category]
		if err := addDisplayMoney(&amount, row.Amount); err != nil {
			return nil, err
		}
		spent[row.Category] = amount
	}
	return spent, nil
}

func (s *Service) RunLimitNotifications(ctx context.Context) error {
	if s.limitEvents == nil || s.limitNotifier == nil {
		return fmt.Errorf("предупреждения о лимитах не настроены")
	}
	return s.limitEvents.WatchLimitEvents(ctx, s.drainLimitNotifications)
}

func (s *Service) drainLimitNotifications(ctx context.Context) error {
	var failed error
	for ctx.Err() == nil {
		token, now := rand.Text(), s.now()
		event, ok, err := s.limitEvents.ClaimLimitEvent(ctx, token, now, now.Add(5*time.Minute))
		if err != nil || !ok {
			return errors.Join(failed, err)
		}
		level, sendErr := s.sendLimitNotification(ctx, event)
		retryAt := time.Time{}
		if sendErr != nil {
			retryAt = now.Add(10 * time.Minute)
		}
		finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		finishErr := s.limitEvents.FinishLimitEvent(finishCtx, event, token, level, retryAt)
		cancel()
		failed = errors.Join(failed, sendErr)
		if finishErr != nil {
			return errors.Join(failed, finishErr)
		}
	}
	return errors.Join(failed, ctx.Err())
}

func (s *Service) sendLimitNotification(ctx context.Context, event domain.CategoryLimitEvent) (int, error) {
	from := s.limitMonth()
	if event.UserID <= 0 || !event.Category.Valid() || event.Month.String() != from.Format(domain.DateLayout) {
		return 0, nil
	}
	enabled, err := s.limitEvents.NotificationsEnabled(ctx, event.UserID)
	if err != nil {
		return 0, fmt.Errorf("check category limit notification preference: %w", err)
	}
	if !enabled {
		return 0, nil
	}
	limits, err := s.repo.CategoryLimits(ctx, &event.UserID)
	if err != nil {
		return 0, err
	}
	var limit domain.Money
	currency := "RUB"
	for _, item := range limits {
		if item.UserID != event.UserID {
			return 0, fmt.Errorf("%w: владелец лимита не совпадает с получателем", domain.ErrValidation)
		}
		if item.Category == event.Category {
			limit, currency = item.Amount, normalizeCurrency(item.Currency)
		}
	}
	if limit <= 0 {
		return 0, nil
	}
	to := from.AddDate(0, 1, -1)
	spentRUB, err := s.limitEvents.CategoryLimitSpent(ctx, event.UserID, event.Category, from, to)
	if err != nil {
		return 0, err
	}
	spent := spentRUB
	if currency != "RUB" {
		totals, err := s.categorySpent(ctx, event.UserID, from, to, currency, string(event.Category))
		if err != nil {
			return 0, err
		}
		spent = totals[string(event.Category)]
	}
	level := limitLevel(spent, limit)
	if level == 0 {
		return 0, nil
	}
	sent, err := s.limitEvents.SentLimitLevel(ctx, event)
	if err != nil || sent >= level {
		return 0, err
	}
	notice := domain.CategoryLimitNotification{UserID: event.UserID, Month: event.Month, CategoryLimitStatus: domain.CategoryLimitStatus{Category: event.Category, Limit: limit, Currency: currency, Spent: spent, SpentRUB: spentRUB, Remaining: limit - spent, Level: level}}
	sendCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := s.limitNotifier.NotifyCategoryLimit(sendCtx, notice); err != nil && !errors.Is(err, domain.ErrUnreachable) {
		return 0, err
	}
	return level, nil
}
