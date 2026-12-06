package receipt

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const maxReceiptPhotoPixels = 16 << 20

type photoRepository interface {
	OfferReceiptPhoto(context.Context, domain.ReceiptPhotoRequest, time.Time) error
	RequestReceiptPhoto(context.Context, string, int64, time.Time) (string, error)
	DismissReceiptPhoto(context.Context, string, int64) (bool, error)
	ClaimReceiptPhoto(context.Context, time.Time) (domain.ReceiptPhotoRequest, error)
	FinishReceiptPhoto(context.Context, domain.ReceiptPhotoRequest, string) error
}

func (s *Service) OfferPhoto(ctx context.Context, id string, owner int64, fileID, mime string) error {
	r, ok := s.repo.(photoRepository)
	if !ok || !ValidID(id) || owner <= 0 || fileID == "" || len(fileID) > 1024 || (mime != "image/jpeg" && mime != "image/png") {
		return domain.ErrReceiptNotFound
	}
	return r.OfferReceiptPhoto(ctx, domain.ReceiptPhotoRequest{ID: id, Owner: owner, FileID: fileID, MIME: mime}, s.now().Add(10*time.Minute))
}

func (s *Service) UploadPhoto(ctx context.Context, id string, owner int64, data []byte) error {
	return s.uploadPhoto(ctx, id, owner, data, "", nil)
}

func (s *Service) UploadIntentPhoto(ctx context.Context, owner int64, data []byte, intent string, accountID *int64) (string, error) {
	if intent != "statement" && intent != "investments" {
		return "", invalid("неизвестное действие с фото")
	}
	var entropy [16]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		return "", fmt.Errorf("создать идентификатор фото: %w", err)
	}
	id := hex.EncodeToString(entropy[:])
	return id, s.uploadPhoto(ctx, id, owner, data, intent, accountID)
}

func (s *Service) uploadPhoto(ctx context.Context, id string, owner int64, data []byte, intent string, accountID *int64) error {
	if owner <= 0 {
		return domain.ErrUnauthorized
	}
	if !ValidID(id) {
		return invalid("неверный идентификатор фото")
	}
	if len(data) == 0 || len(data) > MaxImageBytes {
		return invalid("выбери фото чека до 2 МБ")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "jpeg" && format != "png") || cfg.Width <= 0 || cfg.Height <= 0 ||
		cfg.Width > maxReceiptPhotoPixels/cfg.Height {
		return invalid("выбери фото чека в формате JPEG или PNG")
	}
	r, ok := s.repo.(interface {
		QueueReceiptUpload(context.Context, domain.ReceiptPhotoRequest, time.Time, int) error
	})
	if !ok {
		return domain.ErrReceiptNotFound
	}
	return r.QueueReceiptUpload(ctx, domain.ReceiptPhotoRequest{ID: id, Owner: owner, MIME: "image/" + format, Image: data, Intent: intent, AccountID: accountID}, s.now(), draftLimit)
}

func (s *Service) RequestPhoto(ctx context.Context, id string, owner int64) (string, error) {
	r, ok := s.repo.(photoRepository)
	if !ok || !ValidID(id) || owner <= 0 {
		return "", domain.ErrReceiptNotFound
	}
	outcome, err := r.RequestReceiptPhoto(ctx, id, owner, s.now())
	if !errors.Is(err, domain.ErrReceiptNotFound) {
		return outcome, err
	}
	if _, err := s.Get(ctx, id, owner); err != nil {
		return "", err
	}
	return "ready", nil
}

func (s *Service) FinishIntentPhoto(ctx context.Context, job domain.ReceiptPhotoRequest, outcome string) error {
	r, ok := s.repo.(photoRepository)
	if !ok {
		return domain.ErrReceiptNotFound
	}
	return r.FinishReceiptPhoto(ctx, job, outcome)
}

func (s *Service) DismissPhoto(ctx context.Context, id string, owner int64) (bool, error) {
	if r, ok := s.repo.(photoRepository); ok {
		return r.DismissReceiptPhoto(ctx, id, owner)
	}
	return true, nil
}

func (s *Service) ClaimPhoto(ctx context.Context) (domain.ReceiptPhotoRequest, error) {
	if r, ok := s.repo.(photoRepository); ok {
		return r.ClaimReceiptPhoto(ctx, s.now())
	}
	return domain.ReceiptPhotoRequest{}, domain.ErrReceiptNotFound
}

func (s *Service) SavePhotoResult(ctx context.Context, id string, owner int64, result, editToken, currency string) error {
	repo, ok := s.repo.(interface {
		SaveReceiptPhotoResult(context.Context, string, int64, string, string, string) error
	})
	if !ok {
		return domain.ErrReceiptNotFound
	}
	return repo.SaveReceiptPhotoResult(ctx, id, owner, result, editToken, currency)
}

func (s *Service) PhotoResult(ctx context.Context, id string, owner int64) (domain.PhotoUploadResult, error) {
	repo, ok := s.repo.(interface {
		ReceiptPhotoResult(context.Context, string, int64) (domain.PhotoUploadResult, error)
	})
	if !ok || !ValidID(id) || owner <= 0 {
		return domain.PhotoUploadResult{}, domain.ErrReceiptNotFound
	}
	return repo.ReceiptPhotoResult(ctx, id, owner)
}

func (s *Service) FinishPhoto(ctx context.Context, job domain.ReceiptPhotoRequest, in domain.ReceiptInput, mime string, image []byte, manual bool) error {
	r, ok := s.repo.(photoRepository)
	if !ok {
		return domain.ErrReceiptNotFound
	}
	outcome := "ready"
	if manual {
		outcome = "manual"
	}
	if _, err := s.Get(ctx, job.ID, job.Owner); errors.Is(err, domain.ErrReceiptNotFound) {
		_, err = s.create(ctx, job.ID, job.Owner, in)
		if errors.Is(err, domain.ErrValidation) {
			outcome = "manual"
			_, err = s.create(ctx, job.ID, job.Owner, domain.ReceiptInput{Currency: "RUB", Participants: []string{"Я"}, NeedsReview: true})
		}
		if errors.Is(err, domain.ErrReceiptLimit) {
			return r.FinishReceiptPhoto(ctx, job, "failed")
		}
		if err != nil {
			return fmt.Errorf("сохранить черновик с фото: %w", err)
		}
	} else if err != nil {
		return err
	}
	if len(image) > 0 {
		if err := s.SaveImage(ctx, job.ID, job.Owner, mime, image); err != nil && !errors.Is(err, domain.ErrValidation) {
			return fmt.Errorf("сохранить фото черновика: %w", err)
		}
	}
	return r.FinishReceiptPhoto(ctx, job, outcome)
}

func (s *Service) FinishInvestmentPhoto(ctx context.Context, job domain.ReceiptPhotoRequest, outcome, summary string, draft *domain.InvestmentPhotoDraft) error {
	repo, ok := s.repo.(interface {
		FinishInvestmentPhoto(context.Context, domain.ReceiptPhotoRequest, string, string, *domain.InvestmentPhotoDraft) error
	})
	if !ok || !ValidID(job.ID) || job.Owner <= 0 || job.Intent != "investments" {
		return domain.ErrReceiptNotFound
	}
	return repo.FinishInvestmentPhoto(ctx, job, outcome, summary, draft)
}
