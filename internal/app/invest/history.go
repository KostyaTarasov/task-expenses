package invest

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type PriceHistoryRepository interface {
	DailyPriceRanges(context.Context) ([]domain.DailyPriceRange, error)
	UpsertDailyPrices(context.Context, []domain.DailyPrice) error
	ListDailyPrices(context.Context, []domain.Asset, domain.Currency, time.Time) ([]domain.DailyPrice, error)
}

type PriceHistorySource interface {
	History(context.Context, domain.Asset, time.Time, time.Time) ([]domain.DailyPrice, error)
}

func (s *Service) WithPriceHistory(repo PriceHistoryRepository, source PriceHistorySource) *Service {
	s.history, s.historySource = repo, source
	return s
}

func nativeCurrency(asset domain.Asset) domain.Currency {
	if asset.Type == domain.StockAsset {
		return domain.RUB
	}
	return domain.USD
}

func utcDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func (s *Service) SyncPriceHistory(ctx context.Context) error {
	if s.history == nil || s.historySource == nil {
		return nil
	}
	holdings, err := s.repo.ListHoldings(ctx, nil)
	if err != nil {
		return err
	}
	first := map[domain.Asset]time.Time{}
	for _, holding := range holdings {
		asset := domain.Asset{Type: holding.AssetType, Ticker: holding.Ticker}
		day := utcDay(holding.BoughtAt.Time)
		if known, ok := first[asset]; !ok || day.Before(known) {
			first[asset] = day
		}
	}
	saved, err := s.history.DailyPriceRanges(ctx)
	if err != nil {
		return err
	}
	ranges := map[rangeKey]domain.DailyPriceRange{}
	for _, r := range saved {
		ranges[rangeKey{r.Asset, r.Currency}] = r
	}
	assets := make([]domain.Asset, 0, len(first))
	for asset := range first {
		assets = append(assets, asset)
	}
	sort.Slice(assets, func(i, j int) bool {
		return assets[i].Type+domain.AssetType(assets[i].Ticker) < assets[j].Type+domain.AssetType(assets[j].Ticker)
	})
	yesterday := utcDay(s.today()).AddDate(0, 0, -1)
	var errs []error
	for _, asset := range assets {
		load := func(from, to time.Time) ([]domain.DailyPrice, error) {
			return s.historySource.History(ctx, asset, from, to)
		}
		if err := s.syncWindows(ctx, asset, nativeCurrency(asset), first[asset], yesterday, ranges, 0, load); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", asset.Ticker, err))
		}
	}
	for _, asset := range assets {
		if nativeCurrency(asset) != domain.USD {
			continue
		}
		convert := func(from, to time.Time) ([]domain.DailyPrice, error) {
			usd, err := s.history.ListDailyPrices(ctx, []domain.Asset{asset}, domain.USD, from)
			if err != nil {
				return nil, err
			}
			var window []domain.DailyPrice
			for _, price := range usd {
				if !utcDay(price.Day.Time).After(to) {
					window = append(window, price)
				}
			}
			return s.rublePrices(ctx, window)
		}
		if err := s.syncWindows(ctx, asset, domain.RUB, first[asset], yesterday, ranges, rubleChunkDays, convert); err != nil {
			errs = append(errs, fmt.Errorf("%s в рублях: %w", asset.Ticker, err))
		}
	}
	return errors.Join(errs...)
}

type rangeKey struct {
	asset    domain.Asset
	currency domain.Currency
}

const rubleChunkDays = 30

func (s *Service) syncWindows(ctx context.Context, asset domain.Asset, currency domain.Currency, start, end time.Time, ranges map[rangeKey]domain.DailyPriceRange, chunk int, load func(from, to time.Time) ([]domain.DailyPrice, error)) error {
	windows := [][2]time.Time{{start, end}}
	if r, ok := ranges[rangeKey{asset, currency}]; ok {
		windows = [][2]time.Time{{utcDay(r.Last.Time).AddDate(0, 0, 1), end}}
		if start.Before(utcDay(r.First.Time)) {
			windows = append(windows, [2]time.Time{start, utcDay(r.First.Time).AddDate(0, 0, -1)})
		}
	}
	var errs []error
	for _, window := range windows {
		for from := window[0]; !from.After(window[1]); {
			to := window[1]
			if chunk > 0 && from.AddDate(0, 0, chunk-1).Before(to) {
				to = from.AddDate(0, 0, chunk-1)
			}
			prices, err := load(from, to)
			if err != nil {
				errs = append(errs, err)
			}
			if len(prices) > 0 {
				if saveErr := s.history.UpsertDailyPrices(ctx, prices); saveErr != nil {
					return saveErr
				}
				if s.logger != nil {
					s.logger.Info("сохранена история цен", "asset", asset.Ticker, "currency", currency, "from", from.Format(domain.DateLayout), "to", to.Format(domain.DateLayout), "prices", len(prices))
				}
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil && chunk > 0 {
				return errors.Join(errs...)
			}
			from = to.AddDate(0, 0, 1)
		}
	}
	return errors.Join(errs...)
}

const rateWorkers = 5

func (s *Service) rublePrices(ctx context.Context, prices []domain.DailyPrice) ([]domain.DailyPrice, error) {
	if s.rates == nil {
		return nil, nil
	}
	converted := make([]*domain.DailyPrice, len(prices))
	failures := make([]error, len(prices))
	slots := make(chan struct{}, rateWorkers)
	var wg sync.WaitGroup
	for i, price := range prices {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; wg.Done() }()
			rate, err := s.rates.Rate(ctx, string(domain.USD), price.Day.Time)
			if err != nil {
				failures[i] = err
				return
			}
			converted[i] = &domain.DailyPrice{Asset: price.Asset, Currency: domain.RUB, Day: price.Day, Price: domain.ConvertPrice(price.Price, rate)}
		}()
	}
	wg.Wait()
	rubles := make([]domain.DailyPrice, 0, len(prices))
	var failed []error
	for i, price := range converted {
		if price != nil {
			rubles = append(rubles, *price)
		} else if failures[i] != nil {
			failed = append(failed, failures[i])
		}
	}
	if len(failed) > 0 {
		return rubles, fmt.Errorf("нет курса ЦБ для %d из %d дней: %w", len(failed), len(prices), failed[0])
	}
	return rubles, ctx.Err()
}

func (s *Service) PortfolioHistory(ctx context.Context, userID *int64, filter domain.Asset, currency domain.Currency) (domain.PortfolioHistory, error) {
	if !currency.Valid() {
		return domain.PortfolioHistory{}, fmt.Errorf("%w: валюта графика — RUB или USD", domain.ErrValidation)
	}
	if userID != nil && *userID <= 0 {
		return domain.PortfolioHistory{}, fmt.Errorf("%w: некорректный user_id", domain.ErrValidation)
	}
	result := domain.PortfolioHistory{Currency: currency, Points: []domain.PortfolioPoint{}}
	if s.history == nil {
		return result, fmt.Errorf("%w: история цен не подключена", domain.ErrValidation)
	}
	all, err := s.repo.ListHoldings(ctx, userID)
	if err != nil {
		return result, err
	}
	var lots []domain.Holding
	for _, holding := range all {
		if (filter.Type == "" || holding.AssetType == filter.Type) && (filter.Ticker == "" || holding.Ticker == filter.Ticker) {
			lots = append(lots, holding)
		}
	}
	if len(lots) == 0 {
		return result, nil
	}
	sort.SliceStable(lots, func(i, j int) bool { return lots[i].BoughtAt.Before(lots[j].BoughtAt.Time) })
	start, today := utcDay(lots[0].BoughtAt.Time), utcDay(s.today())
	seen := map[domain.Asset]bool{}
	var assets []domain.Asset
	for _, lot := range lots {
		asset := domain.Asset{Type: lot.AssetType, Ticker: lot.Ticker}
		if !seen[asset] {
			seen[asset] = true
			assets = append(assets, asset)
		}
	}
	daily, err := s.history.ListDailyPrices(ctx, assets, currency, start)
	if err != nil {
		return result, err
	}
	series := map[domain.Asset][]domain.DailyPrice{}
	for _, price := range daily {
		series[price.Asset] = append(series[price.Asset], price)
	}
	live, err := s.repo.ListPrices(ctx, assets)
	if err != nil {
		return result, err
	}
	for _, price := range live {
		if price.Currency == currency {
			series[price.Asset] = append(series[price.Asset], domain.DailyPrice{Asset: price.Asset, Currency: currency, Day: domain.Date{Time: today}, Price: price.Price})
		}
	}
	costs := make([]domain.Money, len(lots))
	for i, lot := range lots {
		cost, ok := s.costIn(ctx, lot, currency)
		if !ok {
			result.Warning = "Для части покупок нет курса ЦБ на день покупки, вложенное посчитано по сегодняшнему курсу"
		}
		costs[i] = cost
	}
	quantity := map[domain.Asset]domain.Quantity{}
	current := map[domain.Asset]domain.Price{}
	known := map[domain.Asset]bool{}
	position := map[domain.Asset]int{}
	var invested domain.Money
	next := 0
	for day := start; !day.After(today); day = day.AddDate(0, 0, 1) {
		for next < len(lots) && !utcDay(lots[next].BoughtAt.Time).After(day) {
			quantity[domain.Asset{Type: lots[next].AssetType, Ticker: lots[next].Ticker}] += lots[next].Quantity
			invested += costs[next]
			next++
		}
		complete := true
		var value domain.Money
		for asset, held := range quantity {
			prices := series[asset]
			for position[asset] < len(prices) && !utcDay(prices[position[asset]].Day.Time).After(day) {
				current[asset], known[asset] = prices[position[asset]].Price, true
				position[asset]++
			}
			if !known[asset] {
				complete = false
				break
			}
			value += domain.Value(held, current[asset])
		}
		if complete {
			result.Points = append(result.Points, domain.PortfolioPoint{Date: domain.Date{Time: day}, Value: value, Invested: invested})
		}
	}
	if len(result.Points) == 0 {
		result.Warning = "История цен ещё загружается, загляните позже"
	}
	return result, nil
}

func (s *Service) costIn(ctx context.Context, lot domain.Holding, currency domain.Currency) (domain.Money, bool) {
	if lot.CostCurrency == currency {
		return lot.Cost, true
	}
	if s.rates == nil {
		return lot.Cost, false
	}
	exact := true
	rate, err := s.rates.Rate(ctx, string(domain.USD), lot.BoughtAt.Time)
	if err != nil {
		exact = false
		if rate, err = s.rates.Rate(ctx, string(domain.USD), s.today()); err != nil {
			return lot.Cost, false
		}
	}
	if currency == domain.RUB {
		return domain.ConvertAt(lot.Cost, rate), exact
	}
	return domain.DivideAt(lot.Cost, rate), exact
}
