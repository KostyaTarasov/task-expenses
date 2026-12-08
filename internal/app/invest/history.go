package invest

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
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

type marketCapHistorySource interface {
	UsesCoinMarketCap() bool
	MarketCapHistory(context.Context, []domain.Asset, time.Time, time.Time) ([]domain.DailyPrice, error)
}

func (s *Service) usesCoinMarketCap() bool {
	source, ok := s.quotes.(interface{ UsesCoinMarketCap() bool })
	return ok && source.UsesCoinMarketCap()
}

var usdRate = domain.Asset{Type: domain.FXAsset, Ticker: string(domain.USD)}

const rateLead = 15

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
		if asset.Type == domain.CryptoAsset && s.usesCoinMarketCap() {
			continue
		}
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
	result := domain.PortfolioHistory{Currency: currency, Points: []domain.PortfolioPoint{}, CoinMarketCap: s.usesCoinMarketCap() && filter.Type != domain.StockAsset}
	if s.history == nil {
		return result, fmt.Errorf("%w: история цен не подключена", domain.ErrValidation)
	}
	all, err := s.repo.ListHoldings(ctx, userID)
	if err != nil {
		return result, err
	}
	var lots []domain.Holding
	for _, holding := range all {
		if assetMatches(filter, holding.AssetType, holding.Ticker) {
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
		if assetMatches(filter, sale.AssetType, sale.Ticker) {
			sales = append(sales, sale)
		}
	}
	sort.SliceStable(sales, func(i, j int) bool { return sales[i].SoldAt.Before(sales[j].SoldAt.Time) })
	walk := historyWalk{lots: lots, sales: sales, proceeds: make([]domain.Money, len(sales))}
	if filter.Ticker != "" {
		result.TradePrices = make(map[string]domain.Price)
	}
	markTrade := func(kind string, id int64, amount domain.Money, quantity domain.Quantity, from domain.Currency, rate domain.Price, exact bool) {
		if result.TradePrices == nil || !exact {
			return
		}
		price := domain.UnitPrice(amount, quantity)
		if from != currency {
			price, _ = convertPrice(price, price > 0, from, currency, rate)
		}
		if price > 0 {
			result.TradePrices[kind+strconv.FormatInt(id, 10)] = price
		}
	}
	for i, sale := range sales {
		amount, rate, ok := s.amountIn(ctx, sale.Proceeds, sale.Currency, sale.SoldAt.Time, currency)
		markTrade("sell-", sale.ID, sale.Proceeds, sale.Quantity, sale.Currency, rate, ok)
		if !ok {
			result.Warning = "Для части продаж нет курса ЦБ на день продажи, полученное посчитано по сегодняшнему курсу"
		}
		walk.proceeds[i] = amount
	}
	sort.SliceStable(lots, func(i, j int) bool { return lots[i].BoughtAt.Before(lots[j].BoughtAt.Time) })
	start, today := utcDay(lots[0].BoughtAt.Time), utcDay(s.today())
	if err := s.loadHistoryPrices(ctx, &walk, start, currency); err != nil {
		return result, err
	}
	walk.costs = make([]domain.Money, len(lots))
	for i, lot := range lots {
		cost, rate, ok := s.amountIn(ctx, lot.Cost, lot.CostCurrency, lot.BoughtAt.Time, currency)
		markTrade("buy-", lot.ID, lot.Cost, lot.Quantity, lot.CostCurrency, rate, ok)
		if !ok {
			result.Warning = "Для части покупок нет курса ЦБ на день покупки, вложенное посчитано по сегодняшнему курсу"
		}
		walk.costs[i] = cost
	}
	walk.quantity = map[domain.Asset]domain.Quantity{}
	walk.current = map[domain.Asset]domain.Price{}
	walk.position = map[domain.Asset]int{}
	walk.assetCost = map[domain.Asset]domain.Money{}
	for day := start; !day.After(today); day = day.AddDate(0, 0, 1) {
		walk.buy(day)
		walk.sell(day)
		rate := walk.dayRate(day)
		value, unit, complete := walk.value(day, day.Equal(today), currency, rate)
		if filter.Ticker == "" || len(walk.quantity) != 1 {
			unit = 0
		}
		if complete {
			result.Points = append(result.Points, domain.PortfolioPoint{Date: domain.Date{Time: day}, Value: value, Invested: walk.invested, Price: unit, Realized: walk.realized, Sold: walk.sold})
		}
	}
	if len(result.Points) == 0 {
		result.Warning = "История цен ещё загружается, загляни позже"
	}
	return result, nil
}

func assetMatches(filter domain.Asset, assetType domain.AssetType, ticker string) bool {
	return (filter.Type == "" || assetType == filter.Type) && (filter.Ticker == "" || ticker == filter.Ticker)
}

type historyWalk struct {
	lots       []domain.Holding
	costs      []domain.Money
	sales      []domain.HoldingSale
	proceeds   []domain.Money
	series     map[domain.Asset][]domain.DailyPrice
	rates      []domain.DailyPrice
	livePrice  map[domain.Asset]domain.Price
	liveNative map[domain.Asset]domain.Price

	quantity                 map[domain.Asset]domain.Quantity
	current                  map[domain.Asset]domain.Price
	position                 map[domain.Asset]int
	assetCost                map[domain.Asset]domain.Money
	invested, realized, sold domain.Money
	rate                     domain.Price
	rateDay                  time.Time
	ratePosition             int
	next, nextSale           int
}

func (s *Service) loadHistoryPrices(ctx context.Context, walk *historyWalk, start time.Time, currency domain.Currency) error {
	seen := map[domain.Asset]bool{}
	byCurrency := map[domain.Currency][]domain.Asset{}
	var assets []domain.Asset
	for _, lot := range walk.lots {
		asset := domain.Asset{Type: lot.AssetType, Ticker: lot.Ticker}
		if !seen[asset] {
			seen[asset] = true
			assets = append(assets, asset)
			byCurrency[nativeCurrency(asset)] = append(byCurrency[nativeCurrency(asset)], asset)
		}
	}
	walk.series = map[domain.Asset][]domain.DailyPrice{}
	for native, group := range byCurrency {
		daily, err := s.history.ListDailyPrices(ctx, group, native, start)
		if err != nil {
			return err
		}
		for _, price := range daily {
			walk.series[price.Asset] = append(walk.series[price.Asset], price)
		}
	}
	s.addMarketCapHistory(ctx, walk, assets, start)
	rates, err := s.history.ListDailyPrices(ctx, []domain.Asset{usdRate}, domain.RUB, start.AddDate(0, 0, -rateLead))
	if err != nil {
		return err
	}
	walk.rates = rates
	live, err := s.repo.ListPrices(ctx, assets)
	if err != nil {
		return err
	}
	walk.livePrice = map[domain.Asset]domain.Price{}
	walk.liveNative = map[domain.Asset]domain.Price{}
	for _, price := range live {
		if price.Currency == currency {
			walk.livePrice[price.Asset] = price.Price
		}
		if price.Currency == nativeCurrency(price.Asset) {
			walk.liveNative[price.Asset] = price.Price
		}
	}
	return nil
}

func (w *historyWalk) buy(day time.Time) {
	for w.next < len(w.lots) && !utcDay(w.lots[w.next].BoughtAt.Time).After(day) {
		asset := domain.Asset{Type: w.lots[w.next].AssetType, Ticker: w.lots[w.next].Ticker}
		w.quantity[asset] += w.lots[w.next].Quantity
		w.assetCost[asset] += w.costs[w.next]
		w.invested += w.costs[w.next]
		w.next++
	}
}

func (w *historyWalk) sell(day time.Time) {
	for w.nextSale < len(w.sales) && !utcDay(w.sales[w.nextSale].SoldAt.Time).After(day) {
		sale := w.sales[w.nextSale]
		asset := domain.Asset{Type: sale.AssetType, Ticker: sale.Ticker}
		held, basis := w.quantity[asset], w.assetCost[asset]
		if sale.Quantity < held {
			basis = domain.Money(mulDiv(int64(basis), int64(sale.Quantity), int64(held)))
		}
		w.quantity[asset] -= min(sale.Quantity, held)
		w.assetCost[asset] -= basis
		w.invested -= basis
		w.realized += w.proceeds[w.nextSale] - basis
		w.sold += w.proceeds[w.nextSale]
		w.nextSale++
	}
}

func (w *historyWalk) dayRate(day time.Time) domain.Price {
	for w.ratePosition < len(w.rates) && !utcDay(w.rates[w.ratePosition].Day.Time).After(day) {
		w.rate, w.rateDay = w.rates[w.ratePosition].Price, utcDay(w.rates[w.ratePosition].Day.Time)
		w.ratePosition++
	}
	if w.rateDay.AddDate(0, 0, rateLead).Before(day) {
		return 0
	}
	return w.rate
}

func (w *historyWalk) value(day time.Time, today bool, currency domain.Currency, rate domain.Price) (domain.Money, domain.Price, bool) {
	var value domain.Money
	var unit domain.Price
	for asset, held := range w.quantity {
		prices := w.series[asset]
		for w.position[asset] < len(prices) && !utcDay(prices[w.position[asset]].Day.Time).After(day) {
			w.current[asset] = prices[w.position[asset]].Price
			w.position[asset]++
		}
		native, known := w.current[asset], w.position[asset] > 0
		if today {
			if live, ok := w.liveNative[asset]; ok {
				native, known = live, true
			}
		}
		price, ok := convertPrice(native, known, nativeCurrency(asset), currency, rate)
		if live, found := w.livePrice[asset]; found && today {
			price, ok = live, true
		}
		if !ok {
			return value, unit, false
		}
		value += domain.Value(held, price)
		unit = price
	}
	return value, unit, true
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

func (s *Service) amountIn(ctx context.Context, amount domain.Money, from domain.Currency, date time.Time, currency domain.Currency) (domain.Money, domain.Price, bool) {
	if from == currency {
		return amount, 0, true
	}
	if s.rates == nil {
		return amount, 0, false
	}
	exact := true
	rate, err := s.rates.Rate(ctx, string(domain.USD), date)
	if err != nil {
		exact = false
		if rate, err = s.rates.Rate(ctx, string(domain.USD), s.today()); err != nil {
			return amount, 0, false
		}
	}
	if currency == domain.RUB {
		return domain.ConvertAt(amount, rate), rate, exact
	}
	return domain.ConvertBack(amount, rate), rate, exact
}

func (s *Service) addMarketCapHistory(ctx context.Context, walk *historyWalk, assets []domain.Asset, start time.Time) {
	source, ok := s.historySource.(marketCapHistorySource)
	if !ok || !source.UsesCoinMarketCap() {
		return
	}
	end := utcDay(s.today()).AddDate(0, 0, -1)
	var from time.Time
	var pending []domain.Asset
	for _, asset := range assets {
		if asset.Type != domain.CryptoAsset {
			continue
		}
		day := start
		series := walk.series[asset]
		if len(series) > 0 {
			day = utcDay(series[len(series)-1].Day.Time).AddDate(0, 0, 1)
		}
		if day.After(end) {
			continue
		}
		pending = append(pending, asset)
		if from.IsZero() || day.Before(from) {
			from = day
		}
	}
	if len(pending) == 0 {
		return
	}
	request, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	prices, err := source.MarketCapHistory(request, pending, from, end)
	if err != nil && s.logger != nil {
		s.logger.Warn("не удалось дополнить график ценами CoinMarketCap", "error", err)
	}
	lastSaved := map[domain.Asset]time.Time{}
	for _, asset := range pending {
		if series := walk.series[asset]; len(series) > 0 {
			lastSaved[asset] = series[len(series)-1].Day.Time
		}
	}
	for _, price := range prices {
		if price.Day.After(lastSaved[price.Asset]) {
			walk.series[price.Asset] = append(walk.series[price.Asset], price)
		}
	}
}
