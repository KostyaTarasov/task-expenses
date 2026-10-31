package budget

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (s *Service) YearReport(ctx context.Context, userID *int64, year int) (domain.YearReport, error) {
	if userID != nil && *userID <= 0 {
		return domain.YearReport{}, fmt.Errorf("%w: некорректный user_id", domain.ErrValidation)
	}
	if year < 2000 || year > s.today().Year() {
		return domain.YearReport{}, fmt.Errorf("%w: год должен быть от 2000 до текущего", domain.ErrValidation)
	}
	from := time.Date(year, time.January, 1, 0, 0, 0, 0, s.location)
	to := time.Date(year, time.December, 31, 0, 0, 0, 0, s.location)
	rows, err := s.repo.CategoryTotals(ctx, domain.SummaryFilter{UserID: userID, From: &from, To: &to})
	if err != nil {
		return domain.YearReport{}, err
	}
	report := domain.YearReport{Year: year, Months: make([]domain.MonthTotals, 12)}
	for i := range report.Months {
		report.Months[i] = domain.MonthTotals{
			Month:   domain.Date{Time: time.Date(year, time.Month(i+1), 1, 0, 0, 0, 0, s.location)},
			Incomes: []domain.CategoryAmount{}, Expenses: []domain.CategoryAmount{},
		}
	}
	incomes, expenses := map[string]domain.Money{}, map[string]domain.Money{}
	for _, row := range rows {
		if row.Month.Year() != year {
			continue
		}
		month := &report.Months[row.Month.Month()-1]
		item := domain.CategoryAmount{Category: row.Category, Amount: row.Amount}
		if row.Income {
			month.Income += row.Amount
			month.Incomes = append(month.Incomes, item)
			incomes[row.Category] += row.Amount
		} else {
			month.Expense += row.Amount
			month.Expenses = append(month.Expenses, item)
			expenses[row.Category] += row.Amount
		}
	}
	for i := range report.Months {
		month := &report.Months[i]
		month.Saved = month.Income - month.Expense
		sortByAmount(month.Incomes)
		sortByAmount(month.Expenses)
		report.Income += month.Income
		report.Expense += month.Expense
	}
	report.Saved = report.Income - report.Expense
	report.Incomes, report.Expenses = categoryTotals(incomes), categoryTotals(expenses)
	return report, nil
}

func categoryTotals(sums map[string]domain.Money) []domain.CategoryAmount {
	list := make([]domain.CategoryAmount, 0, len(sums))
	for category, amount := range sums {
		list = append(list, domain.CategoryAmount{Category: category, Amount: amount})
	}
	sortByAmount(list)
	return list
}

func sortByAmount(list []domain.CategoryAmount) {
	slices.SortFunc(list, func(a, b domain.CategoryAmount) int {
		return cmp.Or(cmp.Compare(b.Amount, a.Amount), cmp.Compare(a.Category, b.Category))
	})
}
