package budget

import (
	"context"
	"fmt"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const historyPage = 100

func (s *Service) DailyHistory(ctx context.Context, userID *int64) (domain.BudgetHistory, error) {
	if userID != nil && *userID <= 0 {
		return domain.BudgetHistory{}, fmt.Errorf("%w: некорректный user_id", domain.ErrValidation)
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
	for offset := 0; ; offset += historyPage {
		page, err := s.List(ctx, domain.ExpenseFilter{UserID: userID, Limit: historyPage, Offset: offset})
		if err != nil {
			return domain.BudgetHistory{}, err
		}
		for _, e := range page.Items {
			touch(e.SpentAt.Time).expense += e.Amount
		}
		if len(page.Items) == 0 || offset+len(page.Items) >= page.TotalCount {
			break
		}
	}
	for offset := 0; ; offset += historyPage {
		page, err := s.ListIncomes(ctx, domain.IncomeFilter{UserID: userID, Limit: historyPage, Offset: offset})
		if err != nil {
			return domain.BudgetHistory{}, err
		}
		for _, i := range page.Items {
			touch(i.ReceivedAt.Time).income += i.Amount
		}
		if len(page.Items) == 0 || offset+len(page.Items) >= page.TotalCount {
			break
		}
	}
	history := domain.BudgetHistory{Points: []domain.BudgetPoint{}}
	if first.IsZero() {
		return history, nil
	}
	var saved domain.Money
	today := s.today()
	for date := DateOnly(first, s.location); !date.After(today); date = date.AddDate(0, 0, 1) {
		point := domain.BudgetPoint{Date: domain.Date{Time: date}}
		if d := days[date.Format(domain.DateLayout)]; d != nil {
			point.Income, point.Expense = d.income, d.expense
		}
		saved += point.Income - point.Expense
		point.Saved = saved
		history.Points = append(history.Points, point)
	}
	return history, nil
}
