package receipt

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const (
	MaxStatementPhotos      = 10
	MaxStatementUploadBytes = 20 << 20
)

type statementPhotoRepository interface {
	QueueStatementPhotoBatch(context.Context, domain.StatementPhotoBatch, time.Time, int) error
	ClaimStatementPhotoBatch(context.Context, time.Time) (domain.StatementPhotoBatch, error)
	FinishStatementPhotoBatch(context.Context, domain.StatementPhotoBatch, string) error
}

func (s *Service) UploadStatementPhotos(ctx context.Context, owner int64, images [][]byte) error {
	if owner <= 0 {
		return domain.ErrUnauthorized
	}
	if len(images) == 0 || len(images) > MaxStatementPhotos {
		return invalid("выбери от 1 до 10 скриншотов выписки")
	}
	photos := make([]domain.StatementPhoto, 0, len(images))
	total := 0
	for _, data := range images {
		total += len(data)
		if len(data) == 0 || len(data) > MaxImageBytes || total > MaxStatementUploadBytes {
			return invalid("размер скриншотов выписки превышает лимит")
		}
		cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || (format != "jpeg" && format != "png") || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxReceiptPhotoPixels/cfg.Height {
			return invalid("выбери скриншоты выписки в формате JPEG или PNG")
		}
		photos = append(photos, domain.StatementPhoto{MIME: "image/" + format, Image: data})
	}
	var entropy [16]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		return fmt.Errorf("создать идентификатор выписки: %w", err)
	}
	repo, ok := s.repo.(statementPhotoRepository)
	if !ok {
		return domain.ErrReceiptNotFound
	}
	batch := domain.StatementPhotoBatch{ID: hex.EncodeToString(entropy[:]), Owner: owner, Photos: photos}
	return repo.QueueStatementPhotoBatch(ctx, batch, s.now(), draftLimit)
}

func (s *Service) ClaimStatementPhotoBatch(ctx context.Context) (domain.StatementPhotoBatch, error) {
	repo, ok := s.repo.(statementPhotoRepository)
	if !ok {
		return domain.StatementPhotoBatch{}, domain.ErrReceiptNotFound
	}
	return repo.ClaimStatementPhotoBatch(ctx, s.now())
}

func (s *Service) FinishStatementPhotoBatch(ctx context.Context, batch domain.StatementPhotoBatch, outcome string) error {
	if outcome != "ready" && outcome != "partial" && outcome != "failed" {
		return invalid("неверный результат обработки выписки")
	}
	repo, ok := s.repo.(statementPhotoRepository)
	if !ok {
		return domain.ErrReceiptNotFound
	}
	return repo.FinishStatementPhotoBatch(ctx, batch, outcome)
}
