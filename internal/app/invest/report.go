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
		Returned:        map[int]domain.Money{},
		DepositInterest: map[int]domain.Money{},
	}
	for offset := 0; ; offset += reportPage {
		page, err := expenses.List(ctx, domain.ExpenseFilter{UserID: &userID, From: &start, To: &end, Limit: reportPage, Offset: offset})
		if err != nil {
			return domain.MonthReport{}, err
		}
		for _, e := range page.Items {
			if e.UserID != userID || !e.Category.Valid() {
				continue
			}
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
			if income.UserID != userID || !income.Category.Valid() {
				continue
			}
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
	budget, err := s.Budget(ctx, &userID, &start, &end, domain.Summary{})
	if err != nil {
		return err
	}
	report.Warning = budget.Warning
	for _, move := range budget.Moves {
		switch move.Kind {
		case domain.MoveStocks, domain.MoveCrypto, domain.MoveDeposit:
			report.Invested[move.Date.Day()] += move.Amount
		case domain.MoveSold, domain.MoveReturned:
			report.Returned[move.Date.Day()] += move.Amount
		case domain.MoveInterest:
			report.DepositInterest[move.Date.Day()] += move.Amount
		case domain.MoveProfit:
			add(report.Incomes, domain.AssetProfit, move.Date.Day(), move.Amount)
		case domain.MoveLoss:
			add(report.Expenses, domain.AssetLoss, move.Date.Day(), move.Amount)
		}
	}
	return nil
}
