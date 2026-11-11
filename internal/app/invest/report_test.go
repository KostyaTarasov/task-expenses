package invest

import (
	"context"
	"errors"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestMonthReportGroupsOwnEntriesByDay(t *testing.T) {
	ctx := context.Background()
	expenses := budget.New(memory.New(), time.UTC)
	day := func(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC) }
	for _, in := range []domain.CreateExpense{
		{UserID: 1, Amount: 3300, Category: domain.Food, SpentAt: day(10, 1)},
		{UserID: 1, Amount: 114200, Category: domain.Food, SpentAt: day(10, 2)},
		{UserID: 1, Amount: 10050, Category: domain.Food, SpentAt: day(10, 2), Comment: "хлеб"},
		{UserID: 1, Amount: 100000, Category: domain.Transport, SpentAt: day(10, 2)},
		{UserID: 1, Amount: 181800, Category: domain.BusinessAds, SpentAt: day(10, 5)},
		{UserID: 2, Amount: 99900, Category: domain.Food, SpentAt: day(10, 2)},
		{UserID: 1, Amount: 77700, Category: domain.Food, SpentAt: day(9, 30)},
	} {
		if _, err := expenses.Create(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := expenses.CreateIncome(ctx, domain.CreateIncome{UserID: 1, Amount: 300000, Category: domain.Freelance, ReceivedAt: day(10, 2)}); err != nil {
		t.Fatal(err)
	}
	investments, repo, _, _ := newTestInvestments()
	repo.holdings = []domain.Holding{
		{ID: 1, UserID: 1, AssetType: domain.StockAsset, Ticker: "SBER", Quantity: 100000000, Cost: 100000, CostCurrency: domain.RUB, BoughtAt: domain.Date{Time: day(10, 5)}},
		{ID: 2, UserID: 1, AssetType: domain.StockAsset, Ticker: "SBER", Quantity: 100000000, Cost: 90000, CostCurrency: domain.RUB, BoughtAt: domain.Date{Time: day(9, 1)}},
	}
	repo.deposits = []domain.Deposit{{ID: 1, UserID: 1, Principal: 10000000, Currency: "RUB", RateBP: 1200, OpenedAt: domain.Date{Time: day(9, 10)}, Payout: domain.PayoutMonthly}}

	report, err := MonthReport(ctx, expenses, investments, 1, "2026-10")
	if err != nil {
		t.Fatal(err)
	}
	if report.Days != 31 || !report.Month.Equal(day(10, 1)) {
		t.Fatalf("month = %v, days = %d", report.Month, report.Days)
	}
	food := report.Expenses[domain.Food]
	if len(food) != 2 || food[1] != 3300 || food[2] != 124250 {
		t.Fatalf("food = %v", food)
	}
	if report.Expenses[domain.Transport][2] != 100000 || report.Expenses[domain.BusinessAds][5] != 181800 {
		t.Fatalf("expenses = %v", report.Expenses)
	}
	if report.Incomes[domain.Freelance][2] != 300000 {
		t.Fatalf("incomes = %v", report.Incomes)
	}
	if len(report.Invested) != 1 || report.Invested[5] != 100000 {
		t.Fatalf("invested = %v", report.Invested)
	}
	if len(report.DepositInterest) != 1 || report.DepositInterest[10] <= 0 {
		t.Fatalf("deposit interest = %v", report.DepositInterest)
	}

	for _, month := range []string{"2026-13", "октябрь", "2026-1", ""} {
		if _, err := MonthReport(ctx, expenses, investments, 1, month); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("month %q: err = %v", month, err)
		}
	}
}

func TestMonthReportCountsTopUpsSalesAndReturns(t *testing.T) {
	ctx := context.Background()
	investments, repo, _, _ := newTestInvestments()
	repo.holdings = []domain.Holding{sberLot(1, 10, 200000, 2)}
	if _, err := investments.SellHolding(ctx, domain.CreateHoldingSale{UserID: 1, Ticker: "SBER", Quantity: 1000000000, Proceeds: 150000, SoldAt: october(12)}); err != nil {
		t.Fatal(err)
	}
	repo.deposits = []domain.Deposit{{ID: 1, UserID: 1, Principal: 10000000, Currency: "RUB", RateBP: 1200, OpenedAt: domain.Date{Time: time.Date(2026, 9, 10, 0, 0, 0, 0, time.UTC)}, Payout: domain.PayoutMonthly, Events: []domain.DepositEvent{
		{ID: 1, DepositID: 1, Kind: domain.DepositTopUp, Amount: 500000, HappenedAt: domain.Date{Time: october(15)}},
		{ID: 2, DepositID: 1, Kind: domain.DepositWithdrawal, Amount: 200000, HappenedAt: domain.Date{Time: october(16)}},
	}}}
	report, err := MonthReport(ctx, budget.New(memory.New(), time.UTC), investments, 1, "2026-10")
	if err != nil {
		t.Fatal(err)
	}
	if report.Invested[2] != 200000 || report.Invested[15] != 500000 {
		t.Fatalf("invested = %v; want the purchase and the top-up", report.Invested)
	}
	if report.Returned[12] != 150000 || report.Returned[16] != 200000 {
		t.Fatalf("returned = %v; want the sale and the withdrawal", report.Returned)
	}
}

type unfilteredExpenseRepo struct {
	*memory.Repository
}

func (u unfilteredExpenseRepo) ListExpenses(ctx context.Context, f domain.ExpenseFilter) (domain.ExpenseList, error) {
	f.UserID = nil
	return u.Repository.ListExpenses(ctx, f)
}

func (u unfilteredExpenseRepo) ListIncomes(ctx context.Context, f domain.IncomeFilter) (domain.IncomeList, error) {
	f.UserID = nil
	return u.Repository.ListIncomes(ctx, f)
}

func TestMonthReportNeverPullsForeignUserCategoriesIntoExcelReport(t *testing.T) {
	ctx := context.Background()
	base := memory.New()
	expenses := budget.New(unfilteredExpenseRepo{Repository: base}, time.UTC)
	day := time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)

	if _, err := expenses.Create(ctx, domain.CreateExpense{UserID: 1, Amount: 500_00, Category: domain.Food, Comment: "Кофе", SpentAt: day}); err != nil {
		t.Fatal(err)
	}
	if _, err := expenses.Create(ctx, domain.CreateExpense{UserID: 2, Amount: 9000_00, Category: domain.BusinessGoods, Comment: "Кофе", SpentAt: day}); err != nil {
		t.Fatal(err)
	}
	if _, err := expenses.CreateIncome(ctx, domain.CreateIncome{UserID: 2, Amount: 50000_00, Category: domain.Freelance, Comment: "Чужой доход", ReceivedAt: day}); err != nil {
		t.Fatal(err)
	}

	report, err := MonthReport(ctx, expenses, nil, 1, "2026-10")
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Expenses) != 1 || report.Expenses[domain.Food][5] != 500_00 {
		t.Fatalf("expected only user 1 Food expense, got %+v", report.Expenses)
	}
	if _, leaked := report.Expenses[domain.BusinessGoods]; leaked {
		t.Fatalf("foreign user category leaked into MonthReport: %+v", report.Expenses)
	}
	if len(report.Incomes) != 0 {
		t.Fatalf("foreign user incomes leaked into MonthReport: %+v", report.Incomes)
	}
}
