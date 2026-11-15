package debt

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const (
	reminderHour     = 10
	overdueEveryDays = 7
)

func (s *Service) NextReminder() time.Time {
	now := s.now().In(s.location)
	next := time.Date(now.Year(), now.Month(), now.Day(), reminderHour, 0, 0, 0, s.location)
	if !next.After(now) {
		next = next.AddDate(0, 0, 1)
	}
	return next
}

func (s *Service) SendReminders(ctx context.Context) (int, error) {
	if s.notifier == nil || s.now().In(s.location).Hour() < reminderHour {
		return 0, nil
	}
	today := s.today()
	due, err := s.repo.DueDebts(ctx, today)
	if err != nil {
		return 0, err
	}
	digests := map[int64][]domain.DebtEvent{}
	for _, d := range due {
		if d.DueAt == nil || d.Status != domain.DebtConfirmed {
			continue
		}
		late := daysBetween(d.DueAt.Time, today)
		if late != 0 && late%overdueEveryDays != 1 {
			continue
		}
		kind := domain.DebtDue
		if late > 0 {
			kind = domain.DebtOverdue
		}
		for _, recipient := range []*int64{d.CreditorID, d.DebtorID} {
			if recipient != nil {
				digests[*recipient] = append(digests[*recipient], domain.DebtEvent{Kind: kind, Debt: s.view(ctx, d, *recipient)})
			}
		}
	}
	if len(digests) == 0 {
		return 0, nil
	}
	done, err := s.repo.RemindedUsers(ctx, today)
	if err != nil {
		return 0, err
	}
	for _, user := range done {
		delete(digests, user)
	}
	recipients := make([]int64, 0, len(digests))
	for user := range digests {
		recipients = append(recipients, user)
	}
	sort.Slice(recipients, func(i, j int) bool { return recipients[i] < recipients[j] })
	sent := 0
	var failed error
	for _, user := range recipients {
		enabled, err := s.repo.NotificationsEnabled(ctx, user)
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("check debt reminder preference: %w", err))
			continue
		}
		if !enabled {
			continue
		}
		err = s.notifier.NotifyReminders(ctx, user, digests[user])
		if err != nil && !errors.Is(err, domain.ErrUnreachable) {
			failed = errors.Join(failed, err)
			continue
		}
		if markErr := s.repo.MarkUserReminded(ctx, user, today); markErr != nil {
			return sent, markErr
		}
		if err == nil {
			sent++
		}
	}
	return sent, failed
}

func daysBetween(from, to time.Time) int {
	start := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.UTC)
	end := time.Date(to.Year(), to.Month(), to.Day(), 0, 0, 0, 0, time.UTC)
	return int(end.Sub(start).Hours() / 24)
}
