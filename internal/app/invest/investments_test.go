package invest

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type memoryInvestments struct {
	events   int64
	openings []domain.Opening
	holdings []domain.Holding
	sales    []domain.HoldingSale
	deposits []domain.Deposit
	prices   map[domain.Asset]map[domain.Currency]domain.AssetPrice
}

func (r *memoryInvestments) CreateHolding(_ context.Context, in domain.CreateHolding) (domain.Holding, error) {
	h := domain.Holding{ID: int64(len(r.holdings) + 1), UserID: in.UserID, AssetType: in.AssetType, Ticker: in.Ticker, Quantity: in.Quantity, Cost: in.Cost, CostCurrency: in.CostCurrency, BoughtAt: domain.Date{Time: in.BoughtAt}, PreStart: in.PreStart, Comment: in.Comment, AccountID: in.AccountID, CreatedAt: time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)}
	r.holdings = append(r.holdings, h)
	return h, nil
}
func (r *memoryInvestments) ListHoldings(_ context.Context, userID *int64) ([]domain.Holding, error) {
	out := []domain.Holding{}
	for _, h := range r.holdings {
		if userID == nil || h.UserID == *userID {
			out = append(out, h)
		}
	}
	return out, nil
}
func (r *memoryInvestments) UpdateHolding(_ context.Context, id int64, _ *int64, in domain.UpdateHolding) (domain.Holding, error) {
	for i := range r.holdings {
		if r.holdings[i].ID != id {
			continue
		}
		if in.Quantity != nil {
			r.holdings[i].Quantity = *in.Quantity
		}
		return r.holdings[i], nil
	}
	return domain.Holding{}, domain.ErrHoldingNotFound
}
func (r *memoryInvestments) DeleteHolding(context.Context, int64, *int64) (domain.Holding, error) {
	return domain.Holding{}, domain.ErrHoldingNotFound
}
func (r *memoryInvestments) StaleAssets(_ context.Context, before time.Time) ([]domain.Asset, error) {
	seen, out := map[domain.Asset]bool{}, []domain.Asset{}
	for _, h := range r.holdings {
		asset := domain.Asset{Type: h.AssetType, Ticker: h.Ticker}
		price, ok := r.prices[asset][domain.RUB]
		if !seen[asset] && (!ok || price.UpdatedAt.Before(before)) {
			seen[asset] = true
			out = append(out, asset)
		}
	}
	return out, nil
}
func (r *memoryInvestments) ListPrices(_ context.Context, assets []domain.Asset) ([]domain.AssetPrice, error) {
	out := []domain.AssetPrice{}
	for _, asset := range assets {
		for _, price := range r.prices[asset] {
			out = append(out, price)
		}
	}
	return out, nil
}
func (r *memoryInvestments) UpsertPrices(_ context.Context, prices []domain.AssetPrice) error {
	if r.prices == nil {
		r.prices = map[domain.Asset]map[domain.Currency]domain.AssetPrice{}
	}
	for _, price := range prices {
		if r.prices[price.Asset] == nil {
			r.prices[price.Asset] = map[domain.Currency]domain.AssetPrice{}
		}
		r.prices[price.Asset][price.Currency] = price
	}
	return nil
}
func (r *memoryInvestments) CreateDeposit(_ context.Context, in domain.CreateDeposit) (domain.Deposit, error) {
	return domain.Deposit{UserID: in.UserID, Principal: in.Principal, Currency: in.Currency, RateBP: in.RateBP, OpenedAt: domain.Date{Time: in.OpenedAt}, TermMonths: in.TermMonths, TermDays: in.TermDays, Payout: in.Payout, PreStart: in.PreStart, Comment: in.Comment, AccountID: in.AccountID}, nil
}
func (r *memoryInvestments) ListDeposits(_ context.Context, userID *int64) ([]domain.Deposit, error) {
	if userID == nil {
		return r.deposits, nil
	}
	var out []domain.Deposit
	for _, deposit := range r.deposits {
		if deposit.UserID == *userID {
			out = append(out, deposit)
		}
	}
	return out, nil
}
func (r *memoryInvestments) ListOpenings(context.Context, *int64) ([]domain.Opening, error) {
	return r.openings, nil
}
func (r *memoryInvestments) SetOpening(_ context.Context, in domain.Opening) (domain.Opening, error) {
	in.Set = true
	r.openings = []domain.Opening{in}
	return in, nil
}
func (r *memoryInvestments) UpdateDeposit(_ context.Context, id int64, userID *int64, in domain.UpdateDeposit) (domain.Deposit, error) {
	for i := range r.deposits {
		if r.deposits[i].ID == id && (userID == nil || r.deposits[i].UserID == *userID) {
			if in.Bank != nil {
				r.deposits[i].Bank = *in.Bank
			}
			if in.PreStart != nil {
				r.deposits[i].PreStart = *in.PreStart
			}
			if in.OpenedAt != nil {
				r.deposits[i].OpenedAt = domain.Date{Time: *in.OpenedAt}
			}
			if in.TermMonths != nil {
				r.deposits[i].TermMonths, r.deposits[i].TermDays = in.TermMonths, nil
			}
			if in.TermDays != nil {
				r.deposits[i].TermMonths, r.deposits[i].TermDays = nil, in.TermDays
			}
			if in.Payout != nil {
				r.deposits[i].Payout = *in.Payout
			}
			return r.deposits[i], nil
		}
	}
	return domain.Deposit{}, domain.ErrDepositNotFound
}
func (r *memoryInvestments) CloseDeposit(_ context.Context, id int64, _ *int64, closedAt time.Time) (domain.Deposit, error) {
	for i := range r.deposits {
		if r.deposits[i].ID == id && r.deposits[i].ClosedAt == nil {
			date := domain.Date{Time: closedAt}
			r.deposits[i].ClosedAt = &date
			return r.deposits[i], nil
		}
	}
	return domain.Deposit{}, domain.ErrDepositNotFound
}

type fakeQuotes struct {
	calls [][]domain.Asset
	now   func() time.Time
	fail  bool
	err   error
}

func (f *fakeQuotes) Fetch(_ context.Context, assets []domain.Asset) ([]domain.AssetPrice, error) {
	f.calls = append(f.calls, assets)
	if f.err != nil {
		return nil, f.err
	}
	if f.fail {
		return nil, errors.New("HTTP 429")
	}
	table := map[string]map[domain.Currency]domain.Price{
		"ETH":  {domain.USD: 200000000000, domain.RUB: 16000000000000},
		"SBER": {domain.RUB: 30000000000},
	}
	var out []domain.AssetPrice
	for _, asset := range assets {
		for currency, price := range table[asset.Ticker] {
			out = append(out, domain.AssetPrice{Asset: asset, Currency: currency, Price: price, UpdatedAt: f.now()})
		}
	}
	return out, nil
}

func newTestInvestments() (*Service, *memoryInvestments, *fakeQuotes, *time.Time) {
	now := time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)
	repo := &memoryInvestments{}
	quotes := &fakeQuotes{now: func() time.Time { return now }}
	s := New(repo, quotes, 10*time.Minute, time.UTC)
	s.now = func() time.Time { return now }
	return s, repo, quotes, &now
}

func TestCreateHoldingDerivesQuantityFromCurrentPrice(t *testing.T) {
	s, _, _, _ := newTestInvestments()
	h, err := s.CreateHolding(context.Background(), domain.CreateHolding{UserID: 1, AssetType: domain.CryptoAsset, Ticker: " eth ", Cost: 58000, CostCurrency: domain.USD})
	if err != nil {
		t.Fatal(err)
	}
	if h.Ticker != "ETH" || h.Quantity != 29000000 || h.Cost != 58000 || h.Comment != "количество оценено по рыночному курсу" {
		t.Fatalf("holding = %+v", h)
	}
	_, err = s.CreateHolding(context.Background(), domain.CreateHolding{UserID: 1, AssetType: domain.CryptoAsset, Ticker: "NOPE", Cost: 100})
	if !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("unknown ticker err = %v", err)
	}
	_, err = s.CreateHolding(context.Background(), domain.CreateHolding{UserID: 1, AssetType: domain.StockAsset, Ticker: "SBER", Cost: 100, CostCurrency: domain.USD})
	if !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("stock in USD err = %v", err)
	}
}

func TestPortfolioRefreshesAllUsersInOneBatch(t *testing.T) {
	s, repo, quotes, now := newTestInvestments()
	var logs strings.Builder
	s.WithLogger(slog.New(slog.NewTextHandler(&logs, nil)))
	repo.holdings = append(repo.holdings, []domain.Holding{
		{ID: 1, UserID: 1, AssetType: domain.CryptoAsset, Ticker: "ETH", Quantity: 50000000, Cost: 100000, CostCurrency: domain.USD},
		{ID: 2, UserID: 1, AssetType: domain.CryptoAsset, Ticker: "ETH", Quantity: 50000000, Cost: 80000, CostCurrency: domain.USD},
		{ID: 3, UserID: 2, AssetType: domain.CryptoAsset, Ticker: "ETH", Quantity: 100000000, Cost: 150000, CostCurrency: domain.USD},
		{ID: 4, UserID: 2, AssetType: domain.StockAsset, Ticker: "SBER", Quantity: 1000000000, Cost: 250000, CostCurrency: domain.RUB},
	}...)
	user := int64(1)
	portfolio, err := s.Portfolio(context.Background(), &user)
	if err != nil {
		t.Fatal(err)
	}
	if len(quotes.calls) != 1 || len(quotes.calls[0]) != 2 {
		t.Fatalf("quote calls = %v; want one batch with ETH and SBER", quotes.calls)
	}
	if len(portfolio.Positions) != 1 {
		t.Fatalf("positions = %+v", portfolio.Positions)
	}
	p := portfolio.Positions[0]
	if p.Quantity != 100000000 || p.Cost != 180000 || *p.Value != 200000 || *p.Profit != 20000 || *p.ValueRUB != 16000000 || len(p.Lots) != 2 {
		t.Fatalf("position = %+v", p)
	}
	other := int64(2)
	if _, err := s.Portfolio(context.Background(), &other); err != nil {
		t.Fatal(err)
	}
	if len(quotes.calls) != 1 {
		t.Fatalf("fresh prices were fetched again: %v", quotes.calls)
	}
	*now = now.Add(11 * time.Minute)
	if _, err := s.Portfolio(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if len(quotes.calls) != 2 {
		t.Fatalf("stale prices were not refreshed: %v", quotes.calls)
	}
	for _, field := range []string{"stale_ms=", "fetch_ms=", "save_ms=", "assets=2", "skipped=true", "holdings_ms=", "refresh_ms=", "prices_ms=", "valuation_ms=", "cost_ms="} {
		if !strings.Contains(logs.String(), field) {
			t.Errorf("refresh log has no %s: %s", field, logs.String())
		}
	}
}

func TestNetWorthSubtractsInvestmentsFromFreeCash(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	repo.holdings = []domain.Holding{{ID: 1, UserID: 1, AssetType: domain.CryptoAsset, Ticker: "ETH", Quantity: 50000000, Cost: 100000, CostCurrency: domain.USD}}
	repo.deposits = []domain.Deposit{{ID: 1, UserID: 1, Principal: 10000000, RateBP: 1200, OpenedAt: domain.Date{Time: time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC)}, Payout: domain.PayoutMonthly}}
	user := int64(1)
	worth, err := s.NetWorth(context.Background(), &user, domain.Summary{IncomeAmount: 30000000, ExpenseAmount: 5000000}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// $1000 при курсе 80 ₽/$ (160000 ₽ / 2000 $) = 80000 ₽; 0.5 ETH по 160000 ₽ = 80000 ₽.
	// Вклад 100000 ₽ под 12%: выплаты 19.09 (31 день) = 1019.17 ₽ и сегодня, 19.10 (30 дней) = 986.30 ₽.
	if worth.InvestedInAssets != 8000000 || worth.AssetsValue != 8000000 || worth.InvestedInDeposits != 10000000 {
		t.Fatalf("worth = %+v", worth)
	}
	if worth.DepositPaidOut != 101917+98630 || worth.DepositsValue != 10000000 {
		t.Fatalf("deposits = %+v", worth)
	}
	if worth.FreeCash != 30000000-5000000-8000000-10000000+101917+98630 || worth.Total != worth.FreeCash+worth.AssetsValue+worth.DepositsValue {
		t.Fatalf("totals = %+v", worth)
	}
}

func TestBudgetAndNetWorthForMonth(t *testing.T) {
	// Пример: заработал 100 000, потратил 50 000, 10 000 вложил в SBER, 40 000 осталось деньгами.
	s, repo, _, _ := newTestInvestments()
	october := time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)
	repo.holdings = []domain.Holding{
		{ID: 1, UserID: 1, AssetType: domain.StockAsset, Ticker: "SBER", Quantity: 40 * 100000000, Cost: 1000000, CostCurrency: domain.RUB, BoughtAt: domain.Date{Time: october}},
		{ID: 2, UserID: 1, AssetType: domain.StockAsset, Ticker: "SBER", Quantity: 100000000, Cost: 25000, CostCurrency: domain.RUB, BoughtAt: domain.Date{Time: october.AddDate(0, -1, 0)}},
	}
	user := int64(1)
	if _, err := s.Portfolio(context.Background(), &user); err != nil {
		t.Fatal(err)
	}
	from, to := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC)
	budget, err := s.Budget(context.Background(), &user, &from, &to, domain.Summary{IncomeAmount: 10000000, ExpenseAmount: 5000000})
	if err != nil {
		t.Fatal(err)
	}
	if budget.Saved != 5000000 || budget.InvestedInAssets != 1000000 || budget.InvestedInStocks != 1000000 || budget.InvestedInCrypto != 0 ||
		!budget.HasStocks || budget.HasCrypto || budget.FreeCash != 4000000 {
		t.Fatalf("budget = %+v", budget)
	}
	// Сентябрьская покупка в октябрьский бюджет не попала. Для капитала оставляем только октябрьскую:
	// акции подорожали до 300 ₽, 40 × 300 = 12 000 ₽, капитал = 40 000 + 12 000 = 52 000 ₽.
	repo.holdings = repo.holdings[:1]
	worth, err := s.NetWorth(context.Background(), &user, domain.Summary{IncomeAmount: 10000000, ExpenseAmount: 5000000}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if worth.FreeCash != 4000000 || worth.AssetsValue != 1200000 || worth.Total != 5200000 {
		t.Fatalf("net worth = %+v", worth)
	}
}

func TestNetWorthTreatsPreStartAssetsAsAlreadyOwned(t *testing.T) {
	// Старт 1 октября: 200 000 на картах, вклад 500 000 с марта и 0.5 ETH, купленный в 2025 году.
	// В октябре: доход 100 000, расходы 50 000, куплено SBER на 10 000.
	s, repo, _, _ := newTestInvestments()
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	if _, err := s.SetOpening(context.Background(), domain.Opening{UserID: 1, Cash: 20000000, StartedAt: domain.Date{Time: start}}); err != nil {
		t.Fatal(err)
	}

	repo.holdings = []domain.Holding{
		{ID: 1, UserID: 1, AssetType: domain.CryptoAsset, Ticker: "ETH", Quantity: 50000000, Cost: 50000, CostCurrency: domain.USD, BoughtAt: domain.Date{Time: time.Date(2025, 5, 1, 0, 0, 0, 0, time.UTC)}},
		{ID: 2, UserID: 1, AssetType: domain.StockAsset, Ticker: "SBER", Quantity: 40 * 100000000, Cost: 1000000, CostCurrency: domain.RUB, BoughtAt: domain.Date{Time: time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)}},
	}

	repo.deposits = []domain.Deposit{{ID: 1, UserID: 1, Principal: 50000000, RateBP: 1200, OpenedAt: domain.Date{Time: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)}, Payout: domain.PayoutMonthly, Capitalization: true}}
	user := int64(1)
	summary := domain.Summary{IncomeAmount: 10000000, ExpenseAmount: 5000000}
	worth, err := s.NetWorth(context.Background(), &user, summary, nil)
	if err != nil {
		t.Fatal(err)
	}
	if worth.OpeningCash != 20000000 || worth.InvestedInAssets != 1000000 || worth.InvestedInDeposits != 0 || worth.DepositPaidOut != 0 {
		t.Fatalf("worth = %+v", worth)
	}
	// Свободные: 200 000 + 100 000 − 50 000 − 10 000 = 240 000; ETH 80 000 + SBER 12 000; вклад с капитализацией.
	if worth.FreeCash != 24000000 || worth.AssetsValue != 8000000+1200000 || worth.CryptoValue != 8000000 || worth.StocksValue != 1200000 || worth.DepositsValue <= 50000000 {
		t.Fatalf("worth = %+v", worth)
	}
	from, to := start, time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC)
	budget, err := s.Budget(context.Background(), &user, &from, &to, summary)
	if err != nil {
		t.Fatal(err)
	}
	if budget.InvestedInAssets != 1000000 || budget.InvestedInDeposits != 0 || budget.FreeCash != 4000000 {
		t.Fatalf("budget = %+v", budget)
	}
}

func TestCreateHoldingWithoutCostUsesMarketValue(t *testing.T) {
	s, _, _, _ := newTestInvestments()
	h, err := s.CreateHolding(context.Background(), domain.CreateHolding{UserID: 1, AssetType: domain.CryptoAsset, Ticker: "ETH", Quantity: 208579800, CostCurrency: domain.USD, BoughtAt: time.Date(2024, 12, 12, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if h.Cost != 417160 || h.Quantity != 208579800 {
		t.Fatalf("holding = %+v", h)
	}
	if _, err := s.CreateHolding(context.Background(), domain.CreateHolding{UserID: 1, AssetType: domain.CryptoAsset, Ticker: "ETH"}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("empty holding err = %v", err)
	}
}

func TestCreateHoldingWithKnownCostDoesNotRequireMarketQuote(t *testing.T) {
	s, _, _, _ := newTestInvestments()
	s.quotes = nil
	boughtAt := time.Date(2026, 10, 18, 0, 0, 0, 0, time.UTC)
	h, err := s.CreateHolding(context.Background(), domain.CreateHolding{
		UserID: 1, AssetType: domain.CryptoAsset, Ticker: "ANTX", Quantity: 10157018,
		Cost: 842, CostCurrency: domain.USD, BoughtAt: boughtAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	if h.Cost != 842 || h.Quantity != 10157018 || !h.BoughtAt.Equal(boughtAt) {
		t.Fatalf("holding = %+v", h)
	}
}

func TestUpdateHoldingCurrencyRejectsUSDForStocks(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	repo.holdings = []domain.Holding{
		{ID: 1, UserID: 1, AssetType: domain.CryptoAsset, Ticker: "ETH", Quantity: 50000000, Cost: 100000, CostCurrency: domain.RUB},
		{ID: 2, UserID: 1, AssetType: domain.StockAsset, Ticker: "SBER", Quantity: 100000000, Cost: 29000, CostCurrency: domain.RUB},
	}
	user := int64(1)
	usd := domain.USD
	if _, err := s.UpdateHolding(context.Background(), 2, &user, domain.UpdateHolding{CostCurrency: &usd}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("stock in USD err = %v", err)
	}
	if _, err := s.UpdateHolding(context.Background(), 1, &user, domain.UpdateHolding{CostCurrency: &usd}); errors.Is(err, domain.ErrValidation) {
		t.Fatalf("crypto in USD rejected: %v", err)
	}
}

func TestNetWorthConvertsUSDCostAtPurchaseDateRate(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	rates := &fixedRates{}
	s.WithRates(rates)
	repo.holdings = []domain.Holding{{ID: 1, UserID: 1, AssetType: domain.CryptoAsset, Ticker: "ETH", Quantity: 50000000, Cost: 100000, CostCurrency: domain.USD, BoughtAt: domain.Date{Time: time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC)}}}
	user := int64(1)
	worth, err := s.NetWorth(context.Background(), &user, domain.Summary{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if worth.InvestedInAssets != 10327070 || worth.AssetsValue != 8000000 {
		t.Fatalf("worth = %+v; want $1000 at 103.2707 ₽", worth)
	}
	if len(rates.dates) != 1 || rates.dates[0] != "USD 2026-10-19" {
		t.Fatalf("rate requests = %v", rates.dates)
	}
}

func TestBudgetCountsDepositPayoutsInPeriodButNotFutureOnes(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	repo.deposits = []domain.Deposit{
		{ID: 1, UserID: 1, Principal: 10000000, RateBP: 1200, OpenedAt: domain.Date{Time: time.Date(2026, 8, 5, 0, 0, 0, 0, time.UTC)}, Payout: domain.PayoutMonthly},
		{ID: 2, UserID: 1, Principal: 5000000, RateBP: 1200, OpenedAt: domain.Date{Time: time.Date(2026, 9, 25, 0, 0, 0, 0, time.UTC)}, Payout: domain.PayoutMonthly},
	}
	user := int64(1)
	month := func(m time.Month) (*time.Time, *time.Time) {
		from := time.Date(2026, m, 1, 0, 0, 0, 0, time.UTC)
		to := from.AddDate(0, 1, -1)
		return &from, &to
	}
	from, to := month(time.September)
	september, err := s.Budget(context.Background(), &user, from, to, domain.Summary{IncomeAmount: 10000000})
	if err != nil {
		t.Fatal(err)
	}
	if september.DepositPaidOut != 101917 || september.InvestedInDeposits != 5000000 || september.FreeCash != 10000000-5000000+101917 {
		t.Fatalf("september = %+v", september)
	}
	if september.IncomeAmount != 10000000+101917 || september.Saved != 10000000+101917 {
		t.Fatalf("september income = %v, saved = %v; want recorded income plus paid interest", september.IncomeAmount, september.Saved)
	}
	rows, _, err := s.InvestmentResults(context.Background(), &user, from, to)
	if err != nil || len(rows) != 1 || rows[0].Amount != 101917 || rows[0].Category != string(domain.Deposits) {
		t.Fatalf("interest rows = %+v, err = %v", rows, err)
	}
	from, to = month(time.October)
	october, err := s.Budget(context.Background(), &user, from, to, domain.Summary{})
	if err != nil {
		t.Fatal(err)
	}
	if october.DepositPaidOut != 98630 {
		t.Fatalf("october = %+v; want only the 5 October payout, not the future 25 October one", october)
	}
}

func TestCreateHoldingAsksBeforeRepeatingWithinThreeMinutes(t *testing.T) {
	s, _, _, now := newTestInvestments()
	in := domain.CreateHolding{UserID: 1, AssetType: domain.CryptoAsset, Ticker: "ETH", Quantity: 208579800, CostCurrency: domain.USD, BoughtAt: time.Date(2024, 12, 12, 0, 0, 0, 0, time.UTC)}
	if _, err := s.CreateHolding(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateHolding(context.Background(), in); !errors.Is(err, domain.ErrDuplicate) {
		t.Fatalf("repeat err = %v", err)
	}
	in.AllowDuplicate = true
	if _, err := s.CreateHolding(context.Background(), in); err != nil {
		t.Fatalf("confirmed repeat err = %v", err)
	}
	in.AllowDuplicate = false
	*now = now.Add(4 * time.Minute)
	if _, err := s.CreateHolding(context.Background(), in); err != nil {
		t.Fatalf("repeat after window err = %v", err)
	}
}

func TestCreateHoldingFromCurrentValueAndProfitWithUnknownDate(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	repo.openings = []domain.Opening{{UserID: 1, StartedAt: domain.Date{Time: time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC)}}}
	h, err := s.CreateHolding(context.Background(), domain.CreateHolding{UserID: 1, AssetType: domain.CryptoAsset, Ticker: "ETH", CostCurrency: domain.USD, CurrentValue: 57510, Profit: 1368, DateUnknown: true})
	if err != nil {
		t.Fatal(err)
	}
	if h.Quantity != 28755000 || h.Cost != 56142 || !h.BoughtAt.Equal(time.Date(2026, 10, 18, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("holding = %+v; want 0.28755 ETH ($575.10 at $2000), cost $561.42, bought before start", h)
	}
	if got := repo.holdings[0].Comment; got != "дата покупки неизвестна, куплено до начала учёта" {
		t.Fatalf("comment = %q", got)
	}
	loss, err := s.CreateHolding(context.Background(), domain.CreateHolding{UserID: 1, AssetType: domain.CryptoAsset, Ticker: "ETH", CostCurrency: domain.USD, CurrentValue: 95935, Profit: -13894, DateUnknown: true, AllowDuplicate: true})
	if err != nil || loss.Cost != 109829 {
		t.Fatalf("loss holding = %+v, err = %v; want cost $1098.29", loss, err)
	}
}

func TestCurrentPriceFallsBackToStoredPriceWhenProviderFails(t *testing.T) {
	s, repo, quotes, now := newTestInvestments()
	asset := domain.Asset{Type: domain.CryptoAsset, Ticker: "ETH"}
	if err := repo.UpsertPrices(context.Background(), []domain.AssetPrice{{Asset: asset, Currency: domain.USD, Price: 190000000000, UpdatedAt: now.Add(-3 * time.Hour)}}); err != nil {
		t.Fatal(err)
	}
	quotes.fail = true
	price, err := s.currentPrice(context.Background(), asset, domain.USD)
	if err != nil || price != 190000000000 {
		t.Fatalf("price = %d, err = %v; want stored price", price, err)
	}
	if _, err := s.currentPrice(context.Background(), domain.Asset{Type: domain.CryptoAsset, Ticker: "SOL"}, domain.USD); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("unknown asset without provider err = %v", err)
	}
}

func TestPortfolioKeepsStalePricesUntilQuotesRecover(t *testing.T) {
	s, repo, quotes, now := newTestInvestments()
	repo.holdings = []domain.Holding{{ID: 1, UserID: 1, AssetType: domain.CryptoAsset, Ticker: "ETH", Quantity: 50000000, Cost: 100000, CostCurrency: domain.USD}}
	user := int64(1)
	quotes.fail = true
	for attempt := range 2 {
		portfolio, err := s.Portfolio(context.Background(), &user)
		if err != nil || !portfolio.StalePrices || portfolio.Warning == "" {
			t.Fatalf("attempt %d: portfolio = %+v, err = %v; want stale prices", attempt, portfolio, err)
		}
	}
	if len(quotes.calls) != 1 {
		t.Fatalf("quote calls = %d; retry within a minute must not hit the provider", len(quotes.calls))
	}
	quotes.fail = false
	*now = now.Add(time.Minute)
	portfolio, err := s.Portfolio(context.Background(), &user)
	if err != nil || portfolio.StalePrices || portfolio.Warning != "" {
		t.Fatalf("portfolio = %+v, err = %v; want fresh prices", portfolio, err)
	}
}

func TestPortfolioWarnsOnlyForOwnStalePricesAfterRefreshTimeout(t *testing.T) {
	ctx := context.Background()
	s, repo, quotes, now := newTestInvestments()
	fresh := domain.Asset{Type: domain.CryptoAsset, Ticker: "ETH"}
	stale := domain.Asset{Type: domain.StockAsset, Ticker: "SBER"}
	repo.holdings = []domain.Holding{
		{ID: 1, UserID: 1, AssetType: fresh.Type, Ticker: fresh.Ticker, Quantity: 100000000, Cost: 10000, CostCurrency: domain.RUB},
		{ID: 2, UserID: 2, AssetType: stale.Type, Ticker: stale.Ticker, Quantity: 100000000, Cost: 10000, CostCurrency: domain.RUB},
	}
	const saved domain.Price = 30000000000
	if err := repo.UpsertPrices(ctx, []domain.AssetPrice{
		{Asset: fresh, Currency: domain.RUB, Price: 16000000000000, UpdatedAt: *now},
		{Asset: stale, Currency: domain.RUB, Price: saved, UpdatedAt: now.Add(-time.Hour)},
	}); err != nil {
		t.Fatal(err)
	}
	quotes.err = context.DeadlineExceeded
	first, second := int64(1), int64(2)
	p, err := s.Portfolio(ctx, &first)
	if err != nil || p.StalePrices || p.Warning != "" {
		t.Fatalf("fresh portfolio warned about another user's prices: stale=%t warning=%q err=%v", p.StalePrices, p.Warning, err)
	}
	p, err = s.Portfolio(ctx, &second)
	if err != nil || !p.StalePrices || p.Warning != "Не удалось обновить часть котировок, показаны последние сохранённые цены" {
		t.Fatalf("stale portfolio lacks advisory: stale=%t warning=%q err=%v", p.StalePrices, p.Warning, err)
	}
	if len(p.Positions) != 1 || p.Positions[0].Price == nil || *p.Positions[0].Price != saved {
		t.Fatal("saved price not shown")
	}
	if len(quotes.calls) != 1 || len(quotes.calls[0]) != 1 || quotes.calls[0][0] != stale {
		t.Fatalf("only the unrelated stale asset should have reached the provider: %v", quotes.calls)
	}
}

func TestPortfolioIgnoresRefreshCanceledByCaller(t *testing.T) {
	s, repo, quotes, _ := newTestInvestments()
	repo.holdings = []domain.Holding{{ID: 1, UserID: 1, AssetType: domain.CryptoAsset, Ticker: "ETH", Quantity: 50000000, Cost: 100000, CostCurrency: domain.USD}}
	user := int64(1)
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	quotes.fail = true
	if _, err := s.Portfolio(canceled, &user); err != nil {
		t.Fatal(err)
	}
	quotes.fail = false
	portfolio, err := s.Portfolio(context.Background(), &user)
	if err != nil || portfolio.StalePrices || portfolio.Warning != "" || len(quotes.calls) != 2 {
		t.Fatalf("portfolio = %+v, err = %v, calls = %d; canceled refresh must not be remembered", portfolio, err, len(quotes.calls))
	}
}

func TestCreateHoldingFromQuantityAndLoss(t *testing.T) {
	s, _, _, _ := newTestInvestments()
	h, err := s.CreateHolding(context.Background(), domain.CreateHolding{UserID: 1, AssetType: domain.CryptoAsset, Ticker: "ETH", CostCurrency: domain.USD, Quantity: 50000000, Profit: -1134, DateUnknown: true})
	if err != nil || h.Cost != 101134 {
		t.Fatalf("holding = %+v, err = %v; want cost $1011.34 (value $1000 + loss $11.34)", h, err)
	}
}

type gelRates struct{}

func (gelRates) Rate(context.Context, string, time.Time) (domain.Price, error) {
	return 3188760000, nil
}

func TestSetOpeningConvertsCurrencyAndKeepsStartDate(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	s.WithRates(gelRates{})
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	repo.openings = []domain.Opening{{UserID: 1, StartedAt: domain.Date{Time: start}}}
	opening, err := s.SetOpening(context.Background(), domain.Opening{UserID: 1, Cash: 21132, Currency: "gel"})
	if err != nil {
		t.Fatal(err)
	}
	if opening.Cash != 673849 || !opening.StartedAt.Equal(start) {
		t.Fatalf("opening = %+v; want 211.32 GEL × 31.8876 = 6738.49 ₽ and the old start date", opening)
	}
}

func TestPreStartFlagKeepsOldAssetsOutOfInvestments(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	start := time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC)
	repo.openings = []domain.Opening{{UserID: 1, StartedAt: domain.Date{Time: start}}}
	repo.holdings = []domain.Holding{{ID: 1, UserID: 1, AssetType: domain.CryptoAsset, Ticker: "ETH", Quantity: 50000000, Cost: 100000, CostCurrency: domain.USD, BoughtAt: domain.Date{Time: start}, PreStart: true}}
	repo.deposits = []domain.Deposit{
		{ID: 1, UserID: 1, Principal: 46000000, RateBP: 1400, OpenedAt: domain.Date{Time: time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC)}, Payout: domain.PayoutMonthly, PreStart: true},
		{ID: 2, UserID: 1, Principal: 10000000, RateBP: 1400, OpenedAt: domain.Date{Time: time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC)}, Payout: domain.PayoutMonthly},
	}
	user := int64(1)
	worth, err := s.NetWorth(context.Background(), &user, domain.Summary{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if worth.InvestedInAssets != 0 || worth.InvestedInDeposits != 10000000 {
		t.Fatalf("worth = %+v; want only the unflagged new deposit counted as invested", worth)
	}
	from, to := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC)
	budget, err := s.Budget(context.Background(), &user, &from, &to, domain.Summary{})
	if err != nil || budget.InvestedInAssets != 0 || budget.InvestedInDeposits != 10000000 {
		t.Fatalf("budget = %+v, err = %v", budget, err)
	}
}

func TestDepositWithUnknownOpenDateIsPreStartAndCanBeUpdated(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	view, err := s.CreateDeposit(context.Background(), domain.CreateDeposit{UserID: 1, Principal: 22000000, RateBP: 1400, OpenedUnknown: true})
	if err != nil {
		t.Fatal(err)
	}
	if view.Comment != "дата открытия неизвестна, проценты считаются с даты записи" {
		t.Fatalf("deposit = %+v", view.Deposit)
	}
	repo.deposits = []domain.Deposit{{ID: 7, UserID: 1, Principal: 22000000, RateBP: 1400, OpenedAt: domain.Date{Time: time.Date(2026, 10, 20, 0, 0, 0, 0, time.UTC)}, Payout: domain.PayoutMonthly}}
	bank, pre := "  Bank of Georgia ", true
	updated, err := s.UpdateDeposit(context.Background(), 7, nil, domain.UpdateDeposit{Bank: &bank, PreStart: &pre})
	if err != nil || updated.Bank != "Bank of Georgia" || !updated.PreStart {
		t.Fatalf("updated = %+v, err = %v", updated.Deposit, err)
	}
	if _, err := s.UpdateDeposit(context.Background(), 7, nil, domain.UpdateDeposit{}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("empty update err = %v", err)
	}
}

type datedGELRates struct{}

func (datedGELRates) Rate(_ context.Context, _ string, date time.Time) (domain.Price, error) {
	if date.Before(time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)) {
		return 3230480000, nil
	}
	return 3188760000, nil
}

func TestDepositInForeignCurrencyIsStoredAsIsAndValuedAtCurrentRate(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	s.WithRates(datedGELRates{})
	term := 3
	view, err := s.CreateDeposit(context.Background(), domain.CreateDeposit{UserID: 1, Bank: "Bank of Georgia", Principal: 300000, Currency: "gel", RateBP: 885, OpenedAt: time.Date(2026, 8, 15, 0, 0, 0, 0, time.UTC), TermMonths: &term, Payout: domain.PayoutAtEnd})
	if err != nil {
		t.Fatal(err)
	}
	if view.Principal != 300000 || view.Currency != "GEL" || view.ValueRUB == nil {
		t.Fatalf("deposit = %+v", view)
	}
	if want := domain.ConvertAt(view.State.Balance+view.State.AccruedInterest, 3188760000); *view.ValueRUB != want {
		t.Fatalf("value = %v; want %v at today's rate", *view.ValueRUB, want)
	}
	repo.deposits = []domain.Deposit{view.Deposit}
	user := int64(1)
	worth, err := s.NetWorth(context.Background(), &user, domain.Summary{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if worth.InvestedInDeposits != 9691440 || worth.DepositsValue != *view.ValueRUB {
		t.Fatalf("worth = %+v; want 3000 GEL invested at 32.3048 and valued at 31.8876", worth)
	}
}

func TestCreateDepositUsesMaturityDate(t *testing.T) {
	s, _, _, _ := newTestInvestments()
	six := 6
	maturity := time.Date(2026, 10, 22, 0, 0, 0, 0, time.UTC)
	view, err := s.CreateDeposit(context.Background(), domain.CreateDeposit{UserID: 1, Principal: 46000000, RateBP: 1400, TermMonths: &six, MaturityAt: &maturity, Payout: domain.PayoutMonthly})
	if err != nil || !view.OpenedAt.Equal(time.Date(2026, 4, 22, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("opened = %v, err = %v; want 2026-04-22", view.OpenedAt, err)
	}
	end := time.Date(2026, 10, 27, 0, 0, 0, 0, time.UTC)
	view, err = s.CreateDeposit(context.Background(), domain.CreateDeposit{UserID: 1, Principal: 268103290, RateBP: 1300, OpenedAt: time.Date(2026, 7, 27, 0, 0, 0, 0, time.UTC), MaturityAt: &end, Payout: domain.PayoutMonthly, AllowDuplicate: true})
	if err != nil || view.TermMonths == nil || *view.TermMonths != 3 {
		t.Fatalf("term = %v, err = %v; want 3 months", view.TermMonths, err)
	}
	odd := time.Date(2026, 10, 30, 0, 0, 0, 0, time.UTC)
	view, err = s.CreateDeposit(context.Background(), domain.CreateDeposit{UserID: 1, Principal: 100, RateBP: 1300, OpenedAt: time.Date(2026, 7, 27, 0, 0, 0, 0, time.UTC), MaturityAt: &odd, AllowDuplicate: true})
	if err != nil || view.TermDays == nil || *view.TermDays != 95 || view.TermMonths != nil {
		t.Fatalf("non-whole months view = %+v, err = %v", view, err)
	}
}

type fixedRates struct{ dates []string }

func (f *fixedRates) Rate(_ context.Context, currency string, date time.Time) (domain.Price, error) {
	f.dates = append(f.dates, currency+" "+date.Format("2006-01-02"))
	return 10327070000, nil
}

type stubDebts struct {
	starts  map[int64]time.Time
	balance domain.DebtBalance
}

func (d *stubDebts) Balance(_ context.Context, userID int64, start time.Time) (domain.DebtBalance, error) {
	d.starts[userID] = start
	return d.balance, nil
}

func TestNetWorthCountsDebts(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	start := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	repo.openings = []domain.Opening{{UserID: 1, Cash: 1000000, StartedAt: domain.Date{Time: start}}}
	debts := &stubDebts{starts: map[int64]time.Time{}, balance: domain.DebtBalance{OwedToMe: 300000, IOwe: 200000, CashShift: -100000}}
	s.WithDebts(debts)
	user := int64(1)
	worth, err := s.NetWorth(context.Background(), &user, domain.Summary{IncomeAmount: 500000}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !debts.starts[1].Equal(start) {
		t.Fatalf("balance asked from %v", debts.starts[1])
	}
	if worth.FreeCash != 1000000+500000-100000 || worth.DebtsOwedToMe != 300000 || worth.DebtsIOwe != 200000 || worth.Total != worth.FreeCash+300000-200000 {
		t.Fatalf("worth = %+v", worth)
	}
}

func TestClosingPreStartDepositReturnsPrincipalToFreeCash(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	opened := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	closed := time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC)
	started := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	repo.openings = []domain.Opening{{UserID: 1, Cash: 20000000, StartedAt: domain.Date{Time: started}}}
	repo.deposits = []domain.Deposit{{
		ID: 1, UserID: 1, Principal: 50000000, RateBP: 1200, OpenedAt: domain.Date{Time: opened},
		Payout: domain.PayoutMonthly, PreStart: true,
	}}
	userID := int64(1)
	closedDeposit, err := s.CloseDeposit(context.Background(), 1, &userID)
	if err != nil || closedDeposit.ClosedAt == nil || !closedDeposit.ClosedAt.Equal(closed) {
		t.Fatalf("closed deposit = %+v, err = %v", closedDeposit, err)
	}
	if _, err := s.CloseDeposit(context.Background(), 1, &userID); !errors.Is(err, domain.ErrDepositNotFound) {
		t.Fatalf("second close err = %v; want already-closed deposit to be rejected", err)
	}
	worth, err := s.NetWorth(context.Background(), &userID, domain.Summary{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if worth.FreeCash <= 20000000 || worth.DepositsValue != 0 || worth.InvestedInDeposits != 0 || worth.DepositReturned != 50000000 {
		t.Fatalf("closed pre-start deposit disappeared instead of returning to cash: %+v", worth)
	}
}

func TestClosingTrackedDepositReturnsPrincipalExactlyOnce(t *testing.T) {
	s, repo, _, _ := newTestInvestments()
	opened := time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)
	closed := time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC)
	repo.deposits = []domain.Deposit{{
		ID: 1, UserID: 1, Principal: 10000000, RateBP: 1200, OpenedAt: domain.Date{Time: opened},
		Payout: domain.PayoutMonthly,
	}}
	userID := int64(1)
	if _, err := s.CloseDeposit(context.Background(), 1, &userID); err != nil {
		t.Fatal(err)
	}
	worth, err := s.NetWorth(context.Background(), &userID, domain.Summary{IncomeAmount: 30000000}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if worth.FreeCash <= 30000000 || worth.InvestedInDeposits != 10000000 || worth.DepositReturned != 10000000 || worth.DepositsValue != 0 {
		t.Fatalf("closed tracked deposit was not returned to free cash: %+v", worth)
	}
	from, to := opened, closed
	monthly, err := s.Budget(context.Background(), &userID, &from, &to, domain.Summary{})
	if err != nil {
		t.Fatal(err)
	}
	if monthly.DepositReturned != 10000000 || monthly.FreeCash <= 0 {
		t.Fatalf("budget did not reflect returned deposit principal: %+v", monthly)
	}
}

func (r *memoryInvestments) AddDepositEvent(_ context.Context, in domain.CreateDepositEvent, validators ...func(domain.Deposit) error) (domain.DepositEvent, error) {
	for i := range r.deposits {
		if r.deposits[i].ID == in.DepositID && r.deposits[i].UserID == in.UserID {
			for _, validate := range validators {
				if err := validate(r.deposits[i]); err != nil {
					return domain.DepositEvent{}, err
				}
			}
			r.events++
			e := domain.DepositEvent{ID: r.events, DepositID: in.DepositID, Kind: in.Kind, Amount: in.Amount, RateBP: in.RateBP, HappenedAt: domain.Date{Time: in.HappenedAt}}
			r.deposits[i].Events = append(r.deposits[i].Events, e)
			return e, nil
		}
	}
	return domain.DepositEvent{}, domain.ErrDepositNotFound
}

func (r *memoryInvestments) DeleteDepositEvent(_ context.Context, id int64, userID *int64, validators ...func(domain.Deposit, domain.DepositEvent) error) (domain.DepositEvent, error) {
	for i := range r.deposits {
		if userID != nil && r.deposits[i].UserID != *userID {
			continue
		}
		for j, e := range r.deposits[i].Events {
			if e.ID == id {
				events := append([]domain.DepositEvent(nil), r.deposits[i].Events[:j]...)
				events = append(events, r.deposits[i].Events[j+1:]...)
				current := r.deposits[i]
				current.Events = events
				for _, validate := range validators {
					if err := validate(current, e); err != nil {
						return domain.DepositEvent{}, err
					}
				}
				r.deposits[i].Events = events
				return e, nil
			}
		}
	}
	return domain.DepositEvent{}, domain.ErrDepositNotFound
}

func TestCreateHoldingOfGuessedType(t *testing.T) {
	tests := []struct {
		name     string
		ticker   string
		currency domain.Currency
		want     domain.AssetType
		wantErr  string
	}{
		{"usd buys crypto", "ETH", domain.USD, domain.CryptoAsset, ""},
		{"rub known crypto", "eth", domain.RUB, domain.CryptoAsset, ""},
		{"rub xstock", "SBERx", domain.RUB, domain.CryptoAsset, "не найден на CoinGecko"},
		{"rub stock", "SBER", domain.RUB, domain.StockAsset, ""},
		{"unknown keeps first error", "NOPE", domain.RUB, "", "не найден на Мосбирже"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s, _, quotes, _ := newTestInvestments()
			h, err := s.CreateHoldingOfGuessedType(context.Background(), domain.CreateHolding{UserID: 1, Ticker: tc.ticker, Quantity: 100000000, Cost: 1000, CostCurrency: tc.currency})
			if tc.wantErr != "" {
				if !errors.Is(err, domain.ErrValidation) || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil || h.AssetType != tc.want {
				t.Fatalf("holding = %+v, err = %v, want %s; calls = %v", h, err, tc.want, quotes.calls)
			}
		})
	}
}

func TestBudgetMovesOriginalCurrency(t *testing.T) {
	october := time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)
	from, to := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name             string
		holdings         []domain.Holding
		sales            []domain.HoldingSale
		wantKind         domain.CapitalMoveKind
		wantAmount       domain.Money
		wantOrigAmount   domain.Money
		wantOrigCurrency domain.Currency
		wantTitle        string
	}{
		{
			name: "usd crypto purchase keeps original dollar amount",
			holdings: []domain.Holding{
				{ID: 1, UserID: 1, AssetType: domain.CryptoAsset, Ticker: "NVDAX", Quantity: 30000000, Cost: 3000, CostCurrency: domain.USD, BoughtAt: domain.Date{Time: october}},
			},
			wantKind:         domain.MoveCrypto,
			wantAmount:       240000,
			wantOrigAmount:   3000,
			wantOrigCurrency: domain.USD,
			wantTitle:        "NVDAX",
		},
		{
			name: "rub stock purchase leaves original currency empty",
			holdings: []domain.Holding{
				{ID: 1, UserID: 1, AssetType: domain.StockAsset, Ticker: "SBER", Quantity: 1000000000, Cost: 100000, CostCurrency: domain.RUB, BoughtAt: domain.Date{Time: october}},
			},
			wantKind:   domain.MoveStocks,
			wantAmount: 100000,
			wantTitle:  "SBER",
		},
		{
			name: "usd crypto sale keeps original dollar proceeds",
			holdings: []domain.Holding{
				{ID: 1, UserID: 1, AssetType: domain.CryptoAsset, Ticker: "NVDAX", Quantity: 15000000, Cost: 1500, CostCurrency: domain.USD, BoughtAt: domain.Date{Time: october.AddDate(0, -1, 0)}, PreStart: true},
			},
			sales: []domain.HoldingSale{
				{ID: 1, UserID: 1, AssetType: domain.CryptoAsset, Ticker: "NVDAX", Quantity: 15000000, Proceeds: 4000, Currency: domain.USD, SoldAt: domain.Date{Time: october}},
			},
			wantKind:         domain.MoveSold,
			wantAmount:       320000,
			wantOrigAmount:   4000,
			wantOrigCurrency: domain.USD,
			wantTitle:        "NVDAX",
		},
		{
			name: "rub stock sale leaves original currency empty",
			holdings: []domain.Holding{
				{ID: 1, UserID: 1, AssetType: domain.StockAsset, Ticker: "SBER", Quantity: 500000000, Cost: 100000, CostCurrency: domain.RUB, BoughtAt: domain.Date{Time: october.AddDate(0, -1, 0)}, PreStart: true},
			},
			sales: []domain.HoldingSale{
				{ID: 1, UserID: 1, AssetType: domain.StockAsset, Ticker: "SBER", Quantity: 500000000, Proceeds: 120000, Currency: domain.RUB, SoldAt: domain.Date{Time: october}},
			},
			wantKind:   domain.MoveSold,
			wantAmount: 120000,
			wantTitle:  "SBER",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s, repo, _, now := newTestInvestments()
			nvdax := domain.Asset{Type: domain.CryptoAsset, Ticker: "NVDAX"}
			repo.prices = map[domain.Asset]map[domain.Currency]domain.AssetPrice{
				nvdax: {
					domain.USD: {Asset: nvdax, Currency: domain.USD, Price: 10000000000, UpdatedAt: *now},
					domain.RUB: {Asset: nvdax, Currency: domain.RUB, Price: 800000000000, UpdatedAt: *now},
				},
			}
			repo.holdings = tc.holdings
			repo.sales = tc.sales
			user := int64(1)
			got, err := s.Budget(context.Background(), &user, &from, &to, domain.Summary{})
			if err != nil {
				t.Fatal(err)
			}
			var found *domain.CapitalMove
			for i := range got.Moves {
				if got.Moves[i].Kind == tc.wantKind {
					found = &got.Moves[i]
					break
				}
			}
			if found == nil {
				t.Fatalf("moves = %+v; want kind %s", got.Moves, tc.wantKind)
			}
			if found.Amount != tc.wantAmount || found.OriginalAmount != tc.wantOrigAmount || found.OriginalCurrency != tc.wantOrigCurrency || found.Title != tc.wantTitle {
				t.Fatalf("move = %+v; want amount=%d origAmount=%d origCurrency=%q title=%q", *found, tc.wantAmount, tc.wantOrigAmount, tc.wantOrigCurrency, tc.wantTitle)
			}
		})
	}
}

func TestWarmCryptoQuotesMakesNextPortfolioReadUseFreshCache(t *testing.T) {
	warm, repo, quotes, now := newTestInvestments()
	repo.holdings = []domain.Holding{
		{ID: 1, UserID: 1, AssetType: domain.CryptoAsset, Ticker: "ETH", Quantity: 100000000, Cost: 100000, CostCurrency: domain.USD},
		{ID: 2, UserID: 2, AssetType: domain.StockAsset, Ticker: "SBER", Quantity: 100000000, Cost: 100000, CostCurrency: domain.RUB},
	}
	ctx := context.Background()
	for step := 0; step < 2; step++ {
		if err := warm.WarmCryptoQuotes(ctx, 5*time.Minute); err != nil {
			t.Fatal(err)
		}
		*now = now.Add(5 * time.Minute)
	}
	if len(quotes.calls) != 2 {
		t.Fatalf("warm calls = %v", quotes.calls)
	}
	for _, assets := range quotes.calls {
		if len(assets) != 1 || assets[0].Ticker != "ETH" {
			t.Fatalf("warm fetched non-crypto: %v", assets)
		}
	}
	repo.holdings = repo.holdings[:1]
	web := New(repo, quotes, 10*time.Minute, time.UTC)
	web.now = func() time.Time { return *now }
	user := int64(1)
	p, err := web.Portfolio(ctx, &user)
	if err != nil || len(p.Positions) != 1 || p.Positions[0].Price == nil || len(quotes.calls) != 2 {
		t.Fatalf("opening fetched again or lost price: positions=%v calls=%v err=%v", p.Positions, quotes.calls, err)
	}
	*now = now.Add(6 * time.Minute)
	p, err = web.Portfolio(ctx, &user)
	if err != nil || len(p.Positions) != 1 || p.Positions[0].Price == nil || len(quotes.calls) != 3 {
		t.Fatalf("cold fallback: positions=%v calls=%v err=%v", p.Positions, quotes.calls, err)
	}
}

type delayedQuotes struct {
	started chan struct{}
	result  chan []domain.AssetPrice
}

func (d delayedQuotes) Fetch(ctx context.Context, _ []domain.Asset) ([]domain.AssetPrice, error) {
	close(d.started)
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case result := <-d.result:
		return result, nil
	}
}

func TestCachedPortfolioDoesNotWaitForMarketProvider(t *testing.T) {
	s, repo, _, now := newTestInvestments()
	asset := domain.Asset{Type: domain.StockAsset, Ticker: "SBER"}
	repo.holdings = []domain.Holding{
		{ID: 1, UserID: 1, AssetType: asset.Type, Ticker: asset.Ticker, Quantity: 100000000, Cost: 10000, CostCurrency: domain.RUB},
		{ID: 2, UserID: 2, AssetType: asset.Type, Ticker: asset.Ticker, Quantity: 200000000, Cost: 10000, CostCurrency: domain.RUB},
	}
	saved := domain.AssetPrice{Asset: asset, Currency: domain.RUB, Price: 30000000000, UpdatedAt: now.Add(-11 * time.Minute)}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := repo.UpsertPrices(ctx, []domain.AssetPrice{saved}); err != nil {
		t.Fatal(err)
	}
	provider := delayedQuotes{started: make(chan struct{}), result: make(chan []domain.AssetPrice, 1)}
	s.quotes = provider
	user := int64(1)
	type outcome struct {
		p   domain.Portfolio
		err error
	}
	live := make(chan outcome, 1)
	go func() {
		p, err := s.Portfolio(ctx, &user)
		live <- outcome{p, err}
	}()
	select {
	case <-provider.started:
	case <-ctx.Done():
		t.Fatal("refresh never reached provider")
	}
	cached := make(chan outcome, 1)
	go func() {
		p, err := s.CachedPortfolio(ctx, &user)
		cached <- outcome{p, err}
	}()
	select {
	case got := <-cached:
		if got.err != nil || len(got.p.Positions) != 1 || !got.p.StalePrices || got.p.Warning != "" || got.p.Positions[0].Price == nil || *got.p.Positions[0].Price != saved.Price {
			t.Fatalf("cache = %+v, err = %v", got.p, got.err)
		}
	case <-ctx.Done():
		t.Fatal("cached read waited for the external provider")
	}
	provider.result <- []domain.AssetPrice{{Asset: asset, Currency: domain.RUB, Price: 31000000000, UpdatedAt: *now}}
	got := <-live
	if got.err != nil || got.p.StalePrices || len(got.p.Positions) != 1 || got.p.Positions[0].Price == nil || *got.p.Positions[0].Price != 31000000000 {
		t.Fatalf("refresh = %+v, err = %v", got.p, got.err)
	}
}

func TestCachedPortfolioMarksColdAndFreshQuotes(t *testing.T) {
	s, repo, quotes, now := newTestInvestments()
	asset := domain.Asset{Type: domain.CryptoAsset, Ticker: "ETH"}
	repo.holdings = []domain.Holding{{ID: 1, UserID: 1, AssetType: asset.Type, Ticker: asset.Ticker, Quantity: 100000000, Cost: 10000, CostCurrency: domain.USD}}
	user := int64(1)
	ctx := context.Background()
	p, err := s.CachedPortfolio(ctx, &user)
	if err != nil || !p.StalePrices || p.Positions[0].Price != nil || len(quotes.calls) != 0 {
		t.Fatalf("cold snapshot = %+v, err = %v; no provider requests are expected", p, err)
	}
	prices := []domain.AssetPrice{
		{Asset: asset, Currency: domain.USD, Price: 200000000000, UpdatedAt: now.Add(-5 * time.Minute)},
		{Asset: asset, Currency: domain.RUB, Price: 16000000000000, UpdatedAt: now.Add(-5 * time.Minute)},
	}
	if err := repo.UpsertPrices(ctx, prices); err != nil {
		t.Fatal(err)
	}
	p, err = s.CachedPortfolio(ctx, &user)
	if err != nil || p.StalePrices || p.Positions[0].ValueRUB == nil || len(quotes.calls) != 0 {
		t.Fatalf("fresh snapshot = %+v, err = %v; no provider requests are expected", p, err)
	}
}
