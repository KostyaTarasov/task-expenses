package receipt

import (
	"context"
	"errors"
	"testing"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type analyticsRepo struct {
	*memory.Repository
	events []domain.ReceiptEvent
	fail   error
}

func (r *analyticsRepo) RecordReceiptEvent(_ context.Context, event domain.ReceiptEvent) error {
	if r.fail != nil {
		return r.fail
	}
	r.events = append(r.events, event)
	return nil
}

func TestReceiptAnalyticsChecksActorsAndDoesNotCountServiceReads(t *testing.T) {
	ctx := context.Background()
	repo := &analyticsRepo{Repository: memory.New()}
	s := New(repo)
	draft, err := s.Create(ctx, 1, itemInput())
	if err != nil {
		t.Fatal(err)
	}
	view, err := s.StartCollaboration(ctx, draft.ID, 1, draft.Revision, "items")
	if err != nil {
		t.Fatal(err)
	}
	view, err = s.AddCollaborationParticipant(ctx, draft.ID, 1, view.Revision, 2, "Друг")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RecordParticipantOpen(ctx, draft.ID, 2); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("opened unpublished receipt: %v", err)
	}
	if _, err := s.PublishCollaboration(ctx, draft.ID, 1, view.Revision); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Collaboration(ctx, draft.ID, 2); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordParticipantOpen(ctx, draft.ID, 1); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordParticipantOpen(ctx, draft.ID, 3); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("stranger open: %v", err)
	}
	for _, pair := range [][2]int64{{2, 2}, {1, 1}, {1, 3}} {
		if err := s.RecordInvitationDelivery(ctx, draft.ID, pair[0], pair[1], true); !errors.Is(err, domain.ErrReceiptNotFound) {
			t.Fatalf("forged invitation %v: %v", pair, err)
		}
	}
	if len(repo.events) != 0 {
		t.Fatalf("service reads or rejected actions counted: %+v", repo.events)
	}
	if err := s.RecordInvitationDelivery(ctx, draft.ID, 1, 2, true); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordInvitationDelivery(ctx, draft.ID, 1, 2, false); err != nil {
		t.Fatal(err)
	}
	if delivered, err := s.Collaboration(ctx, draft.ID, 1); err != nil || delivered.Participants[1].InvitationDelivery != domain.ReceiptInvitationSent {
		t.Fatalf("неудачное напоминание не отменяет доставку: %+v, %v", delivered, err)
	}
	if err := s.RecordParticipantOpen(ctx, draft.ID, 2); err != nil {
		t.Fatal(err)
	}
	if len(repo.events) != 2 || repo.events[0].Kind != "invite_sent" || repo.events[1].Kind != "participant_opened" {
		t.Fatalf("events = %+v", repo.events)
	}
	for _, event := range repo.events {
		if event.OwnerID != 1 || event.UserID != 2 || event.ReceiptID != draft.ID || event.At.IsZero() {
			t.Fatalf("event = %+v", event)
		}
	}
	repo.fail = errors.New("analytics unavailable")
	if err := s.RecordParticipantOpen(ctx, draft.ID, 2); !errors.Is(err, repo.fail) {
		t.Fatalf("lost storage error: %v", err)
	}
}
