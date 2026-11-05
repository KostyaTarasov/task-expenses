package budget

import (
	"context"
	"fmt"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (s *Service) DailyHistory(ctx context.Context, userID *int64) (domain.BudgetHistory, error) {
	return s.DailyHistoryInCurrency(ctx, userID, "RUB")
}

func (s *Service) DailyHistoryInCurrency(ctx context.Context, userID *int64, currency string) (domain.BudgetHistory, error) {
	if userID != nil && *userID <= 0 {
		return domain.BudgetHistory{}, fmt.Errorf("%w: некорректный user_id", domain.ErrValidation)
	}
	currency, err := displayCurrency(currency)
	if err != nil {
		return domain.BudgetHistory{}, err
	}
	type day struct{ income, expense domain.Money }
	days := map[string]*day{}
	var first time.Time
	touch := func(date time.Time) *day {
		key := date.Format(domain.DateLayout)
		if days[key] == nil {
			days[key] = &day{}
		}
		if first.IsZero() || date.Before(first) {
			first = date
		}
		return days[key]
	}
	today := s.today()
	filter := domain.SummaryFilter{UserID: userID, To: &today}
	for _, income := range []bool{false, true} {
		rows, err := s.operationTotalsInCurrency(ctx, filter, income, currency)
		if err != nil {
			return domain.BudgetHistory{}, err
		}
		for _, row := range rows {
			d := touch(row.Date)
			amount := &d.expense
			if income {
				amount = &d.income
			}
			if err := addDisplayMoney(amount, row.Amount); err != nil {
				return domain.BudgetHistory{}, err
			}
		}
	}
	history := domain.BudgetHistory{Currency: currency, Points: []domain.BudgetPoint{}}
	if first.IsZero() {
		return history, nil
	}
	var totalIncome, totalExpense domain.Money
	for date := DateOnly(first, s.location); !date.After(today); date = date.AddDate(0, 0, 1) {
		point := domain.BudgetPoint{Date: domain.Date{Time: date}}
		if d := days[date.Format(domain.DateLayout)]; d != nil {
			point.Income, point.Expense = d.income, d.expense
		}
		if err := addDisplayMoney(&totalIncome, point.Income); err != nil {
			return domain.BudgetHistory{}, err
		}
		if err := addDisplayMoney(&totalExpense, point.Expense); err != nil {
			return domain.BudgetHistory{}, err
		}
		point.Saved = totalIncome - totalExpense
		history.Points = append(history.Points, point)
	}
	return history, nil
}
