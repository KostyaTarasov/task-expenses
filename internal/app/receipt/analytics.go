package receipt

import (
	"context"
	"errors"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (s *Service) RecordParticipantOpen(ctx context.Context, id string, viewer int64) error {
	d, err := s.collaborationDraft(ctx, id, viewer)
	if err != nil {
		return err
	}
	if viewer == d.UserID {
		return nil
	}
	if d.Collaboration.State == domain.ReceiptStateSetup {
		return domain.ErrReceiptNotFound
	}
	return s.recordEvent(ctx, d, viewer, "participant_opened")
}

func (s *Service) RecordInvitationSent(ctx context.Context, id string, owner, participant int64) error {
	d, err := s.Get(ctx, id, owner)
	if err != nil {
		return err
	}
	if d.Collaboration == nil || d.Collaboration.State == domain.ReceiptStateSetup || memberSlot(d.Collaboration, participant) <= 0 {
		return domain.ErrReceiptNotFound
	}
	var reminderErr error
	if d.Status == domain.ReceiptStatusDraft && d.Collaboration.State == domain.ReceiptStateCollecting {
		if repo, ok := s.repo.(interface {
			RecordReceiptReminderInvitation(context.Context, domain.ReceiptReminder, time.Time) error
		}); ok {
			reminderErr = repo.RecordReceiptReminderInvitation(ctx, domain.ReceiptReminder{ReceiptID: id, OwnerID: owner, UserID: participant, Generation: collectionGeneration(d.Collaboration)}, s.now())
		}
	}
	return errors.Join(reminderErr, s.recordEvent(ctx, d, participant, "invite_sent"))
}

func (s *Service) recordEvent(ctx context.Context, d domain.ReceiptDraft, actor int64, kind string) error {
	repo, ok := s.repo.(interface {
		RecordReceiptEvent(context.Context, domain.ReceiptEvent) error
	})
	if !ok {
		return nil
	}
	return repo.RecordReceiptEvent(ctx, domain.ReceiptEvent{ReceiptID: d.ID, OwnerID: d.UserID, UserID: actor, Kind: kind, At: s.now()})
}

func (s *Service) RecordExpiredReceipts(ctx context.Context) error {
	if repo, ok := s.repo.(interface {
		RecordExpiredReceipts(context.Context, time.Time) error
	}); ok {
		return repo.RecordExpiredReceipts(ctx, s.now())
	}
	return nil
}
