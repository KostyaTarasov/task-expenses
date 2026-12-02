package budget

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type fakeRepo struct {
	created  domain.CreateExpense
	existing domain.Expense
	updated  domain.UpdateExpense
}

func (f *fakeRepo) UpsertUser(context.Context, int64, string) error { return nil }
func (f *fakeRepo) CreateExpense(_ context.Context, e domain.CreateExpense) (domain.Expense, error) {
	f.created = e
	return domain.Expense{}, nil
}
func (f *fakeRepo) GetExpense(context.Context, int64, *int64) (domain.Expense, error) {
	return f.existing, nil
}
func (f *fakeRepo) ListExpenses(context.Context, domain.ExpenseFilter) (domain.ExpenseList, error) {
	return domain.ExpenseList{}, nil
}
func (f *fakeRepo) UpdateExpense(_ context.Context, _ int64, _ *int64, u domain.UpdateExpense) (domain.Expense, error) {
	f.updated = u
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
func (f *fakeRepo) OperationTotals(context.Context, domain.SummaryFilter, bool) ([]domain.OperationTotal, error) {
	return nil, nil
}
func (f *fakeRepo) OperationDetails(context.Context, domain.OperationFilter, bool) ([]domain.OperationDetail, error) {
	return nil, nil
}
func (f *fakeRepo) CategoryLimits(context.Context, *int64) ([]domain.CategoryLimit, error) {
	return nil, nil
}
func (f *fakeRepo) SetCategoryLimit(context.Context, domain.CategoryLimit) error { return nil }
func (f *fakeRepo) ListUsers(context.Context) ([]domain.User, error)             { return nil, nil }
func (f *fakeRepo) CreateOperationEditSession(context.Context, int64, []int64, []int64, time.Time) (string, error) {
	return "", nil
}
func (f *fakeRepo) GetOperationEditSession(context.Context, string, int64) ([]int64, []int64, error) {
	return nil, nil, domain.ErrNotFound
}
func (f *fakeRepo) DeleteOperationEditSession(context.Context, string, int64) error { return nil }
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

type fixedRates struct{ dates []string }

func (f *fixedRates) Rate(_ context.Context, currency string, date time.Time) (domain.Price, error) {
	f.dates = append(f.dates, currency+" "+date.Format("2006-01-02"))
	return 10327070000, nil // 103.2707 ₽ за доллар
}

type datedRates struct{}

func (datedRates) Rate(_ context.Context, _ string, day time.Time) (domain.Price, error) {
	if day.Day() == 18 {
		return 10000000000, nil
	}
	return 20000000000, nil
}

func TestChangingForeignOperationDateRecalculatesRubles(t *testing.T) {
	store := memory.New()
	s := New(store, time.UTC).WithRates(datedRates{})
	ctx := context.Background()
	first := time.Date(2026, 10, 18, 0, 0, 0, 0, time.UTC)
	second := first.AddDate(0, 0, 1)
	expense, err := s.Create(ctx, domain.CreateExpense{UserID: 1, Amount: 100, Currency: "USD", Category: domain.Other, SpentAt: first})
	if err != nil {
		t.Fatal(err)
	}
	expense, err = s.Update(ctx, expense.ID, ptrInt64(1), domain.UpdateExpense{SpentAt: &second})
	if err != nil || expense.Amount != 20000 || expense.Comment != "" || expense.Source == nil || expense.Source.Amount != 100 || expense.Source.Rate != 20000000000 {
		t.Fatalf("expense = %+v, err = %v", expense, err)
	}
	income, err := s.CreateIncome(ctx, domain.CreateIncome{UserID: 1, Amount: 100, Currency: "USD", Category: domain.Salary, ReceivedAt: first})
	if err != nil {
		t.Fatal(err)
	}
	income, err = s.UpdateIncome(ctx, income.ID, ptrInt64(1), domain.UpdateIncome{ReceivedAt: &second})
	if err != nil || income.Amount != 20000 || income.Comment != "" || income.Source == nil || income.Source.Amount != 100 || income.Source.Rate != 20000000000 {
		t.Fatalf("income = %+v, err = %v", income, err)
	}
	rubles, err := s.Create(ctx, domain.CreateExpense{UserID: 1, Amount: 50000, Currency: "RUB", Category: domain.Other, SpentAt: first, Comment: "книга 1.00 USD по курсу ЦБ 100"})
	if err != nil {
		t.Fatal(err)
	}
	rubles, err = s.Update(ctx, rubles.ID, ptrInt64(1), domain.UpdateExpense{SpentAt: &second})
	if err != nil || rubles.Amount != 50000 || rubles.Source.Currency != "RUB" {
		t.Fatalf("ruble expense = %+v, err = %v", rubles, err)
	}
}

func ptrInt64(v int64) *int64 { return &v }

func TestCreateConvertsForeignCurrencyByDateRate(t *testing.T) {
	r := &fakeRepo{}
	rates := &fixedRates{}
	s := New(r, time.UTC).WithRates(rates)
	date := time.Date(2024, 12, 12, 0, 0, 0, 0, time.UTC)
	_, err := s.Create(context.Background(), domain.CreateExpense{UserID: 1, Amount: 850000, Currency: "usd", Category: domain.Other, SpentAt: date, Comment: "ноутбук"})
	if err != nil {
		t.Fatal(err)
	}
	if r.created.Amount != 87780095 || r.created.Comment != "ноутбук" || r.created.Source == nil || r.created.Source.Amount != 850000 || r.created.Source.Currency != "USD" || r.created.Source.Rate != 10327070000 {
		t.Fatalf("created = %+v", r.created)
	}
	if _, err := s.Create(context.Background(), domain.CreateExpense{UserID: 1, Amount: 100, Currency: "USD", Category: domain.Other, SpentAt: date}); err != nil {
		t.Fatal(err)
	}
	if len(rates.dates) != 1 || rates.dates[0] != "USD 2024-12-12" {
		t.Fatalf("rate requests = %v; want one cached request", rates.dates)
	}
	if _, err := New(r, time.UTC).Create(context.Background(), domain.CreateExpense{UserID: 1, Amount: 100, Currency: "USD", Category: domain.Other}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("currency without rates err = %v", err)
	}
}

func TestUpdateConvertsCurrencyAndKeepsRateOutsideComment(t *testing.T) {
	r := &fakeRepo{existing: domain.Expense{ID: 1, UserID: 1, Amount: 877801, SpentAt: domain.Date{Time: time.Date(2024, 12, 12, 0, 0, 0, 0, time.UTC)}, Source: &domain.OperationSource{Amount: 8500, Currency: "USD", Rate: 10327070000}, Comment: "подписка (85.00 USD по курсу ЦБ 103.2707)"}}
	s := New(r, time.UTC).WithRates(&fixedRates{})
	amount := domain.Money(9000)
	if _, err := s.Update(context.Background(), 1, nil, domain.UpdateExpense{Amount: &amount, Currency: "USD"}); err != nil {
		t.Fatal(err)
	}
	if *r.updated.Amount != 929436 || r.updated.Comment == nil || *r.updated.Comment != "подписка" || r.updated.Source == nil || r.updated.Source.Amount != 9000 || r.updated.Source.Rate != 10327070000 {
		t.Fatalf("updated = %+v comment = %v", r.updated, r.updated.Comment)
	}
	rubles := domain.Money(500000)
	if _, err := s.Update(context.Background(), 1, nil, domain.UpdateExpense{Amount: &rubles}); err != nil {
		t.Fatal(err)
	}
	if *r.updated.Amount != 500000 || r.updated.Comment == nil || *r.updated.Comment != "подписка" {
		t.Fatalf("rub update = %+v comment = %v", r.updated, r.updated.Comment)
	}
	comment := "ок"
	if _, err := s.Update(context.Background(), 1, nil, domain.UpdateExpense{Currency: "USD", Comment: &comment}); err != nil {
		t.Fatalf("currency without amount err = %v", err)
	}
	if *r.updated.Amount != 877801 || r.updated.Comment == nil || *r.updated.Comment != "ок" || r.updated.Source == nil || r.updated.Source.Amount != 8500 || r.updated.Source.Rate != 10327070000 {
		t.Fatalf("currency correction lost original amount: %+v", r.updated)
	}
}

func TestRateNoteKeepsOnlyTheExchangeRateForDisplay(t *testing.T) {
	comment := "TSETSKHLI AINTO (24.50 GEL по курсу ЦБ 31.7449)"
	clean, amount, currency := SplitRateNote(comment)
	if clean != "TSETSKHLI AINTO" || amount != 2450 || currency != "GEL" || RateNote(comment) != "по курсу ЦБ 31.7449" {
		t.Fatalf("comment = %q, amount = %s, currency = %s, rate note = %q", clean, amount, currency, RateNote(comment))
	}
}

func TestTodayRateIsCachedForAnHour(t *testing.T) {
	r := &fakeRepo{}
	rates := &fixedRates{}
	s := New(r, time.UTC).WithRates(rates)
	now := time.Date(2026, 10, 20, 9, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	add := func() {
		if _, err := s.Create(context.Background(), domain.CreateExpense{UserID: 1, Amount: 100, Currency: "USD", Category: domain.Other}); err != nil {
			t.Fatal(err)
		}
	}
	add()
	add()
	if len(rates.dates) != 1 {
		t.Fatalf("rate requests = %v; want one within an hour", rates.dates)
	}
	now = now.Add(61 * time.Minute)
	add()
	if len(rates.dates) != 2 {
		t.Fatalf("rate requests = %v; today's rate must be refreshed after an hour", rates.dates)
	}
}

func TestCreateAsksBeforeRepeatingSameExpense(t *testing.T) {
	s := New(memory.New(), time.UTC)
	bus := domain.CreateExpense{UserID: 1, Amount: 5000, Category: domain.Transport, Comment: "автобус"}
	if _, err := s.Create(context.Background(), bus); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(context.Background(), bus); !errors.Is(err, domain.ErrDuplicate) {
		t.Fatalf("repeat err = %v", err)
	}
	reworded := bus
	reworded.Comment = "автобус до работы"
	if _, err := s.Create(context.Background(), reworded); !errors.Is(err, domain.ErrDuplicate) {
		t.Fatalf("repeat with another comment err = %v", err)
	}
	bus.AllowDuplicate = true
	if _, err := s.Create(context.Background(), bus); err != nil {
		t.Fatalf("confirmed second bus ride err = %v", err)
	}
	other := domain.CreateExpense{UserID: 1, Amount: 6000, Category: domain.Transport}
	if _, err := s.Create(context.Background(), other); err != nil {
		t.Fatalf("different amount err = %v", err)
	}
	s.now = func() time.Time { return time.Now().Add(4 * time.Minute) }
	bus.AllowDuplicate = false
	if _, err := s.Create(context.Background(), bus); err != nil {
		t.Fatalf("repeat after window err = %v", err)
	}
}

func TestCommentCannotChangeOriginalCurrencyAmount(t *testing.T) {
	ctx := context.Background()
	user := int64(17)
	store := memory.New()
	service := New(store, time.UTC).WithRates(&fixedRates{})
	e, err := service.Create(ctx, domain.CreateExpense{UserID: user, Amount: 500, Currency: "GEL", Category: domain.Food})
	if err != nil {
		t.Fatal(err)
	}
	comment := "новое описание без курса"
	e, err = service.Update(ctx, e.ID, &user, domain.UpdateExpense{Comment: &comment})
	if err != nil {
		t.Fatal(err)
	}
	e, err = service.Update(ctx, e.ID, &user, domain.UpdateExpense{Currency: "USD"})
	if err != nil || e.Source == nil || e.Source.Amount != 500 || e.Source.Currency != "USD" || e.Amount != 51635 {
		t.Fatalf("expense=%+v error=%v", e, err)
	}
	income, err := service.CreateIncome(ctx, domain.CreateIncome{UserID: user, Amount: 500, Currency: "GEL", Category: domain.Salary})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.UpdateIncome(ctx, income.ID, &user, domain.UpdateIncome{Comment: &comment}); err != nil {
		t.Fatal(err)
	}
	income, err = service.UpdateIncome(ctx, income.ID, &user, domain.UpdateIncome{Currency: "USD"})
	if err != nil || income.Source == nil || income.Source.Amount != 500 || income.Amount != 51635 {
		t.Fatalf("income=%+v error=%v", income, err)
	}
	legacy, err := store.CreateExpense(ctx, domain.CreateExpense{UserID: user, Amount: 15000, Category: domain.Food, SpentAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.Update(ctx, legacy.ID, &user, domain.UpdateExpense{Currency: "USD"}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("unknown original amount accepted: %v", err)
	}
	got, err := store.GetExpense(ctx, legacy.ID, &user)
	if err != nil || got.Amount != 15000 {
		t.Fatal("legacy amount changed")
	}
}

func TestUndoWorksOnlyWithinTwoDays(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name    string
		elapsed time.Duration
		expired bool
	}{
		{"fresh", time.Hour, false},
		{"old", UndoWindow + time.Hour, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := memory.New()
			svc := New(repo, time.UTC)
			expense, err := svc.Create(ctx, domain.CreateExpense{UserID: 7, Amount: 100_00, Category: domain.Food})
			if err != nil {
				t.Fatal(err)
			}
			income, err := svc.CreateIncome(ctx, domain.CreateIncome{UserID: 7, Amount: 100_00, Category: domain.Salary})
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now().Add(tc.elapsed)
			svc.now = func() time.Time { return now }
			_, expenseErr := svc.UndoExpense(ctx, expense.ID, 7)
			_, incomeErr := svc.UndoIncome(ctx, income.ID, 7)
			for _, err := range []error{expenseErr, incomeErr} {
				if errors.Is(err, ErrUndoExpired) != tc.expired || !tc.expired && err != nil {
					t.Fatalf("undo after %v: %v", tc.elapsed, err)
				}
			}
		})
	}
}
