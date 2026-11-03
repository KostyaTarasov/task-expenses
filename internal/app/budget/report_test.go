package budget

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestYearReportMatchesMonthlySummaryAndScope(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	day := func(year int, month time.Month, d int) time.Time {
		return time.Date(year, month, d, 0, 0, 0, 0, time.UTC)
	}
	for _, e := range []domain.CreateExpense{
		{UserID: 1, Amount: 10050, Category: domain.Food, SpentAt: day(2025, time.January, 31)},
		{UserID: 1, Amount: 20000, Category: domain.Transport, SpentAt: day(2025, time.January, 1)},
		{UserID: 1, Amount: 5000, Category: domain.Food, SpentAt: day(2025, time.March, 15)},
		{UserID: 2, Amount: 99900, Category: domain.Food, SpentAt: day(2025, time.March, 15)},
		{UserID: 1, Amount: 7000, Category: domain.Food, SpentAt: day(2024, time.December, 31)},
		{UserID: 1, Amount: 8000, Category: domain.Food, SpentAt: day(2026, time.January, 1)},
	} {
		if _, err := store.CreateExpense(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.CreateIncome(ctx, domain.CreateIncome{UserID: 1, Amount: 15000000, Category: domain.Salary, ReceivedAt: day(2025, time.March, 5)}); err != nil {
		t.Fatal(err)
	}
	s := New(store, time.UTC)
	user := int64(1)
	report, err := s.YearReport(ctx, &user, 2025)
	if err != nil {
		t.Fatal(err)
	}
	if report.Year != 2025 || report.Expense != 35050 || report.Income != 15000000 || report.Saved != 15000000-35050 || len(report.Months) != 12 {
		t.Fatalf("report = %+v", report)
	}
	if len(report.Expenses) != 2 || report.Expenses[0] != (domain.CategoryAmount{Category: string(domain.Transport), Amount: 20000}) || report.Expenses[1] != (domain.CategoryAmount{Category: string(domain.Food), Amount: 15050}) {
		t.Fatalf("year expenses = %+v", report.Expenses)
	}
	for _, month := range report.Months {
		from, to := month.Month.Time, month.Month.AddDate(0, 1, -1)
		summary, err := s.Summary(ctx, domain.SummaryFilter{UserID: &user, From: &from, To: &to})
		if err != nil {
			t.Fatal(err)
		}
		if month.Income != summary.IncomeAmount || month.Expense != summary.ExpenseAmount || month.Saved != summary.Balance {
			t.Fatalf("%s month = %+v, summary = %+v", month.Month, month, summary)
		}
	}
	if march := report.Months[2]; len(march.Expenses) != 1 || march.Expenses[0].Amount != 5000 || len(march.Incomes) != 1 {
		t.Fatalf("march = %+v", march)
	}
	family, err := s.YearReport(ctx, nil, 2025)
	if err != nil || family.Expense != 35050+99900 {
		t.Fatalf("family report = %+v, err = %v", family, err)
	}
	invalid := int64(0)
	for _, tc := range []struct {
		user *int64
		year int
	}{{nil, 1999}, {nil, s.Today().Year() + 1}, {&invalid, 2025}} {
		if _, err := s.YearReport(ctx, tc.user, tc.year); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("year %d user %v: err = %v", tc.year, tc.user, err)
		}
	}
}

func TestOperationsReportGroupsCategoriesPlacesAndDays(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	day := func(month time.Month, d int) time.Time { return time.Date(2025, month, d, 0, 0, 0, 0, time.UTC) }
	for _, e := range []domain.CreateExpense{
		{UserID: 1, Amount: 10050, Category: domain.Food, SpentAt: day(time.January, 31), Comment: "Пятёрочка"},
		{UserID: 1, Amount: 20000, Category: domain.Transport, SpentAt: day(time.February, 1), Comment: "метро"},
		{UserID: 1, Amount: 15000, Category: domain.Food, SpentAt: day(time.February, 2), Comment: " пятёрочка "},
		{UserID: 1, Amount: 7000, Category: domain.Food, SpentAt: day(time.February, 3)},
		{UserID: 2, Amount: 99900, Category: domain.Food, SpentAt: day(time.February, 1)},
	} {
		if _, err := store.CreateExpense(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.CreateIncome(ctx, domain.CreateIncome{UserID: 1, Amount: 500000, Category: domain.Salary, ReceivedAt: day(time.February, 1)}); err != nil {
		t.Fatal(err)
	}
	s := New(store, time.UTC)
	user := int64(1)
	from, to := day(time.January, 31), day(time.February, 2)
	own := domain.SummaryFilter{UserID: &user, From: &from, To: &to}
	report, err := s.OperationsReport(ctx, own, false, "")
	if err != nil {
		t.Fatal(err)
	}
	if report.Total != 45050 || report.Amount != 45050 || report.Step != "day" || len(report.Places) != 0 {
		t.Fatalf("report = %+v", report)
	}
	if len(report.Categories) != 2 || report.Categories[0] != (domain.CategoryAmount{Category: string(domain.Food), Amount: 25050}) {
		t.Fatalf("categories = %+v", report.Categories)
	}
	if len(report.Series) != 3 || report.Series[0].Amount != 10050 || report.Series[1].Amount != 20000 || report.Series[2].Amount != 15000 {
		t.Fatalf("series = %+v", report.Series)
	}
	summary, err := s.Summary(ctx, own)
	if err != nil || summary.ExpenseAmount != report.Total {
		t.Fatalf("summary = %+v, err = %v", summary, err)
	}
	food, err := s.OperationsReport(ctx, own, false, string(domain.Food))
	if err != nil {
		t.Fatal(err)
	}
	if food.Total != 45050 || food.Amount != 25050 || len(food.Places) != 1 || food.Places[0] != (domain.PlaceAmount{Place: "Пятёрочка", Amount: 25050}) || food.Series[1].Amount != 0 {
		t.Fatalf("food = %+v", food)
	}
	incomes, err := s.OperationsReport(ctx, own, true, "")
	if err != nil || incomes.Total != 500000 || len(incomes.Limits) != 0 {
		t.Fatalf("incomes = %+v, err = %v", incomes, err)
	}
	yearFrom, yearTo := day(time.January, 1), day(time.December, 31)
	year, err := s.OperationsReport(ctx, domain.SummaryFilter{From: &yearFrom, To: &yearTo}, false, "")
	if err != nil || year.Step != "month" || len(year.Series) != 12 || year.Series[1].Amount != 20000+15000+7000+99900 {
		t.Fatalf("year = %+v, err = %v", year, err)
	}
	for _, limit := range []domain.CategoryLimit{{UserID: 1, Category: domain.Food, Amount: 30000}, {UserID: 2, Category: domain.Food, Amount: 50000}} {
		if err := s.SetCategoryLimit(ctx, limit); err != nil {
			t.Fatal(err)
		}
	}
	if report, err = s.OperationsReport(ctx, own, false, ""); err != nil || len(report.Limits) != 1 || report.Limits[0].Amount != 30000 {
		t.Fatalf("own limits = %+v, err = %v", report.Limits, err)
	}
	if report, err = s.OperationsReport(ctx, domain.SummaryFilter{From: &from, To: &to}, false, ""); err != nil || len(report.Limits) != 1 || report.Limits[0].Amount != 80000 {
		t.Fatalf("family limits = %+v, err = %v", report.Limits, err)
	}
	if err := s.SetCategoryLimit(ctx, domain.CategoryLimit{UserID: 1, Category: domain.Food}); err != nil {
		t.Fatal(err)
	}
	if report, err = s.OperationsReport(ctx, own, false, ""); err != nil || len(report.Limits) != 0 {
		t.Fatalf("limits after reset = %+v, err = %v", report.Limits, err)
	}
	for _, tc := range []struct {
		filter   domain.SummaryFilter
		income   bool
		category string
	}{{domain.SummaryFilter{From: &to, To: &from}, false, ""}, {domain.SummaryFilter{From: &from}, false, ""}, {own, true, string(domain.Food)}} {
		if _, err := s.OperationsReport(ctx, tc.filter, tc.income, tc.category); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("%+v: err = %v", tc, err)
		}
	}
	for _, limit := range []domain.CategoryLimit{{UserID: 1, Category: domain.Food, Amount: -1}, {UserID: 1, Category: "нет такой", Amount: 1}, {Category: domain.Food, Amount: 1}} {
		if err := s.SetCategoryLimit(ctx, limit); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("%+v: err = %v", limit, err)
		}
	}
}
