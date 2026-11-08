package debt

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type paymentRepository interface {
	PaymentDetails(ctx context.Context, userIDs []int64) (map[int64]domain.PaymentDetails, error)
	SetPaymentDetails(ctx context.Context, userID int64, details domain.PaymentDetails) error
	MarkPaymentPrompted(ctx context.Context, userID int64) (bool, error)
}

const maxBankRunes = 40

var (
	accountNumberPattern = regexp.MustCompile(`\+?\d[\d \-()]*\d`)
	ibanPattern          = regexp.MustCompile(`(?i)^[a-z]{2}\d{2}[a-z0-9]{11,30}$`)
)

func ParsePaymentDetails(text string) (domain.PaymentDetails, error) {
	text = strings.Join(strings.Fields(text), " ")
	number, rest := "", text
	for _, word := range strings.Fields(text) {
		if ibanPattern.MatchString(word) {
			number, rest = strings.ToUpper(word), strings.Replace(text, word, " ", 1)
			break
		}
	}
	if number == "" {
		for _, match := range accountNumberPattern.FindAllString(text, -1) {
			digits := strings.Map(func(r rune) rune {
				if unicode.IsDigit(r) {
					return r
				}
				return -1
			}, match)
			if len(digits) < 10 || len(digits) > 19 {
				continue
			}
			number, rest = digits, strings.Replace(text, match, " ", 1)
			if strings.HasPrefix(match, "+") {
				number = "+" + digits
			}
			break
		}
	}
	if number == "" {
		return domain.PaymentDetails{}, fmt.Errorf("%w: не нашёл номер: нужен телефон, карта (10–19 цифр) или IBAN", domain.ErrValidation)
	}
	bank := strings.Trim(strings.Join(strings.Fields(rest), " "), " ,.:;-–—·|/")
	if bank == "" {
		return domain.PaymentDetails{}, fmt.Errorf("%w: укажите и банк, например «Т-Банк +7 900 123-45-67»", domain.ErrValidation)
	}
	if utf8.RuneCountInString(bank) > maxBankRunes {
		return domain.PaymentDetails{}, fmt.Errorf("%w: название банка длиннее %d символов", domain.ErrValidation, maxBankRunes)
	}
	return domain.PaymentDetails{Bank: bank, Number: number}, nil
}

func (s *Service) payments() (paymentRepository, error) {
	repo, ok := s.repo.(paymentRepository)
	if !ok {
		return nil, fmt.Errorf("%w: реквизиты пока недоступны", domain.ErrValidation)
	}
	return repo, nil
}

func (s *Service) PaymentDetails(ctx context.Context, userID int64) (domain.PaymentDetails, error) {
	repo, err := s.payments()
	if err != nil {
		return domain.PaymentDetails{}, err
	}
	details, err := repo.PaymentDetails(ctx, []int64{userID})
	if err != nil {
		return domain.PaymentDetails{}, err
	}
	return details[userID], nil
}

func (s *Service) SetPaymentDetails(ctx context.Context, userID int64, text string) (domain.PaymentDetails, error) {
	repo, err := s.payments()
	if err != nil {
		return domain.PaymentDetails{}, err
	}
	details, err := ParsePaymentDetails(text)
	if err != nil {
		return domain.PaymentDetails{}, err
	}
	return details, repo.SetPaymentDetails(ctx, userID, details)
}

func (s *Service) ClearPaymentDetails(ctx context.Context, userID int64) error {
	repo, err := s.payments()
	if err != nil {
		return err
	}
	return repo.SetPaymentDetails(ctx, userID, domain.PaymentDetails{})
}

func (s *Service) ShouldAskPaymentDetails(ctx context.Context, userID int64) (bool, error) {
	repo, ok := s.repo.(paymentRepository)
	if !ok {
		return false, nil
	}
	return repo.MarkPaymentPrompted(ctx, userID)
}

func (s *Service) withPayTo(ctx context.Context, userID int64, items []domain.Debt) error {
	repo, ok := s.repo.(paymentRepository)
	if !ok {
		return nil
	}
	var creditors []int64
	for _, d := range items {
		if d.Debtor(userID) && d.CreditorID != nil && d.Remaining > 0 {
			creditors = append(creditors, *d.CreditorID)
		}
	}
	if len(creditors) == 0 {
		return nil
	}
	details, err := repo.PaymentDetails(ctx, creditors)
	if err != nil {
		return err
	}
	for i, d := range items {
		if !d.Debtor(userID) || d.CreditorID == nil || d.Remaining <= 0 {
			continue
		}
		if found, ok := details[*d.CreditorID]; ok && found.Number != "" {
			items[i].PayTo = &found
		}
	}
	return nil
}
