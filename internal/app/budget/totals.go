package budget

import (
	"context"
	"fmt"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (s *Service) operationTotalsInCurrency(ctx context.Context, filter domain.SummaryFilter, income bool, currency string) ([]domain.OperationTotal, error) {
	var interest []domain.OperationTotal
	if income && s.interest != nil {
		var err error
		if interest, err = s.interest.DepositInterest(ctx, filter.UserID, filter.From, filter.To); err != nil {
			return nil, err
		}
	}
	if currency == "RUB" {
		rows, err := s.repo.OperationTotals(ctx, filter, income)
		return append(rows, interest...), err
	}
	rows, err := s.repo.OperationDetails(ctx, domain.OperationFilter{SummaryFilter: filter}, income)
	if err != nil {
		return nil, err
	}
	for _, row := range interest {
		rows = append(rows, domain.OperationDetail{OperationTotal: row})
	}
	values, err := s.convertOperations(ctx, rows, currency)
	if err != nil {
		return nil, err
	}
	totals := make([]domain.OperationTotal, len(rows))
	var total domain.Money
	for i, row := range rows {
		if err := addDisplayMoney(&total, values[i].Amount); err != nil {
			return nil, err
		}
		totals[i] = row.OperationTotal
		totals[i].Amount = values[i].Amount
	}
	return totals, nil
}

func (s *Service) BudgetTotalsInCurrency(ctx context.Context, filter domain.SummaryFilter, currency string) (domain.BudgetTotals, error) {
	if err := validateSummaryFilter(filter); err != nil {
		return domain.BudgetTotals{}, err
	}
	if filter.From == nil || filter.To == nil {
		return domain.BudgetTotals{}, fmt.Errorf("%w: укажите период from и to", domain.ErrValidation)
	}
	currency, err := displayCurrency(currency)
	if err != nil {
		return domain.BudgetTotals{}, err
	}
	totals := domain.BudgetTotals{Currency: currency}
	for _, income := range []bool{false, true} {
		rows, err := s.operationTotalsInCurrency(ctx, filter, income, currency)
		if err != nil {
			return domain.BudgetTotals{}, err
		}
		amount := &totals.ExpenseAmount
		if income {
			amount = &totals.IncomeAmount
		}
		for _, row := range rows {
			if err := addDisplayMoney(amount, row.Amount); err != nil {
				return domain.BudgetTotals{}, err
			}
		}
	}
	totals.Saved = totals.IncomeAmount - totals.ExpenseAmount
	return totals, nil
}
