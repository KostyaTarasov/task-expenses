package budget

import (
	"context"
	"fmt"
	"math/bits"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (s *Service) MonthlyHighlights(ctx context.Context, userID int64) (domain.MonthlyHighlights, error) {
	if userID <= 0 {
		return domain.MonthlyHighlights{}, fmt.Errorf("%w: требуется user_id", domain.ErrValidation)
	}
	today := s.today()
	monthStart := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, s.location)
	from := monthStart.AddDate(0, -1, 0)
	to := monthStart.AddDate(0, 0, -1)
	filter := domain.SummaryFilter{UserID: &userID, From: &from, To: &to}
	expenses, err := s.operationTotalsInCurrency(ctx, filter, false, "RUB")
	if err != nil {
		return domain.MonthlyHighlights{}, fmt.Errorf("загрузить расходы месяца: %w", err)
	}
	incomes, err := s.operationTotalsInCurrency(ctx, filter, true, "RUB")
	if err != nil {
		return domain.MonthlyHighlights{}, fmt.Errorf("загрузить доходы месяца: %w", err)
	}
	report := domain.MonthlyHighlights{Month: domain.Date{Time: from}}
	categories := map[string]domain.Money{}
	days := make([]domain.Money, to.Day())
	for _, row := range expenses {
		if err := addDisplayMoney(&report.Expense, row.Amount); err != nil {
			return domain.MonthlyHighlights{}, err
		}
		categories[row.Category] += row.Amount
		days[row.Date.Day()-1] += row.Amount
	}
	for _, row := range incomes {
		if err := addDisplayMoney(&report.Income, row.Amount); err != nil {
			return domain.MonthlyHighlights{}, err
		}
	}
	if report.Expense == 0 {
		return report, nil
	}
	report.TopCategory = categoryTotals(categories)[0]
	high, low := bits.Mul64(uint64(report.TopCategory.Amount), 100)
	share, _ := bits.Div64(high, low, uint64(report.Expense))
	report.TopShare = int(share)
	for day, amount := range days {
		if amount > report.PeakDay.Amount {
			report.PeakDay = domain.DateAmount{Date: domain.Date{Time: from.AddDate(0, 0, day)}, Amount: amount}
		}
	}
	return report, nil
}
