package debt

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const InviteReminderEvery = 6 * time.Hour

var ErrReminderTooSoon = errors.New("напомнить можно позже")

type reminderRepository interface {
	AddDebtReminder(ctx context.Context, debtID, creatorID, inviteeID int64, at time.Time) error
	LastDebtReminder(ctx context.Context, debtID int64) (time.Time, bool, error)
}

func (s *Service) RemindInvite(ctx context.Context, id, userID int64) (domain.Debt, time.Time, error) {
	repo, ok := s.repo.(reminderRepository)
	if !ok || s.notifier == nil {
		return domain.Debt{}, time.Time{}, fmt.Errorf("%w: напоминания сейчас недоступны", domain.ErrValidation)
	}
	if id <= 0 || userID <= 0 {
		return domain.Debt{}, time.Time{}, domain.ErrDebtNotFound
	}
	current, err := s.repo.GetDebt(ctx, id, userID)
	if err != nil {
		return domain.Debt{}, time.Time{}, err
	}
	if current.CreatedBy != userID || current.Status != domain.DebtPending || current.InviteeID == nil || *current.InviteeID == userID {
		return domain.Debt{}, time.Time{}, fmt.Errorf("%w: напомнить можно только о своём долге, который ждёт подтверждения в Telegram", domain.ErrValidation)
	}
	now := s.now()
	if current.InviteUntil == nil || !now.Before(*current.InviteUntil) {
		return domain.Debt{}, time.Time{}, fmt.Errorf("%w: запрос устарел — отзовите его и отправьте долг заново", domain.ErrValidation)
	}
	last := current.InviteUntil.Add(-inviteTTL)
	at, found, err := repo.LastDebtReminder(ctx, id)
	if err != nil {
		return domain.Debt{}, time.Time{}, err
	}
	if found && at.After(last) {
		last = at
	}
	if next := last.Add(InviteReminderEvery); now.Before(next) {
		return s.view(ctx, current, userID), next, ErrReminderTooSoon
	}
	invitee := *current.InviteeID
	if err := s.notifier.NotifyDebt(ctx, invitee, domain.DebtEvent{Kind: domain.DebtInvited, Debt: s.view(ctx, current, invitee)}); err != nil {
		return domain.Debt{}, time.Time{}, fmt.Errorf("%w: не удалось доставить напоминание: %w", domain.ErrValidation, err)
	}
	if err := repo.AddDebtReminder(ctx, id, userID, invitee, now); err != nil {
		return domain.Debt{}, time.Time{}, err
	}
	return s.view(ctx, current, userID), now.Add(InviteReminderEvery), nil
}

func SentAt(d domain.Debt) (time.Time, bool) {
	if d.InviteUntil == nil {
		return time.Time{}, false
	}
	return d.InviteUntil.Add(-inviteTTL), true
}
