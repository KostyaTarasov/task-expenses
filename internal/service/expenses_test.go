package service

import (
	"context"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"testing"
	"time"
)

type fakeRepo struct{ created domain.CreateExpense }

func (f *fakeRepo) UpsertUser(context.Context, int64, string) error { return nil }
func (f *fakeRepo) CreateExpense(_ context.Context, e domain.CreateExpense) (domain.Expense, error) {
	f.created = e
	return domain.Expense{}, nil
}
func (f *fakeRepo) GetExpense(context.Context, int64, *int64) (domain.Expense, error) {
	return domain.Expense{}, nil
}
func (f *fakeRepo) ListExpenses(context.Context, domain.ExpenseFilter) (domain.ExpenseList, error) {
	return domain.ExpenseList{}, nil
}
func (f *fakeRepo) UpdateExpense(context.Context, int64, *int64, domain.UpdateExpense) (domain.Expense, error) {
	return domain.Expense{}, nil
}
func (f *fakeRepo) DeleteExpense(context.Context, int64, *int64) (domain.Expense, error) {
	return domain.Expense{}, nil
}
func (f *fakeRepo) CreateIncome(context.Context, domain.CreateIncome) (domain.Income, error) {
	return domain.Income{}, domain.ErrValidation
}
func (f *fakeRepo) GetIncome(context.Context, int64, *int64) (domain.Income, error) {
	return domain.Income{}, domain.ErrIncomeNotFound
}
func (f *fakeRepo) ListIncomes(context.Context, domain.IncomeFilter) (domain.IncomeList, error) {
	return domain.IncomeList{Items: []domain.Income{}}, nil
}
func (f *fakeRepo) UpdateIncome(context.Context, int64, *int64, domain.UpdateIncome) (domain.Income, error) {
	return domain.Income{}, domain.ErrIncomeNotFound
}
func (f *fakeRepo) DeleteIncome(context.Context, int64, *int64) (domain.Income, error) {
	return domain.Income{}, domain.ErrIncomeNotFound
}
func (f *fakeRepo) Summary(context.Context, domain.SummaryFilter) (domain.Summary, error) {
	return domain.Summary{}, nil
}
func (f *fakeRepo) ListUsers(context.Context) ([]domain.User, error) { return nil, nil }
func TestCreateDefaultsDate(t *testing.T) {
	r := &fakeRepo{}
	s := New(r, time.UTC)
	s.now = func() time.Time { return time.Date(2026, 1, 2, 17, 0, 0, 0, time.UTC) }
	_, err := s.Create(context.Background(), domain.CreateExpense{UserID: 1, Amount: 100, Category: domain.Food})
	if err != nil || !r.created.SpentAt.Equal(time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("%v %v", r.created.SpentAt, err)
	}
}

func TestParseDatePreservesCalendarDateInLocation(t *testing.T) {
	location, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}

	expenses := New(&fakeRepo{}, location)
	got, err := expenses.ParseDate("2026-01-02")
	if err != nil {
		t.Fatal(err)
	}
	if got.Format("2006-01-02") != "2026-01-02" {
		t.Fatalf("parsed date = %s, want 2026-01-02", got.Format("2006-01-02"))
	}
	if got.Location() != location {
		t.Fatalf("parsed location = %v, want %v", got.Location(), location)
	}
}

func TestParseDateRejectsInvalidDates(t *testing.T) {
	expenses := New(&fakeRepo{}, time.UTC)
	for _, value := range []string{"2026-02-30", "2026-1-02", "1999-12-31"} {
		if _, err := expenses.ParseDate(value); err == nil {
			t.Errorf("ParseDate(%q) succeeded, want validation error", value)
		}
	}
}
