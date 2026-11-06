package invest

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (r *memoryInvestments) CreateHoldingSale(_ context.Context, in domain.CreateHoldingSale) (domain.HoldingSale, error) {
	sale := domain.HoldingSale{ID: int64(len(r.sales) + 1), UserID: in.UserID, AssetType: in.AssetType, Ticker: in.Ticker, Quantity: in.Quantity, Proceeds: in.Proceeds, Currency: in.Currency, SoldAt: domain.Date{Time: in.SoldAt}, Comment: in.Comment, AccountID: in.AccountID, CreatedAt: time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)}
	r.sales = append(r.sales, sale)
	return sale, nil
}

func (r *memoryInvestments) ListHoldingSales(_ context.Context, userID *int64) ([]domain.HoldingSale, error) {
	out := []domain.HoldingSale{}
	for _, sale := range r.sales {
		if userID == nil || sale.UserID == *userID {
			out = append(out, sale)
		}
	}
	return out, nil
}

func (r *memoryInvestments) DeleteHoldingSale(_ context.Context, id int64, _ *int64) (domain.HoldingSale, error) {
	for i, sale := range r.sales {
		if sale.ID == id {
			r.sales = append(r.sales[:i], r.sales[i+1:]...)
			return sale, nil
		}
	}
	return domain.HoldingSale{}, domain.ErrSaleNotFound
}

func october(d int) time.Time { return time.Date(2026, 10, d, 0, 0, 0, 0, time.UTC) }

func sberLot(id int64, shares int64, cost domain.Money, day int) domain.Holding {
	return domain.Holding{ID: id, UserID: 1, AssetType: domain.StockAsset, Ticker: "SBER", Quantity: domain.Quantity(shares * 100000000), Cost: cost, CostCurrency: domain.RUB, BoughtAt: domain.Date{Time: october(day)}}
}

func TestSellHoldingUsesAverageCostAndGuardsQuantity(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	ctx := context.Background()
	repo.holdings = []domain.Holding{sberLot(1, 10, 200000, 1), sberLot(2, 10, 400000, 10)}
	if _, err := s.SellHolding(ctx, domain.CreateHoldingSale{UserID: 1, Ticker: "sber", Quantity: 1500000000, Proceeds: 1, SoldAt: october(5)}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("selling more than held at the date: %v", err)
	}
	sale, err := s.SellHolding(ctx, domain.CreateHoldingSale{UserID: 1, Ticker: "SBER", Quantity: 1200000000, Proceeds: 396000, SoldAt: october(15)})
	if err != nil || sale.AssetType != domain.StockAsset || sale.Currency != domain.RUB {
		t.Fatalf("sale=%+v err=%v", sale, err)
	}
	if _, err := s.SellHolding(ctx, domain.CreateHoldingSale{UserID: 1, Ticker: "SBER", Quantity: 900000000, Proceeds: 1, SoldAt: october(16)}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("selling more than left: %v", err)
	}
	user := int64(1)
	portfolio, err := s.Portfolio(ctx, &user)
	if err != nil || len(portfolio.Positions) != 1 || len(portfolio.Closed) != 0 {
		t.Fatalf("portfolio=%+v err=%v", portfolio, err)
	}
	position := portfolio.Positions[0]
	if position.Quantity != 800000000 || position.Cost != 240000 || position.Realized != 36000 || position.Sales[0].Basis != 360000 || position.Sales[0].Profit != 36000 {
		t.Fatalf("position=%+v", position)
	}
	if _, err := s.DeleteHolding(ctx, 2, &user); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("deleting a purchase the sale relies on: %v", err)
	}
	quantity := domain.Quantity(100000000)
	if _, err := s.UpdateHolding(ctx, 2, &user, domain.UpdateHolding{Quantity: &quantity}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("shrinking a purchase the sale relies on: %v", err)
	}
	result, err := s.SetQuantity(ctx, 1, domain.StockAsset, "SBER", 400000000, 0, "")
	if err != nil || result.Before != 800000000 || result.After != 400000000 {
		t.Fatalf("reconciliation=%+v err=%v", result, err)
	}
	if total := repo.holdings[0].Quantity + repo.holdings[1].Quantity; total != 1600000000 {
		t.Fatalf("lots must keep the sold part: %d", total)
	}
}

func TestFullSaleClosesPositionAndReturnsCash(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	ctx := context.Background()
	repo.openings = []domain.Opening{{UserID: 1, StartedAt: domain.Date{Time: october(1)}, Set: true}}
	repo.holdings = []domain.Holding{sberLot(1, 10, 200000, 2)}
	sale, err := s.SellHolding(ctx, domain.CreateHoldingSale{UserID: 1, Ticker: "SBER", Share: 100000000})
	if err != nil || sale.Quantity != 1000000000 || sale.Proceeds != 300000 || !sale.SoldAt.Equal(october(19)) {
		t.Fatalf("sale=%+v err=%v", sale, err)
	}
	user := int64(1)
	portfolio, err := s.Portfolio(ctx, &user)
	if err != nil || len(portfolio.Positions) != 0 || len(portfolio.Closed) != 1 || portfolio.Closed[0].Realized != 100000 {
		t.Fatalf("portfolio=%+v err=%v", portfolio, err)
	}
	worth, err := s.NetWorth(ctx, &user, domain.Summary{}, nil)
	if err != nil || worth.InvestedInAssets != 200000 || worth.AssetsSold != 300000 || worth.FreeCash != 100000 || worth.AssetsValue != 0 || worth.Total != 100000 {
		t.Fatalf("worth=%+v err=%v", worth, err)
	}
	from, to := october(1), october(31)
	budget, err := s.Budget(ctx, &user, &from, &to, domain.Summary{})
	if err != nil || budget.InvestedInStocks != 200000 || budget.AssetsSold != 300000 || budget.FreeCash != 100000 {
		t.Fatalf("budget=%+v err=%v", budget, err)
	}
	if budget.AssetsResult != 100000 || budget.IncomeAmount != 100000 || budget.Saved != 100000 {
		t.Fatalf("budget=%+v; want the sale profit counted as income without changing free cash", budget)
	}
	incomes, expenses, err := s.InvestmentResults(ctx, &user, &from, &to)
	if err != nil || len(incomes) != 1 || incomes[0].Category != string(domain.AssetProfit) || incomes[0].Amount != 100000 || incomes[0].Comment != "SBER" || len(expenses) != 0 {
		t.Fatalf("incomes=%+v expenses=%+v err=%v", incomes, expenses, err)
	}
	if _, err := s.DeleteHoldingSale(ctx, sale.ID, &user); err != nil {
		t.Fatal(err)
	}
	if portfolio, err = s.Portfolio(ctx, &user); err != nil || len(portfolio.Positions) != 1 || portfolio.Positions[0].Quantity != 1000000000 {
		t.Fatalf("after deleting the sale portfolio=%+v err=%v", portfolio, err)
	}
}

func TestPortfolioHistoryCountsSaleProfit(t *testing.T) {
	s, repo, _, now := newTestInvestments()
	*now = time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC)
	sber := domain.Asset{Type: domain.StockAsset, Ticker: "SBER"}
	repo.holdings = []domain.Holding{sberLot(1, 10, 200000, 1)}
	repo.sales = []domain.HoldingSale{{ID: 1, UserID: 1, AssetType: sber.Type, Ticker: sber.Ticker, Quantity: 500000000, Proceeds: 180000, Currency: domain.RUB, SoldAt: domain.Date{Time: october(3)}}}
	history := &memoryHistory{}
	for d := 1; d <= 4; d++ {
		history.prices = append(history.prices, domain.DailyPrice{Asset: sber, Currency: domain.RUB, Day: domain.Date{Time: october(d)}, Price: 30000000000})
	}
	s.WithPriceHistory(history, &fakeHistorySource{})
	user := int64(1)
	result, err := s.PortfolioHistory(context.Background(), &user, domain.Asset{}, domain.RUB)
	if err != nil || len(result.Points) != 5 {
		t.Fatalf("history=%+v err=%v", result, err)
	}
	first, last := result.Points[0], result.Points[4]
	if first.Value != 300000 || first.Invested != 200000 || first.Realized != 0 {
		t.Fatalf("first=%+v", first)
	}
	if last.Value != 150000 || last.Invested != 100000 || last.Realized != 80000 || last.Sold != 180000 {
		t.Fatalf("last=%+v", last)
	}
}

func TestSaleOnPurchaseDayInLocalTimeZone(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	s.location = time.FixedZone("MSK", 3*60*60)
	repo.holdings = []domain.Holding{sberLot(1, 10, 200000, 19)}
	sale, err := s.SellHolding(context.Background(), domain.CreateHoldingSale{UserID: 1, Ticker: "SBER", Quantity: 400000000, Proceeds: 120000})
	if err != nil || sale.SoldAt.Format(domain.DateLayout) != "2026-10-19" {
		t.Fatalf("sale=%+v err=%v", sale, err)
	}
	if _, err := s.SellHolding(context.Background(), domain.CreateHoldingSale{UserID: 1, Ticker: "SBER", Quantity: 400000000, Proceeds: 120000}); !errors.Is(err, domain.ErrDuplicate) {
		t.Fatalf("repeated sale must be a duplicate: %v", err)
	}
}

func TestSaleLossCountsAsExpense(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	ctx := context.Background()
	repo.holdings = []domain.Holding{sberLot(1, 10, 200000, 2)}
	if _, err := s.SellHolding(ctx, domain.CreateHoldingSale{UserID: 1, Ticker: "SBER", Quantity: 1000000000, Proceeds: 150000, SoldAt: october(10)}); err != nil {
		t.Fatal(err)
	}
	user := int64(1)
	from, to := october(1), october(31)
	budget, err := s.Budget(ctx, &user, &from, &to, domain.Summary{})
	if err != nil || budget.AssetsResult != -50000 || budget.ExpenseAmount != 50000 || budget.IncomeAmount != 0 || budget.FreeCash != -50000 {
		t.Fatalf("budget=%+v err=%v", budget, err)
	}
	_, expenses, err := s.InvestmentResults(ctx, &user, &from, &to)
	if err != nil || len(expenses) != 1 || expenses[0].Category != string(domain.AssetLoss) || expenses[0].Amount != 50000 {
		t.Fatalf("expenses=%+v err=%v", expenses, err)
	}
}

func TestFeesRaisePurchaseCostAndLowerSaleProceeds(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	ctx := context.Background()
	fee, err := domain.ParseFeePercent("0,05%")
	if err != nil || fee.String() != "0,05%" {
		t.Fatalf("fee = %v, err = %v", fee, err)
	}
	if _, err := domain.ParseFeePercent("15"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("a fee above 10%% must be rejected: %v", err)
	}
	holding, err := s.CreateHolding(ctx, domain.CreateHolding{UserID: 1, AssetType: domain.StockAsset, Ticker: "SBER", Quantity: 1000000000, Cost: 1000000, BoughtAt: october(2), FeeRate: fee})
	if err != nil || holding.Cost != 1000500 || !strings.Contains(holding.Comment, "комиссия 0,05%") {
		t.Fatalf("holding = %+v, err = %v; want 10 000 ₽ plus 5 ₽ fee", holding, err)
	}
	repo.holdings = []domain.Holding{holding}
	sale, err := s.SellHolding(ctx, domain.CreateHoldingSale{UserID: 1, Ticker: "SBER", Quantity: 1000000000, Proceeds: 1200000, SoldAt: october(10), FeeRate: fee})
	if err != nil || sale.Proceeds != 1199400 || !strings.Contains(sale.Comment, "комиссии 0,05%") {
		t.Fatalf("sale = %+v, err = %v; want 12 000 ₽ minus 6 ₽ fee", sale, err)
	}
	user := int64(1)
	portfolio, err := s.Portfolio(ctx, &user)
	if err != nil || len(portfolio.Closed) != 1 || portfolio.Closed[0].Realized != 1199400-1000500 {
		t.Fatalf("portfolio = %+v, err = %v; want profit after both fees", portfolio, err)
	}
}
