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

func (s *Service) RecordInvitationDelivery(ctx context.Context, id string, owner, participant int64, delivered bool) error {
	delivery := domain.ReceiptInvitationFailed
	if delivered {
		delivery = domain.ReceiptInvitationSent
	}
	d, err := s.saveInvitationDelivery(ctx, id, owner, participant, delivery)
	if err != nil || !delivered {
		return err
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

func (s *Service) saveInvitationDelivery(ctx context.Context, id string, owner, participant int64, delivery string) (domain.ReceiptDraft, error) {
	for attempt := 0; attempt < 10; attempt++ {
		d, err := s.Get(ctx, id, owner)
		if err != nil {
			return d, err
		}
		if d.Collaboration == nil || d.Collaboration.State == domain.ReceiptStateSetup {
			return d, domain.ErrReceiptNotFound
		}
		slot := memberSlot(d.Collaboration, participant)
		if slot <= 0 {
			return d, domain.ErrReceiptNotFound
		}
		m := &d.Collaboration.Members[slot]
		if d.Status != domain.ReceiptStatusDraft || d.Collaboration.State != domain.ReceiptStateCollecting ||
			m.Notified && (m.InvitationDelivery == domain.ReceiptInvitationSent || m.InvitationDelivery == delivery) {
			return d, nil
		}
		m.Notified = true
		m.InvitationDelivery = delivery
		repo, err := s.collaborationRepo()
		if err != nil {
			return d, err
		}
		updated, err := repo.SaveCollaborationReceipt(ctx, d, d.Revision, s.now())
		if !errors.Is(err, domain.ErrReceiptStale) {
			return updated, err
		}
	}
	return domain.ReceiptDraft{}, domain.ErrReceiptStale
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
