package gift

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type Repository interface {
	CreateGift(ctx context.Context, ownerID int64, messageID int, gift domain.GiftCollection) error
	GiftForOwner(ctx context.Context, ownerID int64, token string) (domain.GiftOwner, error)
	GiftForGuest(ctx context.Context, userID int64, token string) (domain.GiftGuest, error)
	ClaimGiftContribution(ctx context.Context, userID int64, token string, messageID int, amount domain.Money) (domain.GiftNotice, error)
	CancelGiftContribution(ctx context.Context, userID int64, token string, contributionID int64) error
	ConfirmGiftContribution(ctx context.Context, ownerID int64, token string, contributionID int64) (domain.GiftNotice, error)
	CloseGift(ctx context.Context, ownerID int64, token string) error
}

type Service struct{ repo Repository }

func New(repo Repository) *Service { return &Service{repo: repo} }

const maxAmount domain.Money = 1_000_000_000_00

func ValidToken(token string) bool {
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(token)
	return err == nil && len(decoded) == 16 && len(token) == 22
}

func (s *Service) Create(ctx context.Context, ownerID int64, messageID int, title, currency string) (domain.GiftCollection, error) {
	title = strings.Join(strings.Fields(title), " ")
	if ownerID <= 0 || messageID <= 0 || title == "" || !utf8.ValidString(title) || utf8.RuneCountInString(title) > 80 || strings.ContainsFunc(title, unicode.IsControl) {
		return domain.GiftCollection{}, domain.ErrValidation
	}
	if currency == "" {
		currency = "RUB"
	}
	if len(currency) != 3 || strings.Trim(currency, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" {
		return domain.GiftCollection{}, domain.ErrValidation
	}
	var secret [16]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return domain.GiftCollection{}, fmt.Errorf("создать приглашение на сбор: %w", err)
	}
	gift := domain.GiftCollection{Token: base64.RawURLEncoding.EncodeToString(secret[:]), Title: title, Currency: currency}
	if err := s.repo.CreateGift(ctx, ownerID, messageID, gift); err != nil {
		return domain.GiftCollection{}, fmt.Errorf("создать сбор: %w", err)
	}
	return gift, nil
}

func (s *Service) Owner(ctx context.Context, ownerID int64, token string) (domain.GiftOwner, error) {
	if ownerID <= 0 || token != "" && !ValidToken(token) {
		return domain.GiftOwner{}, domain.ErrGiftNotFound
	}
	gift, err := s.repo.GiftForOwner(ctx, ownerID, token)
	if err != nil {
		return domain.GiftOwner{}, fmt.Errorf("открыть сбор организатора: %w", err)
	}
	return gift, nil
}

func (s *Service) Guest(ctx context.Context, userID int64, token string) (domain.GiftGuest, error) {
	if userID <= 0 || !ValidToken(token) {
		return domain.GiftGuest{}, domain.ErrGiftNotFound
	}
	gift, err := s.repo.GiftForGuest(ctx, userID, token)
	if err != nil {
		return domain.GiftGuest{}, fmt.Errorf("открыть приглашение на сбор: %w", err)
	}
	return gift, nil
}

func ParseAmount(input string) (domain.Money, error) {
	if strings.ContainsFunc(input, func(r rune) bool {
		return !unicode.IsSpace(r) && (r < '0' || r > '9') && r != ',' && r != '.'
	}) || strings.Count(input, ",")+strings.Count(input, ".") > 1 {
		return 0, domain.ErrValidation
	}
	amount, err := domain.ParseMoney(input)
	if err != nil || amount > maxAmount {
		return 0, domain.ErrValidation
	}
	return amount, nil
}

func (s *Service) Claim(ctx context.Context, userID int64, token string, messageID int, amount domain.Money) (domain.GiftNotice, error) {
	if userID <= 0 || messageID <= 0 || !ValidToken(token) || !amount.Valid() || amount > maxAmount {
		return domain.GiftNotice{}, domain.ErrValidation
	}
	notice, err := s.repo.ClaimGiftContribution(ctx, userID, token, messageID, amount)
	if err != nil {
		return domain.GiftNotice{}, fmt.Errorf("сохранить отметку о переводе: %w", err)
	}
	return notice, nil
}

func (s *Service) Cancel(ctx context.Context, userID int64, token string, contributionID int64) error {
	if userID <= 0 || !ValidToken(token) || contributionID <= 0 {
		return domain.ErrGiftNotFound
	}
	if err := s.repo.CancelGiftContribution(ctx, userID, token, contributionID); err != nil {
		return fmt.Errorf("снять отметку о передаче взноса: %w", err)
	}
	return nil
}

func (s *Service) Confirm(ctx context.Context, ownerID int64, token string, contributionID int64) (domain.GiftNotice, error) {
	if ownerID <= 0 || !ValidToken(token) || contributionID <= 0 {
		return domain.GiftNotice{}, domain.ErrGiftNotFound
	}
	notice, err := s.repo.ConfirmGiftContribution(ctx, ownerID, token, contributionID)
	if err != nil {
		return domain.GiftNotice{}, fmt.Errorf("подтвердить поступление взноса: %w", err)
	}
	return notice, nil
}

func (s *Service) Close(ctx context.Context, ownerID int64, token string) error {
	if ownerID <= 0 || !ValidToken(token) {
		return domain.ErrGiftNotFound
	}
	if err := s.repo.CloseGift(ctx, ownerID, token); err != nil {
		return fmt.Errorf("закрыть приём взносов: %w", err)
	}
	return nil
}
