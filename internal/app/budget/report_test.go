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
