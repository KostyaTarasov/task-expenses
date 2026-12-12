package invest

import (
	"context"
	"errors"
	"fmt"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"math/big"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (s *Service) CreateHolding(ctx context.Context, in domain.CreateHolding) (domain.Holding, error) {
	if in.UserID <= 0 {
		return domain.Holding{}, fmt.Errorf("%w: требуется user_id", domain.ErrValidation)
	}
	if !in.AssetType.Valid() {
		return domain.Holding{}, fmt.Errorf("%w: тип актива должен быть crypto или stock", domain.ErrValidation)
	}
	in.Ticker = strings.ToUpper(strings.TrimSpace(in.Ticker))
	if !tickerPattern.MatchString(in.Ticker) {
		return domain.Holding{}, fmt.Errorf("%w: некорректный тикер", domain.ErrValidation)
	}
	if in.CostCurrency == "" {
		in.CostCurrency = domain.RUB
		if in.AssetType == domain.CryptoAsset {
			in.CostCurrency = domain.USD
		}
	}
	if !in.CostCurrency.Valid() {
		return domain.Holding{}, fmt.Errorf("%w: валюта покупки должна быть RUB или USD", domain.ErrValidation)
	}
	if in.AssetType == domain.StockAsset && in.CostCurrency != domain.RUB {
		return domain.Holding{}, fmt.Errorf("%w: акции Мосбиржи покупаются в рублях", domain.ErrValidation)
	}
	if !in.FeeRate.Valid() {
		return domain.Holding{}, fmt.Errorf("%w: комиссия должна быть от 0 до 10%%", domain.ErrValidation)
	}
	if in.Cost < 0 || in.Quantity < 0 || in.CurrentValue < 0 {
		return domain.Holding{}, fmt.Errorf("%w: сумма и количество должны быть больше нуля", domain.ErrValidation)
	}
	if in.Cost == 0 && in.Quantity == 0 && in.CurrentValue == 0 {
		return domain.Holding{}, fmt.Errorf("%w: укажи сумму покупки, количество или текущую стоимость", domain.ErrValidation)
	}
	if in.DateUnknown {
		start := s.today()
		openings, err := s.repo.ListOpenings(ctx, &in.UserID)
		if err != nil {
			return domain.Holding{}, err
		}
		if len(openings) > 0 && !openings[0].StartedAt.IsZero() {
			start = openings[0].StartedAt.Time
		}
		in.BoughtAt = start.AddDate(0, 0, -1)
		in.PreStart = true
		in.Comment = budget.WithNote(in.Comment, "дата покупки неизвестна, куплено до начала учёта")
	}
	if in.BoughtAt.IsZero() {
		in.BoughtAt = s.today()
	}
	if !budget.ValidDate(in.BoughtAt) {
		return domain.Holding{}, fmt.Errorf("%w: дата покупки должна быть в формате YYYY-MM-DD", domain.ErrValidation)
	}
	in.BoughtAt = budget.DateOnly(in.BoughtAt, s.location)
	if in.BoughtAt.After(s.today()) {
		return domain.Holding{}, fmt.Errorf("%w: дата покупки не может быть в будущем", domain.ErrValidation)
	}
	var price domain.Price
	priceLoaded := false
	loadPrice := func() error {
		if priceLoaded {
			return nil
		}
		var err error
		price, err = s.currentPrice(ctx, domain.Asset{Type: in.AssetType, Ticker: in.Ticker}, in.CostCurrency)
		if err != nil {
			return err
		}
		priceLoaded = true
		return nil
	}
	if in.CurrentValue > 0 {
		if in.Quantity == 0 {
			if err := loadPrice(); err != nil {
				return domain.Holding{}, err
			}
			in.Quantity = domain.QuantityFor(in.CurrentValue, price)
		}
		if in.Cost == 0 {
			in.Cost = in.CurrentValue - in.Profit
			if !in.Cost.Valid() {
				return domain.Holding{}, fmt.Errorf("%w: прибыль не может быть больше текущей стоимости", domain.ErrValidation)
			}
		}
	}
	if in.Cost == 0 {
		if err := loadPrice(); err != nil {
			return domain.Holding{}, err
		}
		in.Cost = domain.Value(in.Quantity, price) - in.Profit
		if !in.Cost.Valid() {
			return domain.Holding{}, fmt.Errorf("%w: не удалось оценить стоимость, укажи сумму покупки", domain.ErrValidation)
		}
	}
	if in.Quantity == 0 {
		if !in.BoughtAt.Equal(s.today()) {
			return domain.Holding{}, fmt.Errorf("%w: для прошлой покупки укажи количество", domain.ErrValidation)
		}
		if err := loadPrice(); err != nil {
			return domain.Holding{}, err
		}
		in.Quantity = domain.QuantityFor(in.Cost, price)
		if in.Quantity <= 0 {
			return domain.Holding{}, fmt.Errorf("%w: не удалось вычислить количество, укажи его явно", domain.ErrValidation)
		}
		in.Comment = budget.WithNote(in.Comment, "количество оценено по рыночному курсу")
	}
	if fee := in.FeeRate.Of(in.Cost); fee > 0 {
		in.Cost += fee
		in.Comment = budget.WithNote(in.Comment, fmt.Sprintf("в т.ч. комиссия %s: %s %s", in.FeeRate, fee, in.CostCurrency))
	}
	var err error
	if in.AccountID, err = s.purchaseAccount(ctx, in); err != nil {
		return domain.Holding{}, err
	}
	if !in.AllowDuplicate {
		holdings, err := s.repo.ListHoldings(ctx, &in.UserID)
		if err != nil {
			return domain.Holding{}, err
		}
		for _, h := range holdings {
			same := h.AssetType == in.AssetType && h.Ticker == in.Ticker && h.BoughtAt.Format("2006-01-02") == in.BoughtAt.Format("2006-01-02") && (h.Quantity == in.Quantity || h.Cost == in.Cost && h.CostCurrency == in.CostCurrency)
			if same && s.now().Sub(h.CreatedAt) < budget.DuplicateWindow {
				return domain.Holding{}, fmt.Errorf("%w: покупка %s %s за %s", domain.ErrDuplicate, h.Ticker, h.Quantity, h.BoughtAt.Format("2006-01-02"))
			}
		}
	}
	return s.repo.CreateHolding(ctx, in)
}

var (
	errUnknownTicker   = fmt.Errorf("%w", domain.ErrValidation)
	knownCryptoTickers = map[string]bool{"BTC": true, "ETH": true, "TON": true, "USDT": true, "USDC": true, "SOL": true, "BNB": true, "XRP": true, "DOGE": true, "TRX": true, "ADA": true, "LTC": true, "AVAX": true, "SUI": true, "APT": true, "PEPE": true, "SHIB": true, "BCH": true, "XLM": true}
)

func (s *Service) CreateHoldingOfGuessedType(ctx context.Context, in domain.CreateHolding) (domain.Holding, error) {
	in.AssetType = guessAssetType(in.Ticker, in.CostCurrency)
	if in.CostCurrency == domain.RUB {
		_, err := s.currentPrice(ctx, domain.Asset{Type: in.AssetType, Ticker: strings.ToUpper(strings.TrimSpace(in.Ticker))}, in.CostCurrency)
		if err == nil {
			return s.CreateHolding(ctx, in)
		}
		if !errors.Is(err, errUnknownTicker) {
			return domain.Holding{}, err
		}
		firstErr := err
		in.AssetType = domain.CryptoAsset
		if in.AssetType == guessAssetType(in.Ticker, in.CostCurrency) {
			in.AssetType = domain.StockAsset
		}
		_, altErr := s.currentPrice(ctx, domain.Asset{Type: in.AssetType, Ticker: strings.ToUpper(strings.TrimSpace(in.Ticker))}, in.CostCurrency)
		if errors.Is(altErr, errUnknownTicker) {
			return domain.Holding{}, firstErr
		}
		if altErr != nil {
			return domain.Holding{}, altErr
		}
		return s.CreateHolding(ctx, in)
	}
	return s.CreateHolding(ctx, in)
}

func guessAssetType(ticker string, currency domain.Currency) domain.AssetType {
	ticker = strings.TrimSpace(ticker)
	if currency != domain.RUB || knownCryptoTickers[strings.ToUpper(ticker)] || len(ticker) > 1 && strings.HasSuffix(ticker, "x") {
		return domain.CryptoAsset
	}
	return domain.StockAsset
}

// purchaseAccount — счёт, с которого заплачено. Покупки до начала учёта деньги со счетов не списывают,
// поэтому для них счёт выбирается только явно.
func (s *Service) purchaseAccount(ctx context.Context, in domain.CreateHolding) (*int64, error) {
	if in.AccountID == nil {
		if in.PreStart {
			return nil, nil
		}
		openings, err := s.openings(ctx, &in.UserID)
		if err != nil {
			return nil, err
		}
		if opening, ok := openings[in.UserID]; ok && opening.Owned(false, in.BoughtAt) {
			return nil, nil
		}
	}
	return s.pickAccount(ctx, in.UserID, in.AccountID, string(in.CostCurrency))
}

func (s *Service) UpdateHolding(ctx context.Context, id int64, userID *int64, in domain.UpdateHolding) (domain.Holding, error) {
	if id <= 0 {
		return domain.Holding{}, fmt.Errorf("%w: некорректный ID актива", domain.ErrValidation)
	}
	if in.Quantity == nil && in.Cost == nil && in.CostCurrency == nil && in.BoughtAt == nil && in.Comment == nil && in.AccountID == nil {
		return domain.Holding{}, fmt.Errorf("%w: нужно указать хотя бы одно поле для изменения", domain.ErrValidation)
	}
	if in.CostCurrency != nil {
		if !in.CostCurrency.Valid() {
			return domain.Holding{}, fmt.Errorf("%w: валюта покупки должна быть RUB или USD", domain.ErrValidation)
		}
		if *in.CostCurrency != domain.RUB {
			holdings, err := s.repo.ListHoldings(ctx, userID)
			if err != nil {
				return domain.Holding{}, err
			}
			for _, holding := range holdings {
				if holding.ID == id && holding.AssetType == domain.StockAsset {
					return domain.Holding{}, fmt.Errorf("%w: акции Мосбиржи покупаются в рублях", domain.ErrValidation)
				}
			}
		}
	}
	if in.Quantity != nil && *in.Quantity <= 0 {
		return domain.Holding{}, fmt.Errorf("%w: количество должно быть больше нуля", domain.ErrValidation)
	}
	if in.Cost != nil && !in.Cost.Valid() {
		return domain.Holding{}, fmt.Errorf("%w: сумма покупки должна быть больше нуля", domain.ErrValidation)
	}
	if in.BoughtAt != nil {
		if !budget.ValidDate(*in.BoughtAt) {
			return domain.Holding{}, fmt.Errorf("%w: дата покупки должна быть в формате YYYY-MM-DD", domain.ErrValidation)
		}
		date := budget.DateOnly(*in.BoughtAt, s.location)
		in.BoughtAt = &date
	}
	if in.AccountID != nil {
		holdings, err := s.repo.ListHoldings(ctx, userID)
		if err != nil {
			return domain.Holding{}, err
		}
		owner := int64(0)
		for _, holding := range holdings {
			if holding.ID == id {
				owner = holding.UserID
			}
		}
		if owner == 0 {
			return domain.Holding{}, domain.ErrHoldingNotFound
		}
		if in.AccountID, err = s.movedAccount(ctx, owner, in.AccountID); err != nil {
			return domain.Holding{}, err
		}
	}
	if in.Quantity != nil || in.BoughtAt != nil || in.CostCurrency != nil || in.Cost != nil {
		err := s.checkLotChange(ctx, id, userID, func(lot *domain.Holding) bool {
			if in.Quantity != nil {
				lot.Quantity = *in.Quantity
			}
			if in.BoughtAt != nil {
				lot.BoughtAt = domain.Date{Time: *in.BoughtAt}
			}
			if in.CostCurrency != nil {
				lot.CostCurrency = *in.CostCurrency
			}
			return true
		})
		if err != nil {
			return domain.Holding{}, err
		}
	}
	return s.repo.UpdateHolding(ctx, id, userID, in)
}

func (s *Service) DeleteHolding(ctx context.Context, id int64, userID *int64) (domain.Holding, error) {
	if id <= 0 {
		return domain.Holding{}, fmt.Errorf("%w: некорректный ID актива", domain.ErrValidation)
	}
	if err := s.checkLotChange(ctx, id, userID, func(*domain.Holding) bool { return false }); err != nil {
		return domain.Holding{}, err
	}
	return s.repo.DeleteHolding(ctx, id, userID)
}

func (s *Service) Portfolio(ctx context.Context, userID *int64) (domain.Portfolio, error) {
	return s.portfolio(ctx, userID, true)
}

func (s *Service) CachedPortfolio(ctx context.Context, userID *int64) (domain.Portfolio, error) {
	return s.portfolio(ctx, userID, false)
}

func (s *Service) portfolio(ctx context.Context, userID *int64, refresh bool) (domain.Portfolio, error) {
	if userID != nil && *userID <= 0 {
		return domain.Portfolio{}, fmt.Errorf("%w: некорректный user_id", domain.ErrValidation)
	}
	started := time.Now()
	var holdingsDuration, refreshDuration, pricesDuration, valuationDuration, costDuration time.Duration
	if refresh && s.logger != nil {
		defer func() {
			s.logger.Info("этапы портфеля", "holdings_ms", holdingsDuration.Milliseconds(), "refresh_ms", refreshDuration.Milliseconds(), "prices_ms", pricesDuration.Milliseconds(), "valuation_ms", valuationDuration.Milliseconds(), "cost_ms", costDuration.Milliseconds(), "total_ms", time.Since(started).Milliseconds())
		}()
	}
	stageStarted := time.Now()
	holdings, err := s.repo.ListHoldings(ctx, userID)
	holdingsDuration = time.Since(stageStarted)
	if err != nil {
		return domain.Portfolio{}, err
	}
	sales, err := s.listSales(ctx, userID)
	if err != nil {
		return domain.Portfolio{}, err
	}
	portfolio := domain.Portfolio{Positions: []domain.Position{}, Closed: []domain.Position{}, CoinMarketCap: s.usesCoinMarketCap()}
	if len(holdings) == 0 && len(sales) == 0 {
		return portfolio, nil
	}
	var refreshErr error
	if refresh {
		stageStarted = time.Now()
		refreshErr = s.refreshPrices(ctx)
		refreshDuration = time.Since(stageStarted)
	}
	assets := []domain.Asset{}
	seen := map[domain.Asset]bool{}
	for _, key := range append(lotKeys(holdings), saleKeys(sales)...) {
		asset := key.asset
		if !seen[asset] {
			seen[asset] = true
			assets = append(assets, asset)
		}
	}
	stageStarted = time.Now()
	prices, err := s.repo.ListPrices(ctx, assets)
	pricesDuration = time.Since(stageStarted)
	if err != nil {
		return domain.Portfolio{}, err
	}
	stageStarted = time.Now()
	type priceKey struct {
		asset    domain.Asset
		currency domain.Currency
	}
	priceBy := map[priceKey]domain.AssetPrice{}
	for _, price := range prices {
		priceBy[priceKey{price.Asset, price.Currency}] = price
	}
	index := map[positionKey]int{}
	var positions []domain.Position
	at := func(key positionKey) *domain.Position {
		i, ok := index[key]
		if !ok {
			i = len(positions)
			index[key] = i
			positions = append(positions, domain.Position{UserID: key.userID, AssetType: key.asset.Type, Ticker: key.asset.Ticker, CostCurrency: key.currency, Lots: []domain.Holding{}, Sales: []domain.HoldingSale{}})
		}
		return &positions[i]
	}
	for _, holding := range holdings {
		position := at(lotKey(holding))
		position.Lots = append(position.Lots, holding)
	}
	for _, sale := range sales {
		position := at(saleKey(sale))
		position.Sales = append(position.Sales, sale)
	}
	for i := range positions {
		position := &positions[i]
		result := applySales(position.Lots, position.Sales)
		if result.err != nil {
			portfolio.Warning = "Продано больше, чем куплено: проверь покупки и продажи " + position.Ticker
		}
		position.Quantity, position.Cost, position.Realized = result.quantity, result.cost, result.realized
		if len(position.Sales) > 0 {
			position.Sales = result.sales
		}
		asset := domain.Asset{Type: position.AssetType, Ticker: position.Ticker}
		if price, ok := priceBy[priceKey{asset, position.CostCurrency}]; ok {
			value := domain.Value(position.Quantity, price.Price)
			profit := value - position.Cost
			updated := price.UpdatedAt
			position.Price, position.Value, position.Profit, position.PriceUpdatedAt = &price.Price, &value, &profit, &updated
		}
		if price, ok := priceBy[priceKey{asset, domain.RUB}]; ok {
			value := domain.Value(position.Quantity, price.Price)
			position.PriceRUB, position.ValueRUB = &price.Price, &value
			portfolio.TotalValueRUB += value
		}
		costStarted := time.Now()
		position.CostRUB = s.positionCostRUB(ctx, *position)
		costDuration += time.Since(costStarted)
	}
	freshAfter := s.now().Add(-s.priceTTL)
	for _, position := range positions {
		if position.Quantity > 0 {
			asset := domain.Asset{Type: position.AssetType, Ticker: position.Ticker}
			rubPrice := priceBy[priceKey{asset, domain.RUB}]
			if position.PriceUpdatedAt == nil || !position.PriceUpdatedAt.After(freshAfter) || !rubPrice.UpdatedAt.After(freshAfter) {
				portfolio.StalePrices = true
				if portfolio.Warning == "" {
					switch {
					case refreshErr != nil:
						portfolio.Warning = "Не удалось обновить часть котировок, показаны последние сохранённые цены"
					case refresh && portfolio.CoinMarketCap && position.AssetType == domain.CryptoAsset:
						portfolio.Warning = "Для части криптовалют пока нет свежих котировок"
					}
				}
			}
			portfolio.Positions = append(portfolio.Positions, position)
		} else {
			portfolio.Closed = append(portfolio.Closed, position)
		}
	}
	for _, list := range [][]domain.Position{portfolio.Positions, portfolio.Closed} {
		sort.SliceStable(list, func(a, b int) bool {
			left, right := list[a], list[b]
			if left.UserID != right.UserID {
				return left.UserID < right.UserID
			}
			if left.AssetType != right.AssetType {
				return left.AssetType < right.AssetType
			}
			return left.Ticker < right.Ticker
		})
	}
	valuationDuration = time.Since(stageStarted)
	return portfolio, nil
}

// currentPrice проверяет, что тикер существует, и заодно кладёт его цену в общий кэш.
func (s *Service) cachedPrice(ctx context.Context, asset domain.Asset, currency domain.Currency) (domain.Price, bool, bool, error) {
	cached, err := s.repo.ListPrices(ctx, []domain.Asset{asset})
	if err != nil {
		return 0, false, false, err
	}
	for _, price := range cached {
		if price.Currency == currency {
			return price.Price, s.now().Sub(price.UpdatedAt) < s.priceTTL, true, nil
		}
	}
	return 0, false, false, nil
}

func (s *Service) currentPrice(ctx context.Context, asset domain.Asset, currency domain.Currency) (domain.Price, error) {
	if price, fresh, _, err := s.cachedPrice(ctx, asset, currency); err != nil || fresh {
		return price, err
	}
	if s.quotes == nil {
		return 0, fmt.Errorf("%w: котировки недоступны", domain.ErrValidation)
	}
	s.fetchMu.Lock()
	defer s.fetchMu.Unlock()
	stale, fresh, found, err := s.cachedPrice(ctx, asset, currency)
	if err != nil || fresh {
		return stale, err
	}
	var fetched []domain.AssetPrice
	var fetchErr error
	if resolver, ok := s.quotes.(quoteResolver); ok {
		fetched, fetchErr = resolver.Resolve(ctx, asset)
	} else {
		fetched, fetchErr = s.quotes.Fetch(ctx, []domain.Asset{asset})
	}
	if len(fetched) > 0 {
		if err := s.repo.UpsertPrices(ctx, fetched); err != nil {
			return 0, err
		}
	}
	for _, price := range fetched {
		if price.Currency == currency {
			return price.Price, nil
		}
	}
	if fetchErr != nil {
		if found {
			return stale, nil
		}
		return 0, fmt.Errorf("%w: не удалось получить котировку %s, попробуй позже", domain.ErrValidation, asset.Ticker)
	}
	where := "на CoinGecko"
	if s.usesCoinMarketCap() {
		where = "на CoinMarketCap"
	}
	if asset.Type == domain.StockAsset {
		where = "на Мосбирже (режим TQBR)"
	}
	return 0, fmt.Errorf("%w: тикер %s не найден %s", errUnknownTicker, asset.Ticker, where)
}

// refreshPrices обновляет разом все устаревшие котировки всех пользователей. Мьютекс не даёт
// параллельным запросам дублировать обращения к API, а minRefreshInterval защищает от повторов
// при недоступном провайдере или несуществующем тикере.
func (s *Service) refreshPrices(ctx context.Context) (resultErr error) {
	if s.quotes == nil {
		return nil
	}
	started := time.Now()
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	wait := time.Since(started)
	var stats currentQuoteRefresh
	skipped := false
	if s.logger != nil {
		defer func() {
			s.logger.Info("обновление котировок", "wait_ms", wait.Milliseconds(), "stale_ms", stats.staleDuration.Milliseconds(), "fetch_ms", stats.fetchDuration.Milliseconds(), "save_ms", stats.saveDuration.Milliseconds(), "assets", stats.staleCount, "prices", stats.priceCount, "skipped", skipped, "total_ms", time.Since(started).Milliseconds(), "error", resultErr)
		}()
	}
	now := s.now()
	if now.Sub(s.lastAttempt) < minRefreshInterval {
		skipped = true
		return s.lastErr
	}
	defer func() {
		if stats.staleCount > 0 && ctx.Err() == nil {
			s.lastAttempt, s.lastErr = now, resultErr
		}
	}()
	return s.fetchCurrentPrices(ctx, now.Add(-s.priceTTL), false, &stats)
}

func (s *Service) WarmCryptoQuotes(ctx context.Context, interval time.Duration) error {
	if s.quotes == nil {
		return nil
	}
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	var stats currentQuoteRefresh
	err := s.fetchCurrentPrices(ctx, s.now().Add(-min(s.priceTTL, interval*9/10)), true, &stats)
	if s.logger != nil && (stats.staleCount > 0 || err != nil) {
		s.logger.Info("фоновое обновление криптокотировок", "assets", stats.staleCount, "prices", stats.priceCount, "fetch_ms", stats.fetchDuration.Milliseconds(), "error", err)
	}
	return err
}

type currentQuoteRefresh struct {
	staleCount, priceCount                     int
	staleDuration, fetchDuration, saveDuration time.Duration
}

func (s *Service) fetchCurrentPrices(ctx context.Context, before time.Time, cryptoOnly bool, stats *currentQuoteRefresh) error {
	staleStarted := time.Now()
	stale, err := s.repo.StaleAssets(ctx, before)
	if cryptoOnly {
		stale = slices.DeleteFunc(stale, func(asset domain.Asset) bool { return asset.Type != domain.CryptoAsset })
	}
	stats.staleDuration = time.Since(staleStarted)
	stats.staleCount = len(stale)
	if err != nil || len(stale) == 0 {
		return err
	}
	fetchStarted := time.Now()
	fetched, fetchErr := s.quotes.Fetch(ctx, stale)
	stats.fetchDuration = time.Since(fetchStarted)
	stats.priceCount = len(fetched)
	if len(fetched) > 0 {
		saveStarted := time.Now()
		if err := s.repo.UpsertPrices(ctx, fetched); err != nil {
			stats.saveDuration = time.Since(saveStarted)
			return errors.Join(fetchErr, err)
		}
		stats.saveDuration = time.Since(saveStarted)
	}
	return fetchErr
}

func (s *Service) lotCostRUB(ctx context.Context, position domain.Position, lot domain.Holding) *domain.Money {
	return s.amountRUB(ctx, position, lot.Cost, lot.CostCurrency, lot.BoughtAt)
}

func (s *Service) saleRUB(ctx context.Context, position domain.Position, sale domain.HoldingSale) *domain.Money {
	return s.amountRUB(ctx, position, sale.Proceeds, sale.Currency, sale.SoldAt)
}

func (s *Service) positionCostRUB(ctx context.Context, position domain.Position) *domain.Money {
	var total, bought domain.Money
	for _, lot := range position.Lots {
		cost := s.lotCostRUB(ctx, position, lot)
		if cost == nil {
			return nil
		}
		total += *cost
		bought += lot.Cost
	}
	if bought != position.Cost {
		total = domain.Money(mulDiv(int64(total), int64(position.Cost), int64(bought)))
	}
	return &total
}

// costRUB переводит валютную покупку в рубли по текущему курсу, выведенному из цен самого актива.
func costRUB(position domain.Position, cost domain.Money) *domain.Money {
	if position.CostCurrency == domain.RUB {
		return &cost
	}
	if position.Price == nil || position.PriceRUB == nil {
		return nil
	}
	converted := domain.Convert(cost, *position.Price, *position.PriceRUB)
	return &converted
}

func (s *Service) SetQuantity(ctx context.Context, userID int64, assetType domain.AssetType, ticker string, quantity domain.Quantity, currentValue domain.Money, currency domain.Currency) (domain.HoldingReconciliation, error) {
	ticker = strings.ToUpper(strings.TrimSpace(ticker))
	holdings, err := s.repo.ListHoldings(ctx, &userID)
	if err != nil {
		return domain.HoldingReconciliation{}, err
	}
	var lots []domain.Holding
	var total domain.Quantity
	for _, h := range holdings {
		if h.Ticker == ticker && (assetType == "" || h.AssetType == assetType) {
			lots = append(lots, h)
			total += h.Quantity
		}
	}
	if len(lots) == 0 {
		return domain.HoldingReconciliation{}, fmt.Errorf("%w: актива %s ещё нет в портфеле — если это новая покупка или актив, который уже был, запиши его как покупку", domain.ErrValidation, ticker)
	}
	sort.SliceStable(lots, func(i, j int) bool {
		if !lots[i].BoughtAt.Equal(lots[j].BoughtAt.Time) {
			return lots[i].BoughtAt.Before(lots[j].BoughtAt.Time)
		}
		return lots[i].ID < lots[j].ID
	})
	sales, err := s.listSales(ctx, &userID)
	if err != nil {
		return domain.HoldingReconciliation{}, err
	}
	var sold domain.Quantity
	for _, sale := range sales {
		if sale.Ticker == ticker && (assetType == "" || sale.AssetType == assetType) {
			sold += sale.Quantity
		}
	}
	result := domain.HoldingReconciliation{AssetType: lots[0].AssetType, Ticker: ticker, Before: total - sold, Lots: len(lots)}
	if quantity <= 0 && currentValue > 0 {
		if currency == "" {
			currency = lots[0].CostCurrency
		}
		price, err := s.currentPrice(ctx, domain.Asset{Type: lots[0].AssetType, Ticker: ticker}, currency)
		if err != nil {
			return domain.HoldingReconciliation{}, err
		}
		quantity = domain.QuantityFor(currentValue, price)
	}
	if quantity <= 0 {
		return domain.HoldingReconciliation{}, fmt.Errorf("%w: количество должно быть больше нуля; если актив продан целиком, запиши продажу", domain.ErrValidation)
	}
	result.After = quantity
	target := quantity + sold
	if target == total {
		return result, nil
	}
	shares := make([]domain.Quantity, len(lots))
	rest := target
	for i, lot := range lots[:len(lots)-1] {
		share := new(big.Int).Mul(big.NewInt(int64(lot.Quantity)), big.NewInt(int64(target)))
		shares[i] = domain.Quantity(share.Quo(share, big.NewInt(int64(total))).Int64())
		rest -= shares[i]
	}
	shares[len(lots)-1] = rest
	updated := map[int64]domain.Quantity{}
	for i, lot := range lots {
		if shares[i] <= 0 {
			return domain.HoldingReconciliation{}, fmt.Errorf("%w: количество слишком мало, чтобы разделить его между %d покупками; удали лишние покупки", domain.ErrValidation, len(lots))
		}
		updated[lot.ID] = shares[i]
	}
	if len(sales) > 0 {
		changed := append([]domain.Holding{}, holdings...)
		for i := range changed {
			if share, ok := updated[changed[i].ID]; ok {
				changed[i].Quantity = share
			}
		}
		if err := checkSales(changed, sales); err != nil {
			return domain.HoldingReconciliation{}, err
		}
	}
	for i, lot := range lots {
		if shares[i] == lot.Quantity {
			continue
		}
		if _, err := s.repo.UpdateHolding(ctx, lot.ID, &userID, domain.UpdateHolding{Quantity: &shares[i]}); err != nil {
			return domain.HoldingReconciliation{}, err
		}
	}
	return result, nil
}

type holdingBatchRepository interface {
	MoveHoldings(context.Context, []int64, int64, int64) error
}

func (s *Service) MoveHoldings(ctx context.Context, ids []int64, scope *int64, accountID int64) error {
	if len(ids) == 0 || len(ids) > 1000 || accountID < 0 {
		return fmt.Errorf("%w: некорректный список покупок или счёт", domain.ErrValidation)
	}
	selected := map[int64]bool{}
	for _, id := range ids {
		if id <= 0 || selected[id] {
			return fmt.Errorf("%w: некорректный список покупок", domain.ErrValidation)
		}
		selected[id] = true
	}
	holdings, err := s.repo.ListHoldings(ctx, scope)
	if err != nil {
		return err
	}
	owner, found := int64(0), 0
	for _, holding := range holdings {
		if !selected[holding.ID] {
			continue
		}
		if owner != 0 && owner != holding.UserID {
			return fmt.Errorf("%w: покупки принадлежат разным пользователям", domain.ErrValidation)
		}
		owner = holding.UserID
		found++
	}
	if found != len(ids) {
		return domain.ErrHoldingNotFound
	}
	if _, err := s.movedAccount(ctx, owner, &accountID); err != nil {
		return err
	}
	repo, ok := s.repo.(holdingBatchRepository)
	if !ok {
		return fmt.Errorf("%w: групповой перенос недоступен", domain.ErrValidation)
	}
	return repo.MoveHoldings(ctx, ids, owner, accountID)
}
