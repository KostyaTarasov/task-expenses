package budget

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type displayRates struct{}

func (displayRates) Rate(_ context.Context, currency string, date time.Time) (domain.Price, error) {
	if currency != "GEL" {
		return 0, errors.New("unavailable")
	}
	if date.Day() == 2 {
		return 40_00000000, nil
	}
	return 30_00000000, nil
}

func TestDisplayCurrencyUsesEachOperationDateAndKeepsStoredMoney(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	day := func(d int) time.Time { return time.Date(2025, 1, d, 0, 0, 0, 0, time.UTC) }
	for _, input := range []domain.CreateExpense{
		{UserID: 1, Amount: 75000, Category: domain.Food, SpentAt: day(1), Comment: "Магазин", Source: &domain.OperationSource{Amount: 2500, Currency: "GEL", Rate: 30_00000000}},
		{UserID: 1, Amount: 60000, Category: domain.Transport, SpentAt: day(2)},
		{UserID: 1, Amount: 90000, Category: domain.Food, SpentAt: day(1), Comment: "Магазин", Source: &domain.OperationSource{Amount: 1000, Currency: "USD", Rate: 90_00000000}},
		{UserID: 2, Amount: 9999999, Category: domain.Food, SpentAt: day(1)},
	} {
		if _, err := repo.CreateExpense(ctx, input); err != nil {
			t.Fatal(err)
		}
	}
	s := New(repo, time.UTC).WithRates(displayRates{})
	if err := s.SetCategoryLimit(ctx, domain.CategoryLimit{UserID: 1, Category: domain.Food, Amount: 100000}); err != nil {
		t.Fatal(err)
	}
	user := int64(1)
	from, to := day(1), day(2)
	filter := domain.SummaryFilter{UserID: &user, From: &from, To: &to}
	report, err := s.OperationsReportInCurrency(ctx, filter, false, "", " gel ")
	if err != nil {
		t.Fatal(err)
	}
	if report.Currency != "GEL" || report.Total != 7000 || report.Amount != 7000 || report.RubAmount != 225000 || report.Series[0].Amount != 5500 || report.Series[1].Amount != 1500 {
		t.Fatalf("report = %+v", report)
	}
	if len(report.Currencies) != 3 || report.Currencies[1] != "GEL" || report.Currencies[2] != "USD" || report.Limits[0].Amount != 100000 {
		t.Fatalf("currencies/limits = %+v", report)
	}
	food, err := s.OperationsReportInCurrency(ctx, filter, false, string(domain.Food), "GEL")
	if err != nil || food.Total != 7000 || food.Amount != 5500 || food.RubAmount != 165000 || len(food.Places) != 1 || food.Places[0].Amount != 5500 {
		t.Fatalf("food = %+v, err = %v", food, err)
	}
	list, err := s.List(ctx, domain.ExpenseFilter{UserID: &user, From: &from, To: &to, DisplayCurrency: "GEL"})
	if err != nil {
		t.Fatal(err)
	}
	if list.TotalAmount != 225000 || list.TotalCount != 3 || list.Display.Total != report.Total || len(list.Display.Days) != 2 || list.Display.Days[0].Amount != 1500 {
		t.Fatalf("list = %+v, display = %+v", list, list.Display)
	}
	for _, entry := range list.Items {
		if entry.Source != nil && (entry.Display.OriginalAmount != entry.Source.Amount || entry.Display.OriginalCurrency != entry.Source.Currency) {
			t.Fatalf("original changed: %+v", entry)
		}
	}
	category := domain.Food
	searched, err := s.List(ctx, domain.ExpenseFilter{UserID: &user, From: &from, To: &to, Category: &category, Query: "магазин", DisplayCurrency: "GEL"})
	if err != nil || searched.TotalCount != 2 || searched.Display.Total != 5500 || len(searched.Display.Days) != 1 {
		t.Fatalf("searched = %+v, err = %v", searched, err)
	}
	stored, err := s.List(ctx, domain.ExpenseFilter{UserID: &user})
	if err != nil || stored.TotalAmount != 225000 || stored.Display != nil {
		t.Fatalf("stored = %+v, err = %v", stored, err)
	}
	for _, entry := range stored.Items {
		if entry.Display != nil {
			t.Fatal("presentation was persisted")
		}
	}
}

func TestDisplayCurrencyKeepsOriginalsLegacyAmountsAndRounding(t *testing.T) {
	ctx := context.Background()
	s := New(memory.New(), time.UTC)
	accountAmount := domain.Money(1234)
	rows := []domain.OperationDetail{
		{OperationTotal: domain.OperationTotal{Amount: 1}, Source: &domain.OperationSource{Amount: 123, Currency: "GEL"}},
		{OperationTotal: domain.OperationTotal{Amount: 75000, Comment: "Магазин (25.00 GEL по курсу ЦБ 30)"}},
		{OperationTotal: domain.OperationTotal{Amount: 37020}, AccountAmount: &accountAmount, AccountCurrency: "GEL"},
	}
	values, err := s.convertOperations(ctx, rows, "GEL")
	if err != nil || values[0].Amount != 123 || values[1].Amount != 2500 || values[2].Amount != accountAmount {
		t.Fatalf("values = %+v, err = %v", values, err)
	}
	for _, value := range values {
		if value.Amount != value.OriginalAmount || value.OriginalCurrency != "GEL" {
			t.Fatalf("native value = %+v", value)
		}
	}
	if _, err := s.convertOperations(ctx, []domain.OperationDetail{{OperationTotal: domain.OperationTotal{Amount: 100}}}, "GEL"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("missing rate must fail, got %v", err)
	}
	s.WithRates(displayRates{})
	values, err = s.convertOperations(ctx, []domain.OperationDetail{{OperationTotal: domain.OperationTotal{Amount: 16}}, {OperationTotal: domain.OperationTotal{Amount: 16}}}, "GEL")
	if err != nil || values[0].Amount != 1 || values[1].Amount != 1 {
		t.Fatalf("round each operation, not the total: %+v, err = %v", values, err)
	}
	for _, code := range []string{"G", "RUB123", "<script>"} {
		if _, err := displayCurrency(code); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("invalid currency %q: %v", code, err)
		}
	}
	total := domain.Money(math.MaxInt64)
	if err := addDisplayMoney(&total, 1); !errors.Is(err, domain.ErrValidation) {
		t.Fatal("overflow must fail")
	}
}

func TestIncomeDisplayUsesTheSameConversionAndScope(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	date := time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC)
	for _, user := range []int64{1, 2} {
		if _, err := repo.CreateIncome(ctx, domain.CreateIncome{UserID: user, Amount: 60000, Category: domain.Salary, ReceivedAt: date}); err != nil {
			t.Fatal(err)
		}
	}
	user := int64(1)
	s := New(repo, time.UTC).WithRates(displayRates{})
	list, err := s.ListIncomes(ctx, domain.IncomeFilter{UserID: &user, DisplayCurrency: "GEL"})
	if err != nil || list.TotalCount != 1 || list.TotalAmount != 60000 || list.Display.Total != 1500 || list.Items[0].Display.OriginalCurrency != "RUB" {
		t.Fatalf("list = %+v, err = %v", list, err)
	}
	report, err := s.OperationsReportInCurrency(ctx, domain.SummaryFilter{UserID: &user, From: &date, To: &date}, true, "", "GEL")
	if err != nil || report.Total != list.Display.Total || len(report.Limits) != 0 {
		t.Fatalf("report = %+v, err = %v", report, err)
	}
}

type fakeInvestments struct{ incomes, expenses []domain.OperationTotal }

func (f fakeInvestments) InvestmentResults(context.Context, *int64, *time.Time, *time.Time) ([]domain.OperationTotal, []domain.OperationTotal, error) {
	return f.incomes, f.expenses, nil
}

func TestBudgetTotalsCountPaidDepositInterestAsIncome(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	date := time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC)
	if _, err := repo.CreateIncome(ctx, domain.CreateIncome{UserID: 1, Amount: 60000, Category: domain.Salary, ReceivedAt: date}); err != nil {
		t.Fatal(err)
	}
	user := int64(1)
	s := New(repo, time.UTC).WithRates(displayRates{}).WithInvestmentResults(fakeInvestments{
		incomes:  []domain.OperationTotal{{Date: date, Category: string(domain.Deposits), Amount: 4000}},
		expenses: []domain.OperationTotal{{Date: date, Category: string(domain.AssetLoss), Comment: "SBER", Amount: 1000}},
	})
	filter := domain.SummaryFilter{UserID: &user, From: &date, To: &date}
	rub, err := s.BudgetTotalsInCurrency(ctx, filter, "RUB")
	if err != nil || rub.IncomeAmount != 64000 || rub.ExpenseAmount != 1000 || rub.Saved != 63000 {
		t.Fatalf("rub = %+v, err = %v", rub, err)
	}
	gel, err := s.BudgetTotalsInCurrency(ctx, filter, "GEL")
	if err != nil || gel.IncomeAmount != 1600 {
		t.Fatalf("gel = %+v, err = %v; want 15 GEL salary plus 1 GEL interest", gel, err)
	}
	report, err := s.OperationsReportInCurrency(ctx, filter, true, "", "RUB")
	if err != nil || report.Total != 64000 || len(report.Categories) != 2 {
		t.Fatalf("report = %+v, err = %v; want salary and interest in the incomes report", report, err)
	}
	only, err := s.OperationsReportInCurrency(ctx, filter, true, string(domain.Deposits), "RUB")
	if err != nil || only.Amount != 4000 {
		t.Fatalf("interest report = %+v, err = %v", only, err)
	}
	loss, err := s.OperationsReportInCurrency(ctx, filter, false, string(domain.AssetLoss), "RUB")
	if err != nil || loss.Amount != 1000 || len(loss.Places) != 1 || loss.Places[0].Place != "SBER" {
		t.Fatalf("loss report = %+v, err = %v", loss, err)
	}
	if list, err := s.List(ctx, domain.ExpenseFilter{UserID: &user, Category: ptr(domain.AssetLoss)}); err != nil || list.TotalCount != 0 {
		t.Fatalf("list = %+v, err = %v; the loss category has no records but must not fail", list, err)
	}
	if list, err := s.ListIncomes(ctx, domain.IncomeFilter{UserID: &user, Category: ptr(domain.AssetProfit)}); err != nil || list.TotalCount != 0 {
		t.Fatalf("list = %+v, err = %v; the profit category has no records but must not fail", list, err)
	}
}

func ptr[T any](value T) *T { return &value }
