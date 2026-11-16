package budget

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (s *Service) SendEntryReminders(ctx context.Context) (int, error) {
	if s.digestStore == nil || s.digestNotifier == nil {
		return 0, nil
	}
	recipients, err := s.digestStore.EntryReminderRecipients(ctx)
	if err != nil {
		return 0, fmt.Errorf("найти получателей напоминания об учёте: %w", err)
	}
	now := s.now()
	sent := 0
	var failed error
	for _, recipient := range recipients {
		zone, err := domain.LoadTimeZone(recipient.Zone)
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("загрузить пояс получателя напоминания: %w", err))
			continue
		}
		local := now.In(zone)
		if local.Hour() != 20 {
			continue
		}
		y, m, d := local.Date()
		day := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
		if !recipient.SentOn.Before(day) {
			continue
		}
		from := time.Date(y, m, d, 0, 0, 0, 0, zone)
		needed, err := s.digestStore.ClaimEntryReminder(ctx, recipient.UserID, recipient.Zone, day, from, from.AddDate(0, 0, 1))
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("проверить записи за день: %w", err))
			continue
		}
		if !needed {
			continue
		}
		sendCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		err = s.digestNotifier.NotifyEntryReminder(sendCtx, recipient.UserID)
		cancel()
		if err != nil && !errors.Is(err, domain.ErrUnreachable) {
			failed = errors.Join(failed, fmt.Errorf("отправить напоминание об учёте: %w", err))
			releaseCtx, release := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			err := s.digestStore.ReleaseEntryReminder(releaseCtx, recipient.UserID, day, recipient.SentOn)
			release()
			if err != nil {
				failed = errors.Join(failed, fmt.Errorf("вернуть напоминание об учёте в очередь: %w", err))
			}
			continue
		}
		if err == nil {
			sent++
		}
	}
	return sent, failed
}
