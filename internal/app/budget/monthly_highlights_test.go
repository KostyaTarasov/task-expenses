package budget

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type monthlyHighlightsRepo struct {
	fakeRepo
	t        *testing.T
	expenses []domain.OperationTotal
	incomes  []domain.OperationTotal
	err      error
}

func (r *monthlyHighlightsRepo) OperationTotals(_ context.Context, filter domain.SummaryFilter, income bool) ([]domain.OperationTotal, error) {
	r.t.Helper()
	if filter.UserID == nil || *filter.UserID != 7 || filter.From == nil || filter.From.Format(time.DateOnly) != "2025-12-01" ||
		filter.To == nil || filter.To.Format(time.DateOnly) != "2025-12-31" {
		r.t.Fatalf("unexpected monthly filter: %+v", filter)
	}
	if income {
		return r.incomes, r.err
	}
	return r.expenses, r.err
}

func TestMonthlyHighlightsUsesLastClosedMonth(t *testing.T) {
	day := func(n int) time.Time { return time.Date(2025, time.December, n, 0, 0, 0, 0, time.UTC) }
	location := time.FixedZone("Tbilisi", 4*60*60)
	for _, tc := range []struct {
		name     string
		expenses []domain.OperationTotal
		income   domain.Money
		spent    domain.Money
		category string
		amount   domain.Money
		share    int
		peakDay  int
		peak     domain.Money
	}{
		{
			name: "top category and daily total with tied days",
			expenses: []domain.OperationTotal{
				{Date: day(31), Category: "продукты", Amount: 5000_00},
				{Date: day(15), Category: "продукты", Amount: 3000_00},
				{Date: day(15), Category: "транспорт", Amount: 2000_00},
			},
			income: 20000_00, spent: 10000_00, category: "продукты", amount: 8000_00, share: 80, peakDay: 15, peak: 5000_00,
		},
		{
			name: "percentage does not overflow",
			expenses: []domain.OperationTotal{
				{Date: day(1), Category: "продукты", Amount: 6_000_000_000_000_000_000},
				{Date: day(2), Category: "транспорт", Amount: 3_000_000_000_000_000_000},
			},
			spent: 9_000_000_000_000_000_000, category: "продукты", amount: 6_000_000_000_000_000_000, share: 66,
			peakDay: 1, peak: 6_000_000_000_000_000_000,
		},
		{name: "income without expenses", income: 1000_00},
		{name: "empty period"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &monthlyHighlightsRepo{t: t, expenses: tc.expenses, incomes: []domain.OperationTotal{{Date: day(31), Amount: tc.income}}}
			s := New(repo, location)
			s.now = func() time.Time { return time.Date(2025, 12, 31, 21, 30, 0, 0, time.UTC) }
			got, err := s.MonthlyHighlights(t.Context(), 7)
			if err != nil {
				t.Fatal(err)
			}
			want := domain.MonthlyHighlights{
				Month: domain.Date{Time: DateOnly(day(1), location)}, Income: tc.income, Expense: tc.spent,
				TopCategory: domain.CategoryAmount{Category: tc.category, Amount: tc.amount}, TopShare: tc.share,
			}
			if tc.peakDay > 0 {
				want.PeakDay = domain.DateAmount{Date: domain.Date{Time: DateOnly(day(tc.peakDay), location)}, Amount: tc.peak}
			}
			if got != want {
				t.Fatalf("highlights = %+v, want %+v", got, want)
			}
		})
	}
}

func TestMonthlyHighlightsRejectsUnscopedRead(t *testing.T) {
	s := New(nil, time.UTC)
	if _, err := s.MonthlyHighlights(t.Context(), 0); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("error = %v, want validation error", err)
	}
}
