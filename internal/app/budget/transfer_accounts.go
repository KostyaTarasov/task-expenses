package budget

import (
	"context"
	"fmt"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func equivalentTransferCurrency(a, b string) bool {
	return a == b || a == "USDT" && b == "USD" || a == "USD" && b == "USDT"
}

func (s *Service) ResolveTransferAccount(ctx context.Context, userID int64, name, currency string) (domain.Account, error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" && currency == "" {
		return domain.Account{}, fmt.Errorf("%w: укажи название счёта или валюту", domain.ErrValidation)
	}
	if err := s.accountsEnabled(); err != nil {
		return domain.Account{}, err
	}
	totals, err := s.accounts.ListAccounts(ctx, &userID)
	if err != nil {
		return domain.Account{}, fmt.Errorf("найти счёт для перевода: %w", err)
	}
	var matches, equivalent []domain.Account
	archived := false
	for _, item := range append(totals, domain.AccountTotals{Account: domain.MainAccount(userID)}) {
		if name != "" && !strings.EqualFold(item.Name, name) || name == "" && !equivalentTransferCurrency(item.Currency, currency) {
			continue
		}
		if item.Archived {
			archived = true
			continue
		}
		if name == "" && item.Currency != currency {
			equivalent = append(equivalent, item.Account)
		} else {
			matches = append(matches, item.Account)
		}
	}
	if len(matches) == 0 {
		matches = equivalent
	}
	switch len(matches) {
	case 0:
		if archived {
			return domain.Account{}, fmt.Errorf("%w: подходящий счёт в архиве; верни его или укажи другой", domain.ErrValidation)
		}
		return domain.Account{}, domain.ErrAccountNotFound
	case 1:
		account := matches[0]
		if currency != "" && !equivalentTransferCurrency(account.Currency, currency) {
			return domain.Account{}, fmt.Errorf("%w: счёт «%s» в %s, а в переводе указано %s", domain.ErrValidation, account.Name, account.Currency, currency)
		}
		return account, nil
	default:
		names := make([]string, 0, len(matches))
		for _, account := range matches {
			names = append(names, account.Name)
		}
		return domain.Account{}, fmt.Errorf("%w: у тебя несколько счетов в %s: %s. Укажи нужный", domain.ErrValidation, currency, strings.Join(names, ", "))
	}
}
