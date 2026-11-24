package receipt

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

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
