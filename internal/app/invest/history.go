package invest

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type PriceHistoryRepository interface {
	DailyPriceRanges(context.Context) ([]domain.DailyPriceRange, error)
	UpsertDailyPrices(context.Context, []domain.DailyPrice) error
	ListDailyPrices(context.Context, []domain.Asset, domain.Currency, time.Time) ([]domain.DailyPrice, error)
	DeleteDailyPrices(context.Context, domain.Asset) error
}

type PriceHistorySource interface {
	History(context.Context, domain.Asset, time.Time, time.Time) ([]domain.DailyPrice, error)
	RateHistory(context.Context, domain.Asset, time.Time, time.Time) ([]domain.DailyPrice, error)
}

var usdRate = domain.Asset{Type: "fx", Ticker: string(domain.USD)}

const rateLead = 10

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

type rangeKey struct {
	asset    domain.Asset
	currency domain.Currency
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
	var earliest time.Time
	for _, holding := range holdings {
		asset := domain.Asset{Type: holding.AssetType, Ticker: holding.Ticker}
		day := utcDay(holding.BoughtAt.Time)
		if known, ok := first[asset]; !ok || day.Before(known) {
			first[asset] = day
		}
		if earliest.IsZero() || day.Before(earliest) {
			earliest = day
		}
	}
	if earliest.IsZero() {
		return nil
	}
	saved, err := s.history.DailyPriceRanges(ctx)
	if err != nil {
		return err
	}
	ranges := map[rangeKey]domain.DailyPriceRange{}
	for _, r := range saved {
		ranges[rangeKey{r.Asset, r.Currency}] = r
	}
	today := utcDay(s.today())
	var errs []error
	loadRates := func(from, to time.Time) ([]domain.DailyPrice, error) {
		return s.historySource.RateHistory(ctx, usdRate, from, to)
	}
	if err := s.syncWindows(ctx, usdRate, domain.RUB, earliest.AddDate(0, 0, -rateLead), today, ranges, loadRates); err != nil {
		errs = append(errs, fmt.Errorf("курс доллара: %w", err))
	}
	assets := make([]domain.Asset, 0, len(first))
	for asset := range first {
		assets = append(assets, asset)
	}
	sort.Slice(assets, func(i, j int) bool {
		return assets[i].Type+domain.AssetType(assets[i].Ticker) < assets[j].Type+domain.AssetType(assets[j].Ticker)
	})
	yesterday := today.AddDate(0, 0, -1)
	live, err := s.repo.ListPrices(ctx, assets)
	if err != nil {
		return err
	}
	current := map[domain.Asset]domain.Price{}
	for _, price := range live {
		if price.Currency == nativeCurrency(price.Asset) {
			current[price.Asset] = price.Price
		}
	}
	for _, asset := range assets {
		if err := s.dropForeignHistory(ctx, asset, current[asset], ranges); err != nil {
			return err
		}
		load := func(from, to time.Time) ([]domain.DailyPrice, error) {
			prices, err := s.historySource.History(ctx, asset, from, to)
			if now, ok := current[asset]; ok && len(prices) > 0 && mismatched(prices[len(prices)-1].Price, now) {
				return nil, fmt.Errorf("история не совпадает с текущей ценой: %s против %s, похоже, это другая монета с тем же тикером", prices[len(prices)-1].Price, now)
			}
			return prices, err
		}
		if err := s.syncWindows(ctx, asset, nativeCurrency(asset), first[asset], yesterday, ranges, load); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", asset.Ticker, err))
		}
	}
	return errors.Join(errs...)
}

func (s *Service) dropForeignHistory(ctx context.Context, asset domain.Asset, current domain.Price, ranges map[rangeKey]domain.DailyPriceRange) error {
	native := nativeCurrency(asset)
	saved, ok := ranges[rangeKey{asset, native}]
	if !ok || current <= 0 {
		return nil
	}
	last, err := s.history.ListDailyPrices(ctx, []domain.Asset{asset}, native, utcDay(saved.Last.Time))
	if err != nil || len(last) == 0 || !mismatched(last[len(last)-1].Price, current) {
		return err
	}
	if s.logger != nil {
		s.logger.Warn("сохранённая история не совпадает с текущей ценой, загружаю заново", "asset", asset.Ticker, "saved", last[len(last)-1].Price.String(), "current", current.String())
	}
	delete(ranges, rangeKey{asset, native})
	delete(ranges, rangeKey{asset, domain.RUB})
	return s.history.DeleteDailyPrices(ctx, asset)
}

const maxHistoryJump = 10

func mismatched(history, current domain.Price) bool {
	return history > 0 && current > 0 && (history > current*maxHistoryJump || current > history*maxHistoryJump)
}

func (s *Service) syncWindows(ctx context.Context, asset domain.Asset, currency domain.Currency, start, end time.Time, ranges map[rangeKey]domain.DailyPriceRange, load func(from, to time.Time) ([]domain.DailyPrice, error)) error {
	windows := [][2]time.Time{{start, end}}
	if r, ok := ranges[rangeKey{asset, currency}]; ok {
		windows = [][2]time.Time{{utcDay(r.Last.Time).AddDate(0, 0, 1), end}}
		if start.Before(utcDay(r.First.Time)) {
			windows = append(windows, [2]time.Time{start, utcDay(r.First.Time).AddDate(0, 0, -1)})
		}
	}
	var errs []error
	for _, window := range windows {
		if window[0].After(window[1]) {
			continue
		}
		prices, err := load(window[0], window[1])
		if err != nil {
			errs = append(errs, err)
		}
		if len(prices) > 0 {
			if saveErr := s.history.UpsertDailyPrices(ctx, prices); saveErr != nil {
				return saveErr
			}
			if s.logger != nil {
				s.logger.Info("сохранена история цен", "asset", asset.Ticker, "currency", currency, "from", window[0].Format(domain.DateLayout), "to", window[1].Format(domain.DateLayout), "prices", len(prices))
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return errors.Join(errs...)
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
	allSales, err := s.listSales(ctx, userID)
	if err != nil {
		return result, err
	}
	var sales []domain.HoldingSale
	for _, sale := range allSales {
		if (filter.Type == "" || sale.AssetType == filter.Type) && (filter.Ticker == "" || sale.Ticker == filter.Ticker) {
			sales = append(sales, sale)
		}
	}
	sort.SliceStable(sales, func(i, j int) bool { return sales[i].SoldAt.Before(sales[j].SoldAt.Time) })
	proceeds := make([]domain.Money, len(sales))
	for i, sale := range sales {
		amount, ok := s.amountIn(ctx, sale.Proceeds, sale.Currency, sale.SoldAt.Time, currency)
		if !ok {
			result.Warning = "Для части продаж нет курса ЦБ на день продажи, полученное посчитано по сегодняшнему курсу"
		}
		proceeds[i] = amount
	}
	sort.SliceStable(lots, func(i, j int) bool { return lots[i].BoughtAt.Before(lots[j].BoughtAt.Time) })
	start, today := utcDay(lots[0].BoughtAt.Time), utcDay(s.today())
	seen := map[domain.Asset]bool{}
	byCurrency := map[domain.Currency][]domain.Asset{}
	var assets []domain.Asset
	for _, lot := range lots {
		asset := domain.Asset{Type: lot.AssetType, Ticker: lot.Ticker}
		if !seen[asset] {
			seen[asset] = true
			assets = append(assets, asset)
			byCurrency[nativeCurrency(asset)] = append(byCurrency[nativeCurrency(asset)], asset)
		}
	}
	series := map[domain.Asset][]domain.DailyPrice{}
	for native, group := range byCurrency {
		daily, err := s.history.ListDailyPrices(ctx, group, native, start)
		if err != nil {
			return result, err
		}
		for _, price := range daily {
			series[price.Asset] = append(series[price.Asset], price)
		}
	}
	rates, err := s.history.ListDailyPrices(ctx, []domain.Asset{usdRate}, domain.RUB, start.AddDate(0, 0, -rateLead))
	if err != nil {
		return result, err
	}
	live, err := s.repo.ListPrices(ctx, assets)
	if err != nil {
		return result, err
	}
	livePrice := map[domain.Asset]domain.Price{}
	liveNative := map[domain.Asset]domain.Price{}
	for _, price := range live {
		if price.Currency == currency {
			livePrice[price.Asset] = price.Price
		}
		if price.Currency == nativeCurrency(price.Asset) {
			liveNative[price.Asset] = price.Price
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
	position := map[domain.Asset]int{}
	var rate domain.Price
	var rateDay time.Time
	ratePosition := 0
	var invested, realized, sold domain.Money
	assetCost := map[domain.Asset]domain.Money{}
	next, nextSale := 0, 0
	for day := start; !day.After(today); day = day.AddDate(0, 0, 1) {
		for next < len(lots) && !utcDay(lots[next].BoughtAt.Time).After(day) {
			asset := domain.Asset{Type: lots[next].AssetType, Ticker: lots[next].Ticker}
			quantity[asset] += lots[next].Quantity
			assetCost[asset] += costs[next]
			invested += costs[next]
			next++
		}
		for nextSale < len(sales) && !utcDay(sales[nextSale].SoldAt.Time).After(day) {
			sale := sales[nextSale]
			asset := domain.Asset{Type: sale.AssetType, Ticker: sale.Ticker}
			held, basis := quantity[asset], assetCost[asset]
			if sale.Quantity < held {
				basis = domain.Money(mulDiv(int64(basis), int64(sale.Quantity), int64(held)))
			}
			quantity[asset] -= min(sale.Quantity, held)
			assetCost[asset] -= basis
			invested -= basis
			realized += proceeds[nextSale] - basis
			sold += proceeds[nextSale]
			nextSale++
		}
		for ratePosition < len(rates) && !utcDay(rates[ratePosition].Day.Time).After(day) {
			rate, rateDay = rates[ratePosition].Price, utcDay(rates[ratePosition].Day.Time)
			ratePosition++
		}
		dayRate := rate
		if rateDay.AddDate(0, 0, rateLead).Before(day) {
			dayRate = 0
		}
		complete := true
		var value domain.Money
		var unit domain.Price
		for asset, held := range quantity {
			prices := series[asset]
			for position[asset] < len(prices) && !utcDay(prices[position[asset]].Day.Time).After(day) {
				current[asset] = prices[position[asset]].Price
				position[asset]++
			}
			native, known := current[asset], position[asset] > 0
			if day.Equal(today) {
				if live, ok := liveNative[asset]; ok {
					native, known = live, true
				}
			}
			price, ok := convertPrice(native, known, nativeCurrency(asset), currency, dayRate)
			if live, found := livePrice[asset]; found && day.Equal(today) {
				price, ok = live, true
			}
			if !ok {
				complete = false
				break
			}
			value += domain.Value(held, price)
			unit = price
		}
		if filter.Ticker == "" || len(quantity) != 1 {
			unit = 0
		}
		if complete {
			result.Points = append(result.Points, domain.PortfolioPoint{Date: domain.Date{Time: day}, Value: value, Invested: invested, Price: unit, Realized: realized, Sold: sold})
		}
	}
	if len(result.Points) == 0 {
		result.Warning = "История цен ещё загружается, загляните позже"
	}
	return result, nil
}

func convertPrice(price domain.Price, known bool, from, to domain.Currency, rate domain.Price) (domain.Price, bool) {
	switch {
	case !known:
		return 0, false
	case from == to:
		return price, true
	case rate <= 0:
		return 0, false
	case to == domain.RUB:
		return domain.ConvertPrice(price, rate), true
	default:
		return domain.Price(domain.ConvertBack(domain.Money(price), rate)), true
	}
}

func (s *Service) costIn(ctx context.Context, lot domain.Holding, currency domain.Currency) (domain.Money, bool) {
	return s.amountIn(ctx, lot.Cost, lot.CostCurrency, lot.BoughtAt.Time, currency)
}

func (s *Service) amountIn(ctx context.Context, amount domain.Money, from domain.Currency, date time.Time, currency domain.Currency) (domain.Money, bool) {
	if from == currency {
		return amount, true
	}
	if s.rates == nil {
		return amount, false
	}
	exact := true
	rate, err := s.rates.Rate(ctx, string(domain.USD), date)
	if err != nil {
		exact = false
		if rate, err = s.rates.Rate(ctx, string(domain.USD), s.today()); err != nil {
			return amount, false
		}
	}
	if currency == domain.RUB {
		return domain.ConvertAt(amount, rate), exact
	}
	return domain.ConvertBack(amount, rate), exact
}
