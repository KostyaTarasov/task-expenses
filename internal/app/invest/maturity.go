package invest

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const (
	maturityReminderHour = 15
	maturityAdvanceDays  = 3
)

type MaturityStore interface {
	NotificationsEnabled(context.Context, int64) (bool, error)
	MarkDepositReminded(ctx context.Context, id, userID int64, day time.Time) error
	SnoozeDepositReminder(ctx context.Context, id, userID int64) error
}

type MaturityNotifier interface {
	NotifyDepositMatured(context.Context, domain.DepositView) error
}

func (s *Service) WithMaturityReminders(store MaturityStore, notifier MaturityNotifier) *Service {
	s.maturityStore, s.maturityNotifier = store, notifier
	return s
}

func (s *Service) SendMaturityReminders(ctx context.Context) (int, error) {
	if s.maturityStore == nil || s.maturityNotifier == nil || s.now().In(s.location).Hour() < maturityReminderHour {
		return 0, nil
	}
	today := s.today()
	deposits, err := s.repo.ListDeposits(ctx, nil)
	if err != nil {
		return 0, err
	}
	sent := 0
	var failed error
	for _, deposit := range deposits {
		if !maturityDue(deposit, today) || s.touchedOn(deposit, today) {
			continue
		}
		enabled, err := s.maturityStore.NotificationsEnabled(ctx, deposit.UserID)
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("check deposit reminder preference: %w", err))
			continue
		}
		if !enabled {
			continue
		}
		err = s.maturityNotifier.NotifyDepositMatured(ctx, s.depositView(ctx, deposit))
		if err != nil && !errors.Is(err, domain.ErrUnreachable) {
			failed = errors.Join(failed, err)
			continue
		}
		if markErr := s.maturityStore.MarkDepositReminded(ctx, deposit.ID, deposit.UserID, today); markErr != nil {
			return sent, errors.Join(failed, markErr)
		}
		if err == nil {
			sent++
		}
	}
	return sent, failed
}

func maturityDue(deposit domain.Deposit, today time.Time) bool {
	maturity := deposit.MaturityAt()
	if deposit.ClosedAt != nil || maturity == nil {
		return false
	}
	if after(*maturity, today) {
		advanceFrom := maturity.AddDate(0, 0, -maturityAdvanceDays)
		if after(advanceFrom, today) || !after(advanceFrom, deposit.OpenedAt.Time) {
			return false
		}
		return deposit.RemindedOn == nil
	}
	return deposit.RemindedOn == nil || after(*maturity, deposit.RemindedOn.Time) || deposit.Snoozed && after(today, deposit.RemindedOn.Time)
}

func (s *Service) touchedOn(deposit domain.Deposit, day time.Time) bool {
	touched := func(at time.Time) bool {
		return !at.IsZero() && at.In(s.location).Format(domain.DateLayout) == day.Format(domain.DateLayout)
	}
	if touched(deposit.CreatedAt) || touched(deposit.UpdatedAt) {
		return true
	}
	for _, event := range deposit.Events {
		if touched(event.CreatedAt) {
			return true
		}
	}
	return false
}

func (s *Service) SnoozeMaturityReminder(ctx context.Context, id, userID int64) error {
	if id <= 0 || userID <= 0 {
		return fmt.Errorf("%w: некорректный ID вклада или пользователя", domain.ErrValidation)
	}
	if s.maturityStore == nil {
		return fmt.Errorf("%w: напоминания о вкладах выключены", domain.ErrValidation)
	}
	return s.maturityStore.SnoozeDepositReminder(ctx, id, userID)
}
