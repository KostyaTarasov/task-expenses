package invest

import (
	"context"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type memoryHistory struct{ prices []domain.DailyPrice }

func (m *memoryHistory) DailyPriceRanges(context.Context) ([]domain.DailyPriceRange, error) {
	ranges := map[[3]string]*domain.DailyPriceRange{}
	var out []domain.DailyPriceRange
	for _, p := range m.prices {
		key := [3]string{string(p.Type), p.Ticker, string(p.Currency)}
		r := ranges[key]
		if r == nil {
			r = &domain.DailyPriceRange{Asset: p.Asset, Currency: p.Currency, First: p.Day, Last: p.Day}
			ranges[key] = r
		}
		if p.Day.Before(r.First.Time) {
			r.First = p.Day
		}
		if p.Day.After(r.Last.Time) {
			r.Last = p.Day
		}
	}
	for _, r := range ranges {
		out = append(out, *r)
	}
	return out, nil
}

func (m *memoryHistory) DeleteDailyPrices(_ context.Context, asset domain.Asset) error {
	kept := m.prices[:0]
	for _, p := range m.prices {
		if p.Asset != asset {
			kept = append(kept, p)
		}
	}
	m.prices = kept
	return nil
}

func (m *memoryHistory) UpsertDailyPrices(_ context.Context, prices []domain.DailyPrice) error {
	m.prices = append(m.prices, prices...)
	return nil
}

func (m *memoryHistory) ListDailyPrices(_ context.Context, assets []domain.Asset, currency domain.Currency, from time.Time) ([]domain.DailyPrice, error) {
	var out []domain.DailyPrice
	for day := from; !day.After(from.AddDate(0, 1, 0)); day = day.AddDate(0, 0, 1) {
		for _, p := range m.prices {
			if p.Currency == currency && p.Day.Equal(day) {
				for _, asset := range assets {
					if asset == p.Asset {
						out = append(out, p)
					}
				}
			}
		}
	}
	return out, nil
}

type fakeHistorySource struct {
	calls     int
	rateCalls int
	prices    map[string]domain.Price
}

func (f *fakeHistorySource) RateHistory(_ context.Context, asset domain.Asset, from, to time.Time) ([]domain.DailyPrice, error) {
	f.rateCalls++
	var out []domain.DailyPrice
	for day := from; !day.After(to); day = day.AddDate(0, 0, 1) {
		out = append(out, domain.DailyPrice{Asset: asset, Currency: domain.RUB, Day: domain.Date{Time: day}, Price: 10327070000})
	}
	return out, nil
}

func (f *fakeHistorySource) History(_ context.Context, asset domain.Asset, from, to time.Time) ([]domain.DailyPrice, error) {
	f.calls++
	var out []domain.DailyPrice
	for day := from; !day.After(to); day = day.AddDate(0, 0, 1) {
		out = append(out, domain.DailyPrice{Asset: asset, Currency: nativeCurrency(asset), Day: domain.Date{Time: day}, Price: f.prices[asset.Ticker]})
	}
	return out, nil
}

func TestPortfolioHistoryValuesHeldLotsByDailyPrices(t *testing.T) {
	s, repo, _, now := newTestInvestments()
	*now = time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	s.WithRates(&fixedRates{})
	day := func(d int) time.Time { return time.Date(2026, 10, d, 0, 0, 0, 0, time.UTC) }
	btc, sber := domain.Asset{Type: domain.CryptoAsset, Ticker: "BTC"}, domain.Asset{Type: domain.StockAsset, Ticker: "SBER"}
	repo.holdings = []domain.Holding{
		{ID: 1, UserID: 1, AssetType: btc.Type, Ticker: btc.Ticker, Quantity: 50000000, Cost: 3000000, CostCurrency: domain.USD, BoughtAt: domain.Date{Time: day(27)}},
		{ID: 2, UserID: 1, AssetType: sber.Type, Ticker: sber.Ticker, Quantity: 1000000000, Cost: 300000, CostCurrency: domain.RUB, BoughtAt: domain.Date{Time: day(28)}},
		{ID: 3, UserID: 2, AssetType: btc.Type, Ticker: btc.Ticker, Quantity: 100000000, Cost: 1, CostCurrency: domain.USD, BoughtAt: domain.Date{Time: day(1)}},
	}
	history := &memoryHistory{}
	source := &fakeHistorySource{prices: map[string]domain.Price{"BTC": 6000000000000, "SBER": 30000000000}}
	s.WithPriceHistory(history, source)
	ctx := context.Background()
	if err := s.SyncPriceHistory(ctx); err != nil {
		t.Fatal(err)
	}
	calls := source.calls
	rateCalls := source.rateCalls
	if err := s.SyncPriceHistory(ctx); err != nil || source.calls != calls || rateCalls != 1 || source.rateCalls != 1 {
		t.Fatalf("second sync must not ask the source again: %d -> %d, %v", calls, source.calls, err)
	}
	repo.prices = map[domain.Asset]map[domain.Currency]domain.AssetPrice{btc: {domain.USD: {Asset: btc, Currency: domain.USD, Price: 7000000000000}}}

	user := int64(1)
	rub, err := s.PortfolioHistory(ctx, &user, domain.Asset{}, domain.RUB)
	if err != nil {
		t.Fatal(err)
	}
	if len(rub.Points) != 4 || rub.Points[0].Date.String() != "2026-10-27" || rub.Points[3].Date.String() != "2026-10-30" || rub.Points[3].Value != 361447450+300000 {
		t.Fatalf("rub points = %+v", rub.Points)
	}
	if rub.Points[0].Value != 309812100 || rub.Points[0].Invested != 309812100 || rub.Points[1].Value != 309812100+300000 || rub.Points[1].Invested != 309812100+300000 {
		t.Fatalf("rub values = %+v", rub.Points)
	}
	usd, err := s.PortfolioHistory(ctx, &user, btc, domain.USD)
	if err != nil {
		t.Fatal(err)
	}
	if len(usd.Points) != 4 || usd.Points[3].Date.String() != "2026-10-30" || usd.Points[3].Value != 3500000 || usd.Points[3].Invested != 3000000 || usd.Points[0].Value != 3000000 || usd.Points[3].Price != 7000000000000 || rub.Points[3].Price != 0 {
		t.Fatalf("usd points = %+v", usd.Points)
	}
	if len(usd.TradePrices) != 1 || usd.TradePrices["buy-1"] != 6000000000000 || len(rub.TradePrices) != 0 {
		t.Fatalf("unexpected USD or aggregate trade prices: %v / %v", usd.TradePrices, rub.TradePrices)
	}
	rubAsset, err := s.PortfolioHistory(ctx, &user, btc, domain.RUB)
	if err != nil || rubAsset.TradePrices["buy-1"] != 619624200000000 {
		t.Fatalf("converted trade prices = %v, %v", rubAsset.TradePrices, err)
	}
	if _, err := s.PortfolioHistory(ctx, &user, domain.Asset{}, "EUR"); err == nil {
		t.Fatal("unknown currency accepted")
	}
}

func TestPortfolioHistorySkipsDaysWithStaleRate(t *testing.T) {
	s, repo, _, now := newTestInvestments()
	*now = time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	s.WithRates(&fixedRates{})
	day := func(d int) domain.Date { return domain.Date{Time: time.Date(2026, 10, d, 0, 0, 0, 0, time.UTC)} }
	btc := domain.Asset{Type: domain.CryptoAsset, Ticker: "BTC"}
	repo.holdings = []domain.Holding{{ID: 1, UserID: 1, AssetType: btc.Type, Ticker: btc.Ticker, Quantity: 100000000, Cost: 100, CostCurrency: domain.USD, BoughtAt: day(1)}}
	history := &memoryHistory{prices: []domain.DailyPrice{{Asset: usdRate, Currency: domain.RUB, Day: day(1), Price: 10000000000}}}
	for d := 1; d <= 29; d++ {
		history.prices = append(history.prices, domain.DailyPrice{Asset: btc, Currency: domain.USD, Day: day(d), Price: 100000000})
	}
	s.WithPriceHistory(history, &fakeHistorySource{})
	user := int64(1)
	rub, err := s.PortfolioHistory(context.Background(), &user, btc, domain.RUB)
	if err != nil {
		t.Fatal(err)
	}
	if len(rub.Points) != rateLead+1 || rub.Points[rateLead].Date != day(1+rateLead) || rub.Points[0].Value != 10000 {
		t.Fatalf("rub points = %+v", rub.Points)
	}
}

func TestSyncPriceHistoryRejectsHistoryOfAnotherCoin(t *testing.T) {
	s, repo, _, now := newTestInvestments()
	*now = time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	meme := domain.Asset{Type: domain.CryptoAsset, Ticker: "BITCOIN"}
	repo.holdings = []domain.Holding{{ID: 1, UserID: 1, AssetType: meme.Type, Ticker: meme.Ticker, Quantity: 1, Cost: 1, CostCurrency: domain.USD, BoughtAt: domain.Date{Time: time.Date(2026, 10, 27, 0, 0, 0, 0, time.UTC)}}}
	repo.prices = map[domain.Asset]map[domain.Currency]domain.AssetPrice{meme: {domain.USD: {Asset: meme, Currency: domain.USD, Price: 1385657}}}
	history := &memoryHistory{prices: []domain.DailyPrice{{Asset: meme, Currency: domain.USD, Day: domain.Date{Time: time.Date(2026, 10, 29, 0, 0, 0, 0, time.UTC)}, Price: 8015409000000}}}
	source := &fakeHistorySource{prices: map[string]domain.Price{"BITCOIN": 8015409000000}}
	s.WithPriceHistory(history, source)
	if err := s.SyncPriceHistory(context.Background()); err == nil {
		t.Fatal("history of another coin accepted")
	}
	for _, price := range history.prices {
		if price.Asset == meme {
			t.Fatalf("foreign history kept: %+v", price)
		}
	}
	source.prices["BITCOIN"] = 1400000
	if err := s.SyncPriceHistory(context.Background()); err != nil {
		t.Fatal(err)
	}
	reloaded := 0
	for _, price := range history.prices {
		if price.Asset == meme {
			reloaded++
		}
	}
	if reloaded != 3 {
		t.Fatalf("history not reloaded from the first purchase: %d prices", reloaded)
	}
}

type marketCapHistoryFixture struct {
	fakeHistorySource
	prices []domain.DailyPrice
	from   time.Time
}

func (*marketCapHistoryFixture) UsesCoinMarketCap() bool { return true }

func (f *marketCapHistoryFixture) MarketCapHistory(_ context.Context, _ []domain.Asset, from, _ time.Time) ([]domain.DailyPrice, error) {
	f.from = from
	return f.prices, nil
}

func TestMarketCapChartKeepsOldHistoryAndOnlyAddsPricesInMemory(t *testing.T) {
	s, _, _, _ := newTestInvestments()
	asset := domain.Asset{Type: domain.CryptoAsset, Ticker: "BTC"}
	first := utcDay(s.today()).AddDate(0, 0, -3)
	next := first.AddDate(0, 0, 1)
	old := domain.DailyPrice{Asset: asset, Currency: domain.USD, Day: domain.Date{Time: first}, Price: 10}
	added := domain.DailyPrice{Asset: asset, Currency: domain.USD, Day: domain.Date{Time: next}, Price: 20}
	changed := old
	changed.Price = 30
	repo := &memoryHistory{prices: []domain.DailyPrice{old}}
	source := &marketCapHistoryFixture{prices: []domain.DailyPrice{changed, added}}
	s.WithPriceHistory(repo, source)
	walk := historyWalk{series: map[domain.Asset][]domain.DailyPrice{asset: {old}}}
	s.addMarketCapHistory(context.Background(), &walk, []domain.Asset{asset}, first)
	if !source.from.Equal(next) || len(walk.series[asset]) != 2 || walk.series[asset][0].Price != old.Price || walk.series[asset][1].Price != added.Price {
		t.Fatalf("запрошено с %v; график: %v", source.from, walk.series[asset])
	}
	if len(repo.prices) != 1 || repo.prices[0] != old {
		t.Fatalf("постоянная история изменилась: %v", repo.prices)
	}
}
