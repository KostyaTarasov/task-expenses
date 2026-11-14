package budget

import (
	"context"
	"fmt"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type InputCurrencyStore interface {
	InputCurrency(context.Context, int64) (string, error)
	SetInputCurrency(context.Context, int64, string) error
}

func (s *Service) WithInputCurrency(store InputCurrencyStore) *Service {
	s.inputCurrency = store
	return s
}

func (s *Service) InputCurrency(ctx context.Context, userID int64) (string, error) {
	if userID <= 0 {
		return "", fmt.Errorf("%w: некорректный ID пользователя", domain.ErrValidation)
	}
	if s.inputCurrency == nil {
		return "", nil
	}
	code, err := s.inputCurrency.InputCurrency(ctx, userID)
	if err != nil {
		return "", fmt.Errorf("прочитать валюту ввода: %w", err)
	}
	return code, nil
}

func (s *Service) SetInputCurrency(ctx context.Context, userID int64, code string) error {
	if userID <= 0 {
		return fmt.Errorf("%w: некорректный ID пользователя", domain.ErrValidation)
	}
	if s.inputCurrency == nil {
		return fmt.Errorf("%w: выбор валюты ввода недоступен", domain.ErrValidation)
	}
	code = strings.ToUpper(strings.TrimSpace(code))
	if code != "" && !ValidCurrency(code) {
		return fmt.Errorf("%w: код валюты должен состоять из трёх латинских букв, например GEL", domain.ErrValidation)
	}
	if code != "" && code != "RUB" {
		if _, err := s.rate(ctx, code, s.today()); err != nil {
			return err
		}
	}
	if err := s.inputCurrency.SetInputCurrency(ctx, userID, code); err != nil {
		return fmt.Errorf("сохранить валюту ввода: %w", err)
	}
	return nil
}
