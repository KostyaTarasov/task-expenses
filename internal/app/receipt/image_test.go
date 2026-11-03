package receipt

import (
	"context"
	"errors"
	"testing"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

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
}
