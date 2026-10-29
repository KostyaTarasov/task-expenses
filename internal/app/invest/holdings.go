package invest

import (
	"context"
	"errors"
	"fmt"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"math/big"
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
	if in.Cost < 0 || in.Quantity < 0 || in.CurrentValue < 0 {
		return domain.Holding{}, fmt.Errorf("%w: сумма и количество должны быть больше нуля", domain.ErrValidation)
	}
	if in.Cost == 0 && in.Quantity == 0 && in.CurrentValue == 0 {
		return domain.Holding{}, fmt.Errorf("%w: укажите сумму покупки, количество или текущую стоимость", domain.ErrValidation)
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
	price, err := s.currentPrice(ctx, domain.Asset{Type: in.AssetType, Ticker: in.Ticker}, in.CostCurrency)
	if err != nil {
		return domain.Holding{}, err
	}
	if in.CurrentValue > 0 {
		if in.Quantity == 0 {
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
		in.Cost = domain.Value(in.Quantity, price) - in.Profit
		if !in.Cost.Valid() {
			return domain.Holding{}, fmt.Errorf("%w: не удалось оценить стоимость, укажите сумму покупки", domain.ErrValidation)
		}
	}
	if in.Quantity == 0 {
		if !in.BoughtAt.Equal(s.today()) {
			return domain.Holding{}, fmt.Errorf("%w: для прошлой покупки укажите количество", domain.ErrValidation)
		}
		in.Quantity = domain.QuantityFor(in.Cost, price)
		if in.Quantity <= 0 {
			return domain.Holding{}, fmt.Errorf("%w: не удалось вычислить количество, укажите его явно", domain.ErrValidation)
		}
	}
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
	return s.repo.UpdateHolding(ctx, id, userID, in)
}

func (s *Service) DeleteHolding(ctx context.Context, id int64, userID *int64) (domain.Holding, error) {
	if id <= 0 {
		return domain.Holding{}, fmt.Errorf("%w: некорректный ID актива", domain.ErrValidation)
	}
	return s.repo.DeleteHolding(ctx, id, userID)
}

// Portfolio собирает позиции; userID == nil — все пользователи (веб-панель).
func (s *Service) Portfolio(ctx context.Context, userID *int64) (domain.Portfolio, error) {
	return s.portfolio(ctx, userID, true)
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
	portfolio := domain.Portfolio{Positions: []domain.Position{}}
	if len(holdings) == 0 {
		return portfolio, nil
	}
	if refresh {
		stageStarted = time.Now()
		if err := s.refreshPrices(ctx); err != nil {
			portfolio.Warning = "Не удалось обновить часть котировок, показаны последние сохранённые цены"
		}
		refreshDuration = time.Since(stageStarted)
	}
	assets := []domain.Asset{}
	seen := map[domain.Asset]bool{}
	for _, holding := range holdings {
		asset := domain.Asset{Type: holding.AssetType, Ticker: holding.Ticker}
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
	type positionKey struct {
		userID   int64
		asset    domain.Asset
		currency domain.Currency
	}
	index := map[positionKey]int{}
	for _, holding := range holdings {
		key := positionKey{holding.UserID, domain.Asset{Type: holding.AssetType, Ticker: holding.Ticker}, holding.CostCurrency}
		i, ok := index[key]
		if !ok {
			i = len(portfolio.Positions)
			index[key] = i
			portfolio.Positions = append(portfolio.Positions, domain.Position{UserID: holding.UserID, AssetType: holding.AssetType, Ticker: holding.Ticker, CostCurrency: holding.CostCurrency})
		}
		position := &portfolio.Positions[i]
		position.Quantity += holding.Quantity
		position.Cost += holding.Cost
		position.Lots = append(position.Lots, holding)
	}
	for i := range portfolio.Positions {
		position := &portfolio.Positions[i]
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
	sort.SliceStable(portfolio.Positions, func(a, b int) bool {
		left, right := portfolio.Positions[a], portfolio.Positions[b]
		if left.UserID != right.UserID {
			return left.UserID < right.UserID
		}
		if left.AssetType != right.AssetType {
			return left.AssetType < right.AssetType
		}
		return left.Ticker < right.Ticker
	})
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
	fetched, fetchErr := s.quotes.Fetch(ctx, []domain.Asset{asset})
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
		return 0, fmt.Errorf("%w: не удалось получить котировку %s, попробуйте позже", domain.ErrValidation, asset.Ticker)
	}
	where := "на CoinGecko"
	if asset.Type == domain.StockAsset {
		where = "на Мосбирже (режим TQBR)"
	}
	return 0, fmt.Errorf("%w: тикер %s не найден %s", domain.ErrValidation, asset.Ticker, where)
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
	var staleDuration, fetchDuration, saveDuration time.Duration
	var staleCount, priceCount int
	skipped := false
	if s.logger != nil {
		defer func() {
			s.logger.Info("обновление котировок", "wait_ms", wait.Milliseconds(), "stale_ms", staleDuration.Milliseconds(), "fetch_ms", fetchDuration.Milliseconds(), "save_ms", saveDuration.Milliseconds(), "assets", staleCount, "prices", priceCount, "skipped", skipped, "total_ms", time.Since(started).Milliseconds(), "error", resultErr)
		}()
	}
	now := s.now()
	if now.Sub(s.lastAttempt) < minRefreshInterval {
		skipped = true
		return nil
	}
	staleStarted := time.Now()
	stale, err := s.repo.StaleAssets(ctx, now.Add(-s.priceTTL))
	staleDuration = time.Since(staleStarted)
	staleCount = len(stale)
	if err != nil || len(stale) == 0 {
		return err
	}
	s.lastAttempt = now
	fetchStarted := time.Now()
	fetched, fetchErr := s.quotes.Fetch(ctx, stale)
	fetchDuration = time.Since(fetchStarted)
	priceCount = len(fetched)
	if len(fetched) > 0 {
		saveStarted := time.Now()
		if err := s.repo.UpsertPrices(ctx, fetched); err != nil {
			saveDuration = time.Since(saveStarted)
			return errors.Join(fetchErr, err)
		}
		saveDuration = time.Since(saveStarted)
	}
	return fetchErr
}

func (s *Service) lotCostRUB(ctx context.Context, position domain.Position, lot domain.Holding) *domain.Money {
	if lot.CostCurrency != domain.RUB && s.rates != nil {
		if rate, err := s.rates.Rate(ctx, string(lot.CostCurrency), lot.BoughtAt.Time); err == nil {
			converted := domain.ConvertAt(lot.Cost, rate)
			return &converted
		}
	}
	return costRUB(position, lot.Cost)
}

func (s *Service) positionCostRUB(ctx context.Context, position domain.Position) *domain.Money {
	var total domain.Money
	for _, lot := range position.Lots {
		cost := s.lotCostRUB(ctx, position, lot)
		if cost == nil {
			return nil
		}
		total += *cost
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

// SetQuantity приводит количество актива к фактическому («у меня сейчас 0,25 ETH»). Сколько за него
// заплачено, не меняется: разница — комиссии сети, стейкинг, ошибка при записи — уходит в прибыль или
// убыток и не трогает деньги на счетах. Количество делится между покупками пропорционально, поэтому даты
// и суммы покупок сохраняются. Количество можно назвать и текущей стоимостью в currency.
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
	result := domain.HoldingReconciliation{AssetType: lots[0].AssetType, Ticker: ticker, Before: total, Lots: len(lots)}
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
		return domain.HoldingReconciliation{}, fmt.Errorf("%w: количество должно быть больше нуля; если актив продан целиком, удали его покупки", domain.ErrValidation)
	}
	result.After = quantity
	if quantity == total {
		return result, nil
	}
	shares := make([]domain.Quantity, len(lots))
	rest := quantity
	for i, lot := range lots[:len(lots)-1] {
		share := new(big.Int).Mul(big.NewInt(int64(lot.Quantity)), big.NewInt(int64(quantity)))
		shares[i] = domain.Quantity(share.Quo(share, big.NewInt(int64(total))).Int64())
		rest -= shares[i]
	}
	shares[len(lots)-1] = rest
	for i, lot := range lots {
		if shares[i] <= 0 {
			return domain.HoldingReconciliation{}, fmt.Errorf("%w: количество слишком мало, чтобы разделить его между %d покупками; удали лишние покупки", domain.ErrValidation, len(lots))
		}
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
