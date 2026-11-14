package budget

import (
	"context"
	"fmt"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type InputCurrencyStore interface {
	InputCurrency(context.Context, int64, bool) (domain.InputCurrency, error)
	SetInputCurrency(context.Context, int64, domain.InputCurrency) error
}

func (s *Service) WithInputCurrency(store InputCurrencyStore) *Service {
	s.inputCurrency = store
	return s
}

func (s *Service) InputCurrency(ctx context.Context, userID int64) (domain.InputCurrency, error) {
	if userID <= 0 {
		return domain.InputCurrency{}, fmt.Errorf("%w: некорректный ID пользователя", domain.ErrValidation)
	}
	if s.inputCurrency == nil {
		return domain.InputCurrency{}, nil
	}
	setting, err := s.inputCurrency.InputCurrency(ctx, userID, false)
	if err != nil {
		return domain.InputCurrency{}, fmt.Errorf("прочитать валюту ввода: %w", err)
	}
	return setting, nil
}

func (s *Service) SetInputCurrency(ctx context.Context, userID int64, code string, initial bool) (domain.InputCurrency, error) {
	var setting domain.InputCurrency
	if userID <= 0 {
		return setting, fmt.Errorf("%w: некорректный ID пользователя", domain.ErrValidation)
	}
	if s.inputCurrency == nil {
		return setting, fmt.Errorf("%w: выбор валюты ввода недоступен", domain.ErrValidation)
	}
	code = strings.ToUpper(strings.TrimSpace(code))
	if code != "" && !ValidCurrency(code) {
		return setting, fmt.Errorf("%w: код валюты должен состоять из трёх латинских букв, например GEL", domain.ErrValidation)
	}
	if code != "" && code != "RUB" {
		if _, err := s.rate(ctx, code, s.today()); err != nil {
			return setting, err
		}
	}
	err := s.Atomic(ctx, func(tx context.Context) error {
		current, err := s.inputCurrency.InputCurrency(tx, userID, true)
		if err != nil {
			return fmt.Errorf("прочитать валюту для изменения: %w", err)
		}
		if initial && !current.Pending {
			setting = current
			return nil
		}
		setting.Code = code
		if code != "" && code != "RUB" && s.accounts != nil {
			if current.Code == code && current.AccountID != nil {
				setting.AccountID = current.AccountID
			} else if setting.AccountID, err = s.inputAccount(tx, userID, code); err != nil {
				return err
			}
		}
		if err := s.inputCurrency.SetInputCurrency(tx, userID, setting); err != nil {
			return fmt.Errorf("сохранить валюту ввода: %w", err)
		}
		return nil
	})
	return setting, err
}

func (s *Service) inputAccount(ctx context.Context, userID int64, code string) (*int64, error) {
	accounts, err := s.accounts.ListAccounts(ctx, &userID)
	if err != nil {
		return nil, fmt.Errorf("найти счёт для валюты ввода: %w", err)
	}
	name := "Кошелёк " + code
	var matches []domain.Account
	for _, item := range accounts {
		if !item.Archived && item.Currency == code {
			if strings.EqualFold(item.Name, name) {
				return &item.ID, nil
			}
			matches = append(matches, item.Account)
		}
	}
	if len(matches) == 1 {
		return &matches[0].ID, nil
	}
	for suffix := 2; ; suffix++ {
		taken := false
		for _, item := range accounts {
			taken = taken || !item.Archived && strings.EqualFold(name, item.Name)
		}
		if !taken {
			break
		}
		name = fmt.Sprintf("Кошелёк %s %d", code, suffix)
	}
	account, err := s.CreateAccount(ctx, domain.CreateAccount{UserID: userID, Name: name, Currency: code})
	if err != nil {
		return nil, fmt.Errorf("создать кошелёк для валюты ввода: %w", err)
	}
	return &account.ID, nil
}
