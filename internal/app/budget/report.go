package budget

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (s *Service) YearReport(ctx context.Context, userID *int64, year int) (domain.YearReport, error) {
	return s.YearReportInCurrency(ctx, userID, year, "RUB")
}

func (s *Service) YearReportInCurrency(ctx context.Context, userID *int64, year int, currency string) (domain.YearReport, error) {
	if userID != nil && *userID <= 0 {
		return domain.YearReport{}, fmt.Errorf("%w: некорректный user_id", domain.ErrValidation)
	}
	if year < 2000 || year > s.today().Year() {
		return domain.YearReport{}, fmt.Errorf("%w: год должен быть от 2000 до текущего", domain.ErrValidation)
	}
	currency, err := displayCurrency(currency)
	if err != nil {
		return domain.YearReport{}, err
	}
	from := time.Date(year, time.January, 1, 0, 0, 0, 0, s.location)
	to := time.Date(year, time.December, 31, 0, 0, 0, 0, s.location)
	filter := domain.SummaryFilter{UserID: userID, From: &from, To: &to}
	expenses, err := s.operationTotalsInCurrency(ctx, filter, false, currency)
	if err != nil {
		return domain.YearReport{}, err
	}
	incomes, err := s.operationTotalsInCurrency(ctx, filter, true, currency)
	if err != nil {
		return domain.YearReport{}, err
	}
	monthExpenses, yearExpenses := totalsByMonth(expenses, year)
	monthIncomes, yearIncomes := totalsByMonth(incomes, year)
	report := domain.YearReport{Currency: currency, Year: year, Months: make([]domain.MonthTotals, 12), Expenses: categoryTotals(yearExpenses), Incomes: categoryTotals(yearIncomes)}
	for i := range report.Months {
		month := domain.MonthTotals{
			Month:    domain.Date{Time: time.Date(year, time.Month(i+1), 1, 0, 0, 0, 0, s.location)},
			Expenses: categoryTotals(monthExpenses[i]),
			Incomes:  categoryTotals(monthIncomes[i]),
		}
		month.Expense, month.Income = sumAmounts(month.Expenses), sumAmounts(month.Incomes)
		month.Saved = month.Income - month.Expense
		report.Months[i] = month
		report.Income += month.Income
		report.Expense += month.Expense
	}
	report.Saved = report.Income - report.Expense
	return report, nil
}

func totalsByMonth(rows []domain.OperationTotal, year int) ([12]map[string]domain.Money, map[string]domain.Money) {
	var months [12]map[string]domain.Money
	total := map[string]domain.Money{}
	for _, row := range rows {
		if row.Date.Year() != year {
			continue
		}
		month := &months[row.Date.Month()-1]
		if *month == nil {
			*month = map[string]domain.Money{}
		}
		(*month)[row.Category] += row.Amount
		total[row.Category] += row.Amount
	}
	return months, total
}

func sumAmounts(list []domain.CategoryAmount) domain.Money {
	var sum domain.Money
	for _, item := range list {
		sum += item.Amount
	}
	return sum
}

func (s *Service) OperationsReport(ctx context.Context, f domain.SummaryFilter, income bool, category string) (domain.OperationsReport, error) {
	return s.OperationsReportInCurrency(ctx, f, income, category, "RUB")
}

func (s *Service) OperationsReportInCurrency(ctx context.Context, f domain.SummaryFilter, income bool, category, currency string) (domain.OperationsReport, error) {
	if err := validateSummaryFilter(f); err != nil {
		return domain.OperationsReport{}, err
	}
	if f.From == nil || f.To == nil {
		return domain.OperationsReport{}, fmt.Errorf("%w: укажите период from и to", domain.ErrValidation)
	}
	if category != "" && (income && !domain.IncomeCategory(category).Valid() && category != string(domain.DepositInterest) || !income && !domain.Category(category).Valid()) {
		return domain.OperationsReport{}, fmt.Errorf("%w: недопустимая категория", domain.ErrValidation)
	}
	currency, err := displayCurrency(currency)
	if err != nil {
		return domain.OperationsReport{}, err
	}
	rows, err := s.repo.OperationDetails(ctx, domain.OperationFilter{SummaryFilter: f}, income)
	if err != nil {
		return domain.OperationsReport{}, err
	}
	if income && s.interest != nil {
		interest, err := s.interest.DepositInterest(ctx, f.UserID, f.From, f.To)
		if err != nil {
			return domain.OperationsReport{}, err
		}
		for _, row := range interest {
			rows = append(rows, domain.OperationDetail{OperationTotal: row})
		}
	}
	values, err := s.convertOperations(ctx, rows, currency)
	if err != nil {
		return domain.OperationsReport{}, err
	}
	limits := []domain.CategoryLimit{}
	if !income {
		if limits, err = s.repo.CategoryLimits(ctx, f.UserID); err != nil {
			return domain.OperationsReport{}, err
		}
	}
	report := domain.OperationsReport{Currency: currency, Currencies: []string{"RUB"}, Step: "day", Series: []domain.DateAmount{}}
	currencies := map[string]bool{"RUB": true}
	bucket := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, s.location) }
	step := func(t time.Time) time.Time { return t.AddDate(0, 0, 1) }
	if f.To.Sub(*f.From) > 62*24*time.Hour {
		report.Step = "month"
		bucket = func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, s.location) }
		step = func(t time.Time) time.Time { return t.AddDate(0, 1, 0) }
	}
	index := map[string]int{}
	for day := bucket(*f.From); !day.After(*f.To); day = step(day) {
		index[day.Format(time.DateOnly)] = len(report.Series)
		report.Series = append(report.Series, domain.DateAmount{Date: domain.Date{Time: day}})
	}
	categories, places, names := map[string]domain.Money{}, map[string]domain.Money{}, map[string]string{}
	for i, row := range rows {
		value := values[i]
		for _, code := range []string{value.OriginalCurrency, row.AccountCurrency} {
			if ValidCurrency(code) && !currencies[code] {
				currencies[code] = true
				report.Currencies = append(report.Currencies, code)
			}
		}
		if err := addDisplayMoney(&report.Total, value.Amount); err != nil {
			return domain.OperationsReport{}, err
		}
		if value.Amount > 0 {
			categories[row.Category] += value.Amount
		}
		if category != "" && row.Category != category {
			continue
		}
		report.Amount += value.Amount
		if err := addDisplayMoney(&report.RubAmount, row.Amount); err != nil {
			return domain.OperationsReport{}, err
		}
		if i, ok := index[bucket(row.Date).Format(time.DateOnly)]; ok {
			report.Series[i].Amount += value.Amount
		}
		if category == "" {
			continue
		}
		place, _, _ := SplitRateNote(strings.TrimSpace(row.Comment))
		key := strings.ToLower(place)
		if value.Amount > 0 {
			places[key] += value.Amount
		}
		if name, ok := names[key]; !ok || place < name {
			names[key] = place
		}
	}
	report.Categories = categoryTotals(categories)
	slices.Sort(report.Currencies[1:])
	report.Places = make([]domain.PlaceAmount, 0, len(places))
	for key, amount := range places {
		report.Places = append(report.Places, domain.PlaceAmount{Place: names[key], Amount: amount})
	}
	slices.SortFunc(report.Places, func(a, b domain.PlaceAmount) int {
		return cmp.Or(cmp.Compare(b.Amount, a.Amount), cmp.Compare(a.Place, b.Place))
	})
	sums := map[string]domain.Money{}
	for _, limit := range limits {
		sums[string(limit.Category)] += limit.Amount
	}
	report.Limits = categoryTotals(sums)
	return report, nil
}

func (s *Service) SetCategoryLimit(ctx context.Context, limit domain.CategoryLimit) error {
	if limit.UserID <= 0 {
		return fmt.Errorf("%w: некорректный user_id", domain.ErrValidation)
	}
	if !limit.Category.Valid() {
		return fmt.Errorf("%w: недопустимая категория", domain.ErrValidation)
	}
	if limit.Amount < 0 {
		return fmt.Errorf("%w: лимит не может быть отрицательным", domain.ErrValidation)
	}
	if repo, ok := s.repo.(interface {
		SetCategoryLimitAndQueue(context.Context, domain.CategoryLimit, time.Time) error
	}); ok {
		return repo.SetCategoryLimitAndQueue(ctx, limit, s.limitMonth())
	}
	return s.repo.SetCategoryLimit(ctx, limit)
}

func categoryTotals(sums map[string]domain.Money) []domain.CategoryAmount {
	list := make([]domain.CategoryAmount, 0, len(sums))
	for category, amount := range sums {
		list = append(list, domain.CategoryAmount{Category: category, Amount: amount})
	}
	slices.SortFunc(list, func(a, b domain.CategoryAmount) int {
		return cmp.Or(cmp.Compare(b.Amount, a.Amount), cmp.Compare(a.Category, b.Category))
	})
	return list
}
