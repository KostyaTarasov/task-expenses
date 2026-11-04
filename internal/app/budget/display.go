package budget

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"golang.org/x/sync/errgroup"
)

func displayCurrency(currency string) (string, error) {
	currency = normalizeCurrency(currency)
	if !ValidCurrency(currency) {
		return "", fmt.Errorf("%w: некорректная валюта итогов", domain.ErrValidation)
	}
	return currency, nil
}

func operationOriginal(row domain.OperationDetail) (domain.Money, string) {
	if row.Source != nil && row.Source.Amount.Valid() && ValidCurrency(row.Source.Currency) {
		return row.Source.Amount, row.Source.Currency
	}
	if amount, currency := foreignOriginal(nil, row.Comment); currency != "" {
		return amount, currency
	}
	if row.AccountAmount != nil && ValidCurrency(row.AccountCurrency) {
		return *row.AccountAmount, row.AccountCurrency
	}
	return row.Amount, "RUB"
}

func (s *Service) convertOperations(ctx context.Context, rows []domain.OperationDetail, currency string) ([]domain.OperationDisplay, error) {
	result := make([]domain.OperationDisplay, len(rows))
	group, ctx := errgroup.WithContext(ctx)
	group.SetLimit(6)
	for i, row := range rows {
		group.Go(func() error {
			original, originalCurrency := operationOriginal(row)
			value := row.Amount
			if currency != "RUB" {
				switch {
				case currency == originalCurrency:
					value = original
				case row.AccountAmount != nil && currency == row.AccountCurrency:
					value = *row.AccountAmount
				default:
					rate, err := s.rate(ctx, currency, row.Date)
					if err != nil {
						return err
					}
					if rate <= 0 {
						return fmt.Errorf("%w: некорректный курс %s", domain.ErrValidation, currency)
					}
					value = domain.ConvertBack(row.Amount, rate)
					if value == domain.Money(math.MaxInt64) {
						return fmt.Errorf("%w: сумма в %s слишком велика", domain.ErrValidation, currency)
					}
				}
			}
			result[i] = domain.OperationDisplay{Amount: value, OriginalAmount: original, OriginalCurrency: originalCurrency}
			return nil
		})
	}
	return result, group.Wait()
}

func addDisplayMoney(total *domain.Money, amount domain.Money) error {
	if amount < 0 || *total > domain.Money(math.MaxInt64)-amount {
		return fmt.Errorf("%w: сумма операций слишком велика", domain.ErrValidation)
	}
	*total += amount
	return nil
}

func (s *Service) listDisplay(ctx context.Context, filter domain.OperationFilter, income bool, currency string) (*domain.OperationListDisplay, map[int64]domain.OperationDisplay, error) {
	rows, err := s.repo.OperationDetails(ctx, filter, income)
	if err != nil {
		return nil, nil, err
	}
	values, err := s.convertOperations(ctx, rows, currency)
	if err != nil {
		return nil, nil, err
	}
	display := &domain.OperationListDisplay{Currency: currency, Days: []domain.DateAmount{}}
	byID := make(map[int64]domain.OperationDisplay, len(rows))
	days := map[string]int{}
	for i, row := range rows {
		value := values[i]
		byID[row.ID] = value
		key := row.Date.Format("2006-01-02")
		index, ok := days[key]
		if !ok {
			index = len(display.Days)
			days[key] = index
			display.Days = append(display.Days, domain.DateAmount{Date: domain.Date{Time: row.Date}})
		}
		if err := addDisplayMoney(&display.Days[index].Amount, value.Amount); err != nil {
			return nil, nil, err
		}
		if err := addDisplayMoney(&display.Total, value.Amount); err != nil {
			return nil, nil, err
		}
	}
	slices.SortFunc(display.Days, func(a, b domain.DateAmount) int { return strings.Compare(b.Date.String(), a.Date.String()) })
	return display, byID, nil
}
