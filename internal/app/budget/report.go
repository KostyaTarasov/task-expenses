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
		return domain.OperationsReport{}, fmt.Errorf("%w: укажи период from и to", domain.ErrValidation)
	}
	if category != "" && (income && !domain.IncomeCategory(category).Valid() && category != string(domain.AssetProfit) || !income && !domain.Category(category).Valid() && category != string(domain.AssetLoss)) {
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
	investments, err := s.investmentRows(ctx, f, income)
	if err != nil {
		return domain.OperationsReport{}, err
	}
	for _, row := range investments {
		rows = append(rows, domain.OperationDetail{OperationTotal: row})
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
	for _, limit := range limits {
		code := normalizeCurrency(limit.Currency)
		if ValidCurrency(code) && !currencies[code] {
			currencies[code] = true
			report.Currencies = append(report.Currencies, code)
		}
	}
	slices.Sort(report.Currencies[1:])
	report.Places = make([]domain.PlaceAmount, 0, len(places))
	for key, amount := range places {
		report.Places = append(report.Places, domain.PlaceAmount{Place: names[key], Amount: amount})
	}
	slices.SortFunc(report.Places, func(a, b domain.PlaceAmount) int {
		return cmp.Or(cmp.Compare(b.Amount, a.Amount), cmp.Compare(a.Place, b.Place))
	})
	if report.Limits, err = s.reportLimits(ctx, limits, rows, values, currency); err != nil {
		return domain.OperationsReport{}, err
	}
	return report, nil
}

func (s *Service) reportLimits(ctx context.Context, limits []domain.CategoryLimit, rows []domain.OperationDetail, values []domain.OperationDisplay, display string) ([]domain.ReportLimit, error) {
	spent := map[string]map[string]domain.Money{}
	total := func(code string) (map[string]domain.Money, error) {
		if totals, ok := spent[code]; ok {
			return totals, nil
		}
		amounts := make([]domain.Money, len(rows))
		switch code {
		case "RUB":
			for i, row := range rows {
				amounts[i] = row.Amount
			}
		case display:
			for i, value := range values {
				amounts[i] = value.Amount
			}
		default:
			converted, err := s.convertOperations(ctx, rows, code)
			if err != nil {
				return nil, err
			}
			for i, value := range converted {
				amounts[i] = value.Amount
			}
		}
		totals := map[string]domain.Money{}
		for i, row := range rows {
			if amounts[i] > 0 {
				sum := totals[row.Category]
				if err := addDisplayMoney(&sum, amounts[i]); err != nil {
					return nil, err
				}
				totals[row.Category] = sum
			}
		}
		spent[code] = totals
		return totals, nil
	}
	result := make([]domain.ReportLimit, 0, len(limits))
	index := map[[2]string]int{}
	for _, limit := range limits {
		currency, category := normalizeCurrency(limit.Currency), string(limit.Category)
		if i, ok := index[[2]string{category, currency}]; ok {
			result[i].Amount += limit.Amount
			continue
		}
		inCurrency, err := total(currency)
		if err != nil {
			return nil, err
		}
		inRUB, err := total("RUB")
		if err != nil {
			return nil, err
		}
		index[[2]string{category, currency}] = len(result)
		result = append(result, domain.ReportLimit{Category: category, Amount: limit.Amount, Currency: currency, Spent: inCurrency[category], SpentRUB: inRUB[category]})
	}
	slices.SortFunc(result, func(a, b domain.ReportLimit) int {
		return cmp.Or(cmp.Compare(b.Amount, a.Amount), cmp.Compare(a.Category, b.Category))
	})
	return result, nil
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
	limit.Currency = strings.ToUpper(strings.TrimSpace(limit.Currency))
	if limit.Amount > 0 {
		if limit.Currency == "" {
			currency, err := s.defaultLimitCurrency(ctx, limit)
			if err != nil {
				return err
			}
			limit.Currency = currency
		}
		if !ValidCurrency(limit.Currency) {
			return fmt.Errorf("%w: код валюты лимита должен состоять из трёх латинских букв", domain.ErrValidation)
		}
		if limit.Currency != "RUB" {
			if _, err := s.rate(ctx, limit.Currency, s.today()); err != nil {
				return err
			}
		}
	}
	if repo, ok := s.repo.(interface {
		SetCategoryLimitAndQueue(context.Context, domain.CategoryLimit, time.Time) error
	}); ok {
		return repo.SetCategoryLimitAndQueue(ctx, limit, s.limitMonth())
	}
	return s.repo.SetCategoryLimit(ctx, limit)
}

func (s *Service) defaultLimitCurrency(ctx context.Context, limit domain.CategoryLimit) (string, error) {
	limits, err := s.repo.CategoryLimits(ctx, &limit.UserID)
	if err != nil {
		return "", err
	}
	for _, item := range limits {
		if item.UserID == limit.UserID && item.Category == limit.Category {
			return normalizeCurrency(item.Currency), nil
		}
	}
	setting, err := s.InputCurrency(ctx, limit.UserID)
	if err != nil {
		return "", err
	}
	return normalizeCurrency(setting.Code), nil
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
