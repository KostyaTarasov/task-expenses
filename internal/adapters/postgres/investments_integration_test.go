//go:build integration

package postgres

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestPostgresDayDepositTermsAndOwnership(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	p, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	user, other := time.Now().UnixNano(), time.Now().UnixNano()+1
	for _, id := range []int64{user, other} {
		if err := p.UpsertUser(ctx, id, "day deposit"); err != nil {
			t.Fatal(err)
		}
	}
	days, months := 14, 1
	opened := time.Date(2026, 10, 22, 0, 0, 0, 0, time.UTC)
	input := domain.CreateDeposit{UserID: user, Bank: "Яндекс Банк", Principal: 10000000, RateBP: 1400, Currency: "RUB", OpenedAt: opened, TermDays: &days, Payout: domain.PayoutAtEnd}
	d, err := p.CreateDeposit(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := p.DeleteDeposit(context.Background(), d.ID, &user); err != nil {
			t.Error(err)
		}
	})
	if d.TermDays == nil || *d.TermDays != 14 || d.TermMonths != nil || d.MaturityAt() == nil || !d.MaturityAt().Equal(opened.AddDate(0, 0, 14)) {
		t.Fatalf("day term was lost: %+v", d)
	}
	if _, err := p.UpdateDeposit(ctx, d.ID, &other, domain.UpdateDeposit{TermMonths: &months}); !errors.Is(err, domain.ErrDepositNotFound) {
		t.Fatalf("other user updated deposit: %v", err)
	}
	if list, err := p.ListDeposits(ctx, &other); err != nil || len(list) != 0 {
		t.Fatalf("other user's deposits=%+v err=%v", list, err)
	}
	changed, err := p.UpdateDeposit(ctx, d.ID, &user, domain.UpdateDeposit{TermMonths: &months})
	if err != nil || changed.TermDays != nil || changed.TermMonths == nil || *changed.TermMonths != 1 {
		t.Fatalf("month replacement=%+v err=%v", changed, err)
	}
	changed, err = p.UpdateDeposit(ctx, d.ID, &user, domain.UpdateDeposit{TermDays: &days})
	if err != nil || changed.TermMonths != nil || changed.TermDays == nil || *changed.TermDays != 14 {
		t.Fatalf("day replacement=%+v err=%v", changed, err)
	}
	input.TermMonths = &months
	if _, err := p.CreateDeposit(ctx, input); err == nil {
		t.Fatal("database accepted both day and month terms")
	}
	input.TermMonths = nil
	zero := 0
	input.TermDays = &zero
	if _, err := p.CreateDeposit(ctx, input); err == nil {
		t.Fatal("database accepted an empty day term")
	}
	list, err := p.ListDeposits(ctx, &user)
	if err != nil || len(list) != 1 || list[0].TermDays == nil || *list[0].TermDays != 14 || list[0].Principal != 10000000 {
		t.Fatalf("stored deposits=%+v err=%v", list, err)
	}
}

func TestPostgresInvestmentsScopedByUser(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	p, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	stamp := time.Now().UnixNano()
	first, second := stamp, stamp+1
	for _, id := range []int64{first, second} {
		if err := p.UpsertUser(ctx, id, "investor"); err != nil {
			t.Fatal(err)
		}
	}
	bought := time.Date(2024, 12, 12, 0, 0, 0, 0, time.UTC)
	h, err := p.CreateHolding(ctx, domain.CreateHolding{UserID: first, AssetType: domain.CryptoAsset, Ticker: "ETH", Quantity: 208579800, Cost: 400000, CostCurrency: domain.USD, BoughtAt: bought, PreStart: true})
	if err != nil || !h.PreStart {
		t.Fatalf("holding = %+v, err = %v", h, err)
	}
	if _, err := p.DeleteHolding(ctx, h.ID, &second); !errors.Is(err, domain.ErrHoldingNotFound) {
		t.Fatalf("other user deleted holding: %v", err)
	}
	rub := domain.RUB
	cost := domain.Money(30000000)
	updated, err := p.UpdateHolding(ctx, h.ID, &first, domain.UpdateHolding{Cost: &cost, CostCurrency: &rub})
	if err != nil || updated.CostCurrency != domain.RUB || updated.Cost != cost || !updated.BoughtAt.Equal(bought) {
		t.Fatalf("updated = %+v, err = %v", updated, err)
	}
	if list, err := p.ListHoldings(ctx, &second); err != nil || len(list) != 0 {
		t.Fatalf("second user holdings = %+v, err = %v", list, err)
	}

	asset := domain.Asset{Type: domain.CryptoAsset, Ticker: "ETH"}
	stale, err := p.StaleAssets(ctx, time.Now().Add(time.Hour))
	if err != nil || !containsAsset(stale, asset) {
		t.Fatalf("stale = %+v, err = %v", stale, err)
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	if err := p.UpsertPrices(ctx, []domain.AssetPrice{
		{Asset: asset, Currency: domain.RUB, Price: 16000000000000, UpdatedAt: now},
		{Asset: asset, Currency: domain.USD, Price: 200000000000, UpdatedAt: now},
	}); err != nil {
		t.Fatal(err)
	}
	if err := p.UpsertPrices(ctx, []domain.AssetPrice{{Asset: asset, Currency: domain.RUB, Price: 17000000000000, UpdatedAt: now}}); err != nil {
		t.Fatal(err)
	}
	prices, err := p.ListPrices(ctx, []domain.Asset{asset})
	if err != nil || len(prices) != 2 {
		t.Fatalf("prices = %+v, err = %v", prices, err)
	}
	for _, price := range prices {
		if price.Currency == domain.RUB && price.Price != 17000000000000 {
			t.Fatalf("upsert did not overwrite RUB price: %+v", price)
		}
	}
	if stale, err := p.StaleAssets(ctx, now.Add(-time.Minute)); err != nil || containsAsset(stale, asset) {
		t.Fatalf("fresh asset reported stale: %+v, err = %v", stale, err)
	}

	term := 6
	d, err := p.CreateDeposit(ctx, domain.CreateDeposit{UserID: first, Bank: "Банк", Principal: 30000000, RateBP: 1800, OpenedAt: bought, TermMonths: &term, Payout: domain.PayoutMonthly})
	if err != nil || d.TermMonths == nil || *d.TermMonths != 6 {
		t.Fatalf("deposit = %+v, err = %v", d, err)
	}
	if list, err := p.ListDeposits(ctx, &second); err != nil || len(list) != 0 {
		t.Fatalf("second user deposits = %+v, err = %v", list, err)
	}
	if d.Currency != "RUB" {
		t.Fatalf("default currency = %q", d.Currency)
	}
	bank, pre, rate := "Bank of Georgia", true, 1400
	if _, err := p.UpdateDeposit(ctx, d.ID, &second, domain.UpdateDeposit{Bank: &bank}); !errors.Is(err, domain.ErrDepositNotFound) {
		t.Fatalf("other user updated deposit: %v", err)
	}
	changed, err := p.UpdateDeposit(ctx, d.ID, &first, domain.UpdateDeposit{Bank: &bank, PreStart: &pre, RateBP: &rate, Currency: "GEL"})
	if err != nil || changed.Bank != bank || !changed.PreStart || changed.RateBP != 1400 || changed.Principal != 30000000 || changed.Currency != "GEL" {
		t.Fatalf("changed = %+v, err = %v", changed, err)
	}
	closedAt := time.Date(2026, 10, 20, 0, 0, 0, 0, time.UTC)
	if _, err := p.CloseDeposit(ctx, d.ID, &second, closedAt); !errors.Is(err, domain.ErrDepositNotFound) {
		t.Fatalf("other user closed deposit: %v", err)
	}
	closed, err := p.CloseDeposit(ctx, d.ID, &first, closedAt)
	if err != nil || closed.ClosedAt == nil || !closed.ClosedAt.Equal(closedAt) {
		t.Fatalf("closed deposit = %+v, err = %v", closed, err)
	}
	list, err := p.ListDeposits(ctx, &first)
	if err != nil || len(list) != 1 || list[0].ClosedAt == nil {
		t.Fatalf("closed deposit history = %+v, err = %v", list, err)
	}

	started := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	if before, err := p.ListOpenings(ctx, &first); err != nil || len(before) != 1 || before[0].Set {
		t.Fatalf("opening before it is set = %+v, err = %v", before, err)
	}
	set, err := p.SetOpening(ctx, domain.Opening{UserID: first, Cash: 20000000, StartedAt: domain.Date{Time: started}})
	if err != nil || !set.Set {
		t.Fatalf("set opening = %+v, err = %v", set, err)
	}
	openings, err := p.ListOpenings(ctx, &first)
	if err != nil || len(openings) != 1 || openings[0].Cash != 20000000 || !openings[0].StartedAt.Equal(started) || !openings[0].Set {
		t.Fatalf("openings = %+v, err = %v", openings, err)
	}
	if defaults, err := p.ListOpenings(ctx, &second); err != nil || len(defaults) != 1 || defaults[0].StartedAt.IsZero() || defaults[0].Set {
		t.Fatalf("default opening = %+v, err = %v", defaults, err)
	}

	if _, err := p.DeleteDeposit(ctx, d.ID, &first); err != nil {
		t.Fatal(err)
	}
	if _, err := p.DeleteHolding(ctx, h.ID, &first); err != nil {
		t.Fatal(err)
	}
}

func containsAsset(assets []domain.Asset, want domain.Asset) bool {
	for _, asset := range assets {
		if asset == want {
			return true
		}
	}
	return false
}

func TestMoveHoldingsIsAtomicAcrossOwnersAndAccounts(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	p, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	user, other := time.Now().UnixNano(), time.Now().UnixNano()+1
	if err := p.UpsertUser(ctx, user, "batch owner"); err != nil {
		t.Fatal(err)
	}
	if err := p.UpsertUser(ctx, other, "other owner"); err != nil {
		t.Fatal(err)
	}
	account, err := p.CreateAccount(ctx, domain.CreateAccount{UserID: user, Name: "Batch", Currency: "RUB", OpenedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	ids := []int64{}
	for _, owner := range []int64{user, user, other} {
		record, err := p.CreateHolding(ctx, domain.CreateHolding{UserID: owner, AssetType: domain.CryptoAsset, Ticker: "ETH", Quantity: 100000000, Cost: 10000, CostCurrency: domain.RUB, BoughtAt: time.Now()})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, record.ID)
	}
	if err := p.MoveHoldings(ctx, ids, user, account.ID); err == nil {
		t.Fatal("other owner's holding accepted")
	}
	holdings, err := p.ListHoldings(ctx, &user)
	if err != nil {
		t.Fatal(err)
	}
	for _, holding := range holdings {
		if holding.AccountID != nil {
			t.Fatal("partial movement")
		}
	}
	if err := p.MoveHoldings(ctx, ids[:2], user, account.ID); err != nil {
		t.Fatal(err)
	}
	holdings, err = p.ListHoldings(ctx, &user)
	if err != nil {
		t.Fatal(err)
	}
	for _, holding := range holdings {
		if holding.AccountID == nil || *holding.AccountID != account.ID {
			t.Fatal("missing batch movement")
		}
	}
}

func TestPostgresDailyPriceMatchesExactDay(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	p, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	asset := domain.Asset{Type: domain.FXAsset, Ticker: "T" + time.Now().Format("150405.000000")}
	t.Cleanup(func() {
		if err := p.DeleteDailyPrices(context.Background(), asset); err != nil {
			t.Error(err)
		}
	})
	day := time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC)
	if err := p.UpsertDailyPrices(ctx, []domain.DailyPrice{{Asset: asset, Currency: domain.RUB, Day: domain.Date{Time: day}, Price: 30_2000_0000}}); err != nil {
		t.Fatal(err)
	}
	if price, ok, err := p.DailyPrice(ctx, asset, domain.RUB, day); err != nil || !ok || price != 30_2000_0000 {
		t.Fatalf("saved day = %v %v %v", price, ok, err)
	}
	if price, ok, err := p.DailyPrice(ctx, asset, domain.RUB, day.AddDate(0, 0, 1)); err != nil || ok || price != 0 {
		t.Fatalf("next day = %v %v %v", price, ok, err)
	}
}
