package receipt

import (
	"context"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const MaxImageBytes = 2 << 20
const imageRetention = 30 * 24 * time.Hour

type imageRepository interface {
	SaveReceiptImage(ctx context.Context, id string, owner int64, mime string, data []byte, now time.Time) error
	ReceiptImage(ctx context.Context, id string, viewer int64, now, cutoff time.Time) (string, []byte, error)
	PurgeReceiptImages(ctx context.Context, cutoff time.Time) error
}

func (s *Service) SaveImage(ctx context.Context, id string, owner int64, mime string, data []byte) error {
	r, ok := s.repo.(imageRepository)
	if !ok || !ValidID(id) || owner <= 0 {
		return domain.ErrReceiptNotFound
	}
	if mime != "image/jpeg" && mime != "image/png" || len(data) == 0 || len(data) > MaxImageBytes {
		return invalid("фото чека должно быть JPEG или PNG до 2 МБ")
	}
	return r.SaveReceiptImage(ctx, id, owner, mime, data, s.now())
}

func (s *Service) Image(ctx context.Context, id string, viewer int64) (string, []byte, error) {
	r, ok := s.repo.(imageRepository)
	if !ok || !ValidID(id) || viewer <= 0 {
		return "", nil, domain.ErrReceiptNotFound
	}
	now := s.now()
	return r.ReceiptImage(ctx, id, viewer, now, now.Add(-imageRetention))
}

func (s *Service) PurgeExpiredImages(ctx context.Context) error {
	r, ok := s.repo.(imageRepository)
	if !ok {
		return nil
	}
	return r.PurgeReceiptImages(ctx, s.now().Add(-imageRetention))
}
