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
	PaymentDetails(ctx context.Context, userIDs []int64) (map[int64][]domain.PaymentDetails, error)
	AddPaymentDetails(ctx context.Context, userID int64, details []domain.PaymentDetails) error
	DeletePaymentDetails(ctx context.Context, userID, id int64) error
	MarkPaymentPrompted(ctx context.Context, userID int64) (bool, error)
}

const (
	MaxPaymentDetails = 5
	maxBankRunes      = 40
)

var (
	accountNumberPattern = regexp.MustCompile(`\+?\d[\d \-()]*\d`)
	ibanPattern          = regexp.MustCompile(`(?i)^[a-z]{2}\d{2}[a-z0-9]{11,30}$`)
)

func ParsePaymentDetails(text string) (domain.PaymentDetails, error) {
	number, rest, err := parsePaymentNumber(text)
	if err != nil {
		return domain.PaymentDetails{}, err
	}
	bank := strings.Trim(strings.Join(strings.Fields(rest), " "), " ,.:;-–—·|/")
	if bank == "" {
		return domain.PaymentDetails{}, fmt.Errorf("%w: укажи банк", domain.ErrValidation)
	}
	if utf8.RuneCountInString(bank) > maxBankRunes {
		return domain.PaymentDetails{}, fmt.Errorf("%w: название банка длиннее %d символов", domain.ErrValidation, maxBankRunes)
	}
	return domain.PaymentDetails{Bank: bank, Number: number}, nil
}

func ParsePaymentNumber(text string) (string, error) {
	compact := strings.Trim(strings.Join(strings.Fields(text), ""), " ,.:;-–—·|/")
	if ibanPattern.MatchString(compact) {
		return strings.ToUpper(compact), nil
	}
	number, rest, err := parsePaymentNumber(text)
	if err != nil {
		return "", err
	}
	if rest != "" {
		return "", fmt.Errorf("%w: пришли только номер карты, телефон для СБП или IBAN", domain.ErrValidation)
	}
	return number, nil
}

func parsePaymentNumber(text string) (string, string, error) {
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
		return "", "", fmt.Errorf("%w: не нашёл номер: нужен телефон, карта (10–19 цифр) или IBAN", domain.ErrValidation)
	}
	return number, strings.Trim(strings.Join(strings.Fields(rest), " "), " ,.:;-–—·|/"), nil
}

func (s *Service) payments() (paymentRepository, error) {
	repo, ok := s.repo.(paymentRepository)
	if !ok {
		return nil, fmt.Errorf("%w: реквизиты пока недоступны", domain.ErrValidation)
	}
	return repo, nil
}

func (s *Service) PaymentDetails(ctx context.Context, userID int64) ([]domain.PaymentDetails, error) {
	repo, err := s.payments()
	if err != nil {
		return nil, err
	}
	details, err := repo.PaymentDetails(ctx, []int64{userID})
	if err != nil {
		return nil, err
	}
	return details[userID], nil
}

func (s *Service) AddPaymentDetails(ctx context.Context, userID int64, text string) ([]domain.PaymentDetails, error) {
	repo, err := s.payments()
	if err != nil {
		return nil, err
	}
	current, err := s.PaymentDetails(ctx, userID)
	if err != nil {
		return nil, err
	}
	numbers := map[string]bool{}
	for _, d := range current {
		numbers[d.Number] = true
	}
	var added []domain.PaymentDetails
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		details, err := ParsePaymentDetails(line)
		if err != nil {
			return nil, err
		}
		added = append(added, details)
		numbers[details.Number] = true
	}
	if len(added) == 0 {
		return nil, fmt.Errorf("%w: напиши банк и номер", domain.ErrValidation)
	}
	if len(numbers) > MaxPaymentDetails {
		return nil, fmt.Errorf("%w: можно сохранить не больше %d реквизитов, удали лишние", domain.ErrValidation, MaxPaymentDetails)
	}
	if err := repo.AddPaymentDetails(ctx, userID, added); err != nil {
		return nil, err
	}
	return s.PaymentDetails(ctx, userID)
}

func (s *Service) DeletePaymentDetails(ctx context.Context, userID, id int64) ([]domain.PaymentDetails, error) {
	repo, err := s.payments()
	if err != nil {
		return nil, err
	}
	if err := repo.DeletePaymentDetails(ctx, userID, id); err != nil {
		return nil, err
	}
	return s.PaymentDetails(ctx, userID)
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
		items[i].PayTo = details[*d.CreditorID]
	}
	return nil
}
