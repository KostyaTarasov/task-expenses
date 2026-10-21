package invest

import (
	"context"
	"fmt"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const reportPage = 100

func MonthReport(ctx context.Context, expenses *budget.Service, investments *Service, userID int64, month string) (domain.MonthReport, error) {
	if userID <= 0 {
		return domain.MonthReport{}, fmt.Errorf("%w: требуется пользователь", domain.ErrValidation)
	}
	start, err := time.ParseInLocation("2006-01", month, expenses.Location())
	if err != nil || start.Year() < 2000 {
		return domain.MonthReport{}, fmt.Errorf("%w: месяц должен быть в формате YYYY-MM", domain.ErrValidation)
	}
	end := start.AddDate(0, 1, -1)
	report := domain.MonthReport{
		Month:           start,
		Days:            end.Day(),
		Expenses:        map[domain.Category]map[int]domain.Money{},
		Incomes:         map[domain.IncomeCategory]map[int]domain.Money{},
		Invested:        map[int]domain.Money{},
		DepositInterest: map[int]domain.Money{},
	}
	for offset := 0; ; offset += reportPage {
		page, err := expenses.List(ctx, domain.ExpenseFilter{UserID: &userID, From: &start, To: &end, Limit: reportPage, Offset: offset})
		if err != nil {
			return domain.MonthReport{}, err
		}
		for _, e := range page.Items {
			add(report.Expenses, e.Category, e.SpentAt.Day(), e.Amount)
		}
		if len(page.Items) == 0 || offset+len(page.Items) >= page.TotalCount {
			break
		}
	}
	for offset := 0; ; offset += reportPage {
		page, err := expenses.ListIncomes(ctx, domain.IncomeFilter{UserID: &userID, From: &start, To: &end, Limit: reportPage, Offset: offset})
		if err != nil {
			return domain.MonthReport{}, err
		}
		for _, income := range page.Items {
			add(report.Incomes, income.Category, income.ReceivedAt.Day(), income.Amount)
		}
		if len(page.Items) == 0 || offset+len(page.Items) >= page.TotalCount {
			break
		}
	}
	if investments != nil {
		if err := investments.monthFlows(ctx, userID, start, end, &report); err != nil {
			return domain.MonthReport{}, err
		}
	}
	return report, nil
}

func add[K comparable](totals map[K]map[int]domain.Money, key K, day int, amount domain.Money) {
	if totals[key] == nil {
		totals[key] = map[int]domain.Money{}
	}
	totals[key][day] += amount
}

func (s *Service) monthFlows(ctx context.Context, userID int64, start, end time.Time, report *domain.MonthReport) error {
	inMonth := func(date time.Time) bool {
		day := date.Format("2006-01-02")
		return day >= start.Format("2006-01-02") && day <= end.Format("2006-01-02")
	}
	portfolio, err := s.portfolio(ctx, &userID, false)
	if err != nil {
		return err
	}
	deposits, err := s.repo.ListDeposits(ctx, &userID)
	if err != nil {
		return err
	}
	openings, err := s.openings(ctx, &userID)
	if err != nil {
		return err
	}
	opening := openings[userID]
	for _, position := range portfolio.Positions {
		for _, lot := range position.Lots {
			if !inMonth(lot.BoughtAt.Time) || opening.Owned(lot.PreStart, lot.BoughtAt.Time) {
				continue
			}
			if cost := s.lotCostRUB(ctx, position, lot); cost != nil {
				report.Invested[lot.BoughtAt.Day()] += *cost
			} else {
				report.Warning = "Для части валютных покупок нет курса, они не учтены во вложениях"
			}
		}
	}
	today := s.today().Format("2006-01-02")
	for _, deposit := range deposits {
		owned := opening.Owned(deposit.PreStart, deposit.OpenedAt.Time)
		if inMonth(deposit.OpenedAt.Time) && !owned {
			if principal, ok := s.rubles(ctx, deposit.Principal, deposit.Currency, deposit.OpenedAt.Time); ok {
				report.Invested[deposit.OpenedAt.Day()] += principal
			}
		}
		for day := start; !day.After(end) && day.Format("2006-01-02") <= today; day = day.AddDate(0, 0, 1) {
			previous := day.AddDate(0, 0, -1)
			if previous.Format("2006-01-02") < deposit.OpenedAt.AddDate(0, 0, -1).Format("2006-01-02") {
				continue
			}
			if owned && previous.Format("2006-01-02") < opening.StartedAt.Format("2006-01-02") {
				continue
			}
			paid := deposit.StateAt(day).PaidInterest - deposit.StateAt(previous).PaidInterest
			if paid == 0 {
				continue
			}
			if rubles, ok := s.rubles(ctx, paid, deposit.Currency, day); ok {
				report.DepositInterest[day.Day()] += rubles
			}
		}
	}
	return nil
}
