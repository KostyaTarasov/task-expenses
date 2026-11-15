package receipt

import (
	"context"
	"errors"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type reminderRepository interface {
	ClaimReceiptReminder(context.Context, time.Time, time.Time, time.Time) (domain.ReceiptReminder, bool, error)
}

func (s *Service) SendReminders(ctx context.Context, notify func(context.Context, domain.ReceiptCollaborationView, domain.ReceiptRecipient)) error {
	repo, ok := s.repo.(reminderRepository)
	if !ok {
		return nil
	}
	now := s.now()
	for range 100 {
		reminder, found, err := repo.ClaimReceiptReminder(ctx, now, now.Add(-24*time.Hour), now.Add(24*time.Hour))
		if err != nil || !found {
			return err
		}
		d, err := s.collaborationDraft(WithCollaborationGeneration(ctx, reminder.Generation), reminder.ReceiptID, reminder.UserID)
		if errors.Is(err, domain.ErrReceiptStale) || errors.Is(err, domain.ErrReceiptNotFound) || errors.Is(err, domain.ErrReceiptExpired) {
			continue
		}
		if err != nil {
			return err
		}
		if d.Status != domain.ReceiptStatusDraft || d.Collaboration.State != domain.ReceiptStateCollecting || d.UserID != reminder.OwnerID {
			continue
		}
		slot := memberSlot(d.Collaboration, reminder.UserID)
		if slot < 0 || slot > 0 && d.Collaboration.Members[slot].Submitted {
			continue
		}
		view, err := s.collaborationView(d, reminder.UserID)
		if err != nil {
			return err
		}
		notify(ctx, view, domain.ReceiptRecipient{UserID: reminder.UserID, Slot: slot})
	}
	return nil
}
