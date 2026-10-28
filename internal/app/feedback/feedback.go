package feedback

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const (
	MaxImages      = 3
	MaxImageBytes  = 1 << 20
	MaxTextRunes   = 4000
	MaxImagePixels = 16_000_000
	MaxPerHour     = 5
)

type Repository interface {
	FeedbackIntake(context.Context, int64) (domain.FeedbackIntake, error)
	SetFeedbackIntake(context.Context, int64, bool, int64) error
	CreateFeedback(context.Context, domain.CreateFeedback, int) (domain.Feedback, error)
	ListFeedback(context.Context, int, int, string) (domain.FeedbackList, error)
	GetFeedback(context.Context, int64) (domain.Feedback, error)
	CountNewFeedback(context.Context) (int64, error)
	SetFeedbackStatus(context.Context, int64, string) error
	FeedbackImage(context.Context, int64, int64) (domain.FeedbackImage, error)
}

type Service struct {
	repo Repository
	now  func() time.Time
}

func New(repo Repository) *Service { return &Service{repo: repo, now: time.Now} }

func (s *Service) Submit(ctx context.Context, userID int64, text string, uploads []domain.FeedbackUpload) (domain.Feedback, error) {
	return s.SubmitMessage(ctx, userID, 0, text, uploads)
}

func (s *Service) SubmitMessage(ctx context.Context, userID, messageID int64, text string, uploads []domain.FeedbackUpload) (domain.Feedback, error) {
	text = strings.TrimSpace(text)
	if userID <= 0 || messageID < 0 {
		return domain.Feedback{}, fmt.Errorf("%w: неверный пользователь или сообщение", domain.ErrValidation)
	}
	if !utf8.ValidString(text) || utf8.RuneCountInString(text) > MaxTextRunes {
		return domain.Feedback{}, fmt.Errorf("%w: текст предложения — не больше %d символов", domain.ErrValidation, MaxTextRunes)
	}
	if text == "" && len(uploads) == 0 {
		return domain.Feedback{}, fmt.Errorf("%w: напишите предложение или приложите скриншот", domain.ErrValidation)
	}
	if len(uploads) > MaxImages {
		return domain.Feedback{}, fmt.Errorf("%w: можно приложить не больше %d скриншотов", domain.ErrValidation, MaxImages)
	}
	images := make([]domain.FeedbackImage, 0, len(uploads))
	for _, upload := range uploads {
		contentType, err := ValidateImage(upload.Data)
		if err != nil {
			return domain.Feedback{}, err
		}
		images = append(images, domain.FeedbackImage{Data: upload.Data, ContentType: contentType})
	}
	return s.repo.CreateFeedback(ctx, domain.CreateFeedback{UserID: userID, MessageID: messageID, Text: text, Images: images, CreatedAt: s.now().UTC()}, MaxPerHour)
}

func (s *Service) List(ctx context.Context, limit, offset int, status string) (domain.FeedbackList, error) {
	if limit == 0 {
		limit = 25
	}
	if limit < 1 || limit > 100 || offset < 0 || (status != "" && status != "new" && status != "reviewed") {
		return domain.FeedbackList{}, fmt.Errorf("%w: неверные параметры списка предложений", domain.ErrValidation)
	}
	return s.repo.ListFeedback(ctx, limit, offset, status)
}

func (s *Service) CountNew(ctx context.Context) (int64, error) {
	return s.repo.CountNewFeedback(ctx)
}

func (s *Service) Get(ctx context.Context, id int64) (domain.Feedback, error) {
	if id <= 0 {
		return domain.Feedback{}, domain.ErrFeedbackNotFound
	}
	return s.repo.GetFeedback(ctx, id)
}

func (s *Service) SetStatus(ctx context.Context, id int64, status string) error {
	if id <= 0 || (status != "new" && status != "reviewed") {
		return fmt.Errorf("%w: неверный статус предложения", domain.ErrValidation)
	}
	return s.repo.SetFeedbackStatus(ctx, id, status)
}

func (s *Service) Image(ctx context.Context, feedbackID, imageID int64) (domain.FeedbackImage, error) {
	if feedbackID <= 0 || imageID <= 0 {
		return domain.FeedbackImage{}, domain.ErrFeedbackNotFound
	}
	return s.repo.FeedbackImage(ctx, feedbackID, imageID)
}

func ValidateImage(data []byte) (string, error) {
	if len(data) == 0 || len(data) > MaxImageBytes {
		return "", fmt.Errorf("%w: скриншот должен быть не больше 1 МБ", domain.ErrValidation)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "jpeg" && format != "png") || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > MaxImagePixels {
		return "", fmt.Errorf("%w: нужен скриншот JPEG или PNG до 16 мегапикселей", domain.ErrValidation)
	}
	if format == "png" {
		return "image/png", nil
	}
	return "image/jpeg", nil
}

func (s *Service) Intake(ctx context.Context, userID int64) (domain.FeedbackIntake, error) {
	if userID <= 0 {
		return domain.FeedbackIntake{}, fmt.Errorf("%w: неверный пользователь", domain.ErrValidation)
	}
	return s.repo.FeedbackIntake(ctx, userID)
}

func (s *Service) SetIntake(ctx context.Context, userID int64, active bool, messageID int64) error {
	if userID <= 0 || messageID < 0 {
		return fmt.Errorf("%w: неверный пользователь или сообщение", domain.ErrValidation)
	}
	return s.repo.SetFeedbackIntake(ctx, userID, active, messageID)
}
