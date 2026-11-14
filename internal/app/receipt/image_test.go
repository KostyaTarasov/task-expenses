package receipt

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestReceiptPhotoIsHiddenFromParticipantsBeforeInvitations(t *testing.T) {
	ctx := context.Background()
	s := New(memory.New())
	d, err := s.Create(ctx, 1, itemInput())
	if err != nil {
		t.Fatal(err)
	}
	view, err := s.StartCollaboration(ctx, d.ID, 1, d.Revision, "items")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.AddCollaborationParticipant(ctx, d.ID, 1, view.Revision, 2, "Вася"); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveImage(ctx, d.ID, 1, "image/png", []byte{0x89, 'P', 'N', 'G'}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Image(ctx, d.ID, 2); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("participant saw the photo before invitations: %v", err)
	}
	if _, _, err := s.Image(ctx, d.ID, 1); err != nil {
		t.Fatalf("owner lost the photo: %v", err)
	}
}

func TestReceiptPhotoIsVisibleToOwnerAndParticipantsOnly(t *testing.T) {
	ctx := context.Background()
	s, _, view := collaborativeFixture(t, "items")
	photo := []byte{0xff, 0xd8, 0xff, 0xe0}
	if err := s.SaveImage(ctx, view.ReceiptID, 2, "image/jpeg", photo); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("participant replaced the photo: %v", err)
	}
	if err := s.SaveImage(ctx, view.ReceiptID, 1, "image/gif", photo); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("gif accepted: %v", err)
	}
	if err := s.SaveImage(ctx, view.ReceiptID, 1, "image/jpeg", photo); err != nil {
		t.Fatal(err)
	}
	for _, viewer := range []int64{1, 2} {
		mime, data, err := s.Image(ctx, view.ReceiptID, viewer)
		if err != nil || mime != "image/jpeg" || string(data) != string(photo) {
			t.Fatalf("viewer %d: %q %v %v", viewer, mime, data, err)
		}
	}
	if _, _, err := s.Image(ctx, view.ReceiptID, 99); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("stranger saw the photo: %v", err)
	}
	s.now = func() time.Time { return view.ExpiresAt }
	for _, viewer := range []int64{1, 2} {
		if _, _, err := s.Image(ctx, view.ReceiptID, viewer); !errors.Is(err, domain.ErrReceiptNotFound) {
			t.Fatalf("viewer %d reached the photo at expiry: %v", viewer, err)
		}
	}
}
