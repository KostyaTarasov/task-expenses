package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type InvestmentRepository interface {
	CreateHolding(context.Context, domain.CreateHolding) (domain.Holding, error)
	ListHoldings(context.Context, *int64) ([]domain.Holding, error)
	UpdateHolding(context.Context, int64, *int64, domain.UpdateHolding) (domain.Holding, error)
	DeleteHolding(context.Context, int64, *int64) (domain.Holding, error)
	StaleAssets(context.Context, time.Time) ([]domain.Asset, error)
	ListPrices(context.Context, []domain.Asset) ([]domain.AssetPrice, error)
	UpsertPrices(context.Context, []domain.AssetPrice) error
	CreateDeposit(context.Context, domain.CreateDeposit) (domain.Deposit, error)
	ListDeposits(context.Context, *int64) ([]domain.Deposit, error)
	DeleteDeposit(context.Context, int64, *int64) (domain.Deposit, error)
	UpdateDeposit(context.Context, int64, *int64, domain.UpdateDeposit) (domain.Deposit, error)
	ListOpenings(context.Context, *int64) ([]domain.Opening, error)
	SetOpening(context.Context, domain.Opening) (domain.Opening, error)
}

type Quotes interface {
	Fetch(context.Context, []domain.Asset) ([]domain.AssetPrice, error)
}

// Investments хранит крипту, акции и вклады. Котировки общие для всех пользователей: при чтении
// портфеля устаревшие цены всех активов обновляются одним запросом на провайдера, не чаще priceTTL.
type Investments struct {
	repo     InvestmentRepository
	quotes   Quotes
	priceTTL time.Duration
	now      func() time.Time
	location *time.Location

	refreshMu   sync.Mutex
	fetchMu     sync.Mutex
	lastAttempt time.Time
	rates       *rateCache
}

const minRefreshInterval = time.Minute

var tickerPattern = regexp.MustCompile(`^[A-Z0-9]{1,15}$`)

func NewInvestments(repo InvestmentRepository, quotes Quotes, priceTTL time.Duration, location *time.Location) *Investments {
	return &Investments{repo: repo, quotes: quotes, priceTTL: priceTTL, now: time.Now, location: location}
}

func (s *Investments) WithRates(rates Rates) *Investments {
	s.rates = newRateCache(rates, func() time.Time { return s.now() }, s.today)
	return s
}

func (s *Investments) today() time.Time { return dateOnly(s.now().In(s.location), s.location) }

func (s *Investments) CreateHolding(ctx context.Context, in domain.CreateHolding) (domain.Holding, error) {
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
			start = openings[0].StartedAt
		}
		in.BoughtAt = start.AddDate(0, 0, -1)
		in.PreStart = true
		in.Comment = withNote(in.Comment, "дата покупки неизвестна, куплено до начала учёта")
	}
	if in.BoughtAt.IsZero() {
		in.BoughtAt = s.today()
	}
	if !validDate(in.BoughtAt) {
		return domain.Holding{}, fmt.Errorf("%w: дата покупки должна быть в формате YYYY-MM-DD", domain.ErrValidation)
	}
	in.BoughtAt = dateOnly(in.BoughtAt, s.location)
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
	if !in.AllowDuplicate {
		holdings, err := s.repo.ListHoldings(ctx, &in.UserID)
		if err != nil {
			return domain.Holding{}, err
		}
		for _, h := range holdings {
			same := h.AssetType == in.AssetType && h.Ticker == in.Ticker && h.BoughtAt.Format("2006-01-02") == in.BoughtAt.Format("2006-01-02") && (h.Quantity == in.Quantity || h.Cost == in.Cost && h.CostCurrency == in.CostCurrency)
			if same && s.now().Sub(h.CreatedAt) < duplicateWindow {
				return domain.Holding{}, fmt.Errorf("%w: покупка %s %s за %s", domain.ErrDuplicate, h.Ticker, h.Quantity, h.BoughtAt.Format("2006-01-02"))
			}
		}
	}
	return s.repo.CreateHolding(ctx, in)
}

// currentPrice проверяет, что тикер существует, и заодно кладёт его цену в общий кэш.
func (s *Investments) cachedPrice(ctx context.Context, asset domain.Asset, currency domain.Currency) (domain.Price, bool, bool, error) {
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

func (s *Investments) currentPrice(ctx context.Context, asset domain.Asset, currency domain.Currency) (domain.Price, error) {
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

func (s *Investments) UpdateHolding(ctx context.Context, id int64, userID *int64, in domain.UpdateHolding) (domain.Holding, error) {
	if id <= 0 {
		return domain.Holding{}, fmt.Errorf("%w: некорректный ID актива", domain.ErrValidation)
	}
	if in.Quantity == nil && in.Cost == nil && in.CostCurrency == nil && in.BoughtAt == nil && in.Comment == nil {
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
		if !validDate(*in.BoughtAt) {
			return domain.Holding{}, fmt.Errorf("%w: дата покупки должна быть в формате YYYY-MM-DD", domain.ErrValidation)
		}
		date := dateOnly(*in.BoughtAt, s.location)
		in.BoughtAt = &date
	}
	return s.repo.UpdateHolding(ctx, id, userID, in)
}

func (s *Investments) DeleteHolding(ctx context.Context, id int64, userID *int64) (domain.Holding, error) {
	if id <= 0 {
		return domain.Holding{}, fmt.Errorf("%w: некорректный ID актива", domain.ErrValidation)
	}
	return s.repo.DeleteHolding(ctx, id, userID)
}

// Portfolio собирает позиции; userID == nil — все пользователи (веб-панель).
func (s *Investments) Portfolio(ctx context.Context, userID *int64) (domain.Portfolio, error) {
	return s.portfolio(ctx, userID, true)
}

// portfolio без refresh использует только сохранённые цены и не ходит во внешние API.
func (s *Investments) portfolio(ctx context.Context, userID *int64, refresh bool) (domain.Portfolio, error) {
	if userID != nil && *userID <= 0 {
		return domain.Portfolio{}, fmt.Errorf("%w: некорректный user_id", domain.ErrValidation)
	}
	holdings, err := s.repo.ListHoldings(ctx, userID)
	if err != nil {
		return domain.Portfolio{}, err
	}
	portfolio := domain.Portfolio{Positions: []domain.Position{}}
	if len(holdings) == 0 {
		return portfolio, nil
	}
	if refresh {
		if err := s.refreshPrices(ctx); err != nil {
			portfolio.Warning = "Не удалось обновить часть котировок, показаны последние сохранённые цены"
		}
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
	prices, err := s.repo.ListPrices(ctx, assets)
	if err != nil {
		return domain.Portfolio{}, err
	}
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
		position.CostRUB = s.positionCostRUB(ctx, *position)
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
	return portfolio, nil
}

// refreshPrices обновляет разом все устаревшие котировки всех пользователей. Мьютекс не даёт
// параллельным запросам дублировать обращения к API, а minRefreshInterval защищает от повторов
// при недоступном провайдере или несуществующем тикере.
func (s *Investments) refreshPrices(ctx context.Context) error {
	if s.quotes == nil {
		return nil
	}
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	now := s.now()
	if now.Sub(s.lastAttempt) < minRefreshInterval {
		return nil
	}
	stale, err := s.repo.StaleAssets(ctx, now.Add(-s.priceTTL))
	if err != nil || len(stale) == 0 {
		return err
	}
	s.lastAttempt = now
	fetched, fetchErr := s.quotes.Fetch(ctx, stale)
	if len(fetched) > 0 {
		if err := s.repo.UpsertPrices(ctx, fetched); err != nil {
			return errors.Join(fetchErr, err)
		}
	}
	return fetchErr
}

func (s *Investments) CreateDeposit(ctx context.Context, in domain.CreateDeposit) (domain.DepositView, error) {
	if in.UserID <= 0 {
		return domain.DepositView{}, fmt.Errorf("%w: требуется user_id", domain.ErrValidation)
	}
	if !in.Principal.Valid() {
		return domain.DepositView{}, fmt.Errorf("%w: сумма вклада должна быть больше нуля", domain.ErrValidation)
	}
	if in.RateBP <= 0 || in.RateBP > 100000 {
		return domain.DepositView{}, fmt.Errorf("%w: ставка должна быть от 0.01%% до 1000%%", domain.ErrValidation)
	}
	if in.Payout == "" {
		in.Payout = domain.PayoutMonthly
	}
	if !in.Payout.Valid() {
		return domain.DepositView{}, fmt.Errorf("%w: период выплат: daily, monthly, quarterly, yearly или end", domain.ErrValidation)
	}
	if in.TermMonths != nil && (*in.TermMonths < 1 || *in.TermMonths > 120) {
		return domain.DepositView{}, fmt.Errorf("%w: срок вклада должен быть от 1 до 120 месяцев", domain.ErrValidation)
	}
	if in.Payout == domain.PayoutAtEnd && in.TermMonths == nil {
		return domain.DepositView{}, fmt.Errorf("%w: для выплаты в конце срока укажите срок в месяцах", domain.ErrValidation)
	}
	if in.MaturityAt != nil {
		if !validDate(*in.MaturityAt) {
			return domain.DepositView{}, fmt.Errorf("%w: дата окончания должна быть в формате YYYY-MM-DD", domain.ErrValidation)
		}
		maturity := dateOnly(*in.MaturityAt, s.location)
		switch {
		case in.OpenedAt.IsZero() && in.TermMonths != nil:
			in.OpenedAt = domain.AddMonths(maturity, -*in.TermMonths)
			in.OpenedUnknown = false
		case !in.OpenedAt.IsZero() && in.TermMonths == nil:
			months, exact := domain.MonthsBetween(dateOnly(in.OpenedAt, s.location), maturity)
			if !exact {
				return domain.DepositView{}, fmt.Errorf("%w: между датой открытия и окончания должно быть целое число месяцев, укажите срок", domain.ErrValidation)
			}
			in.TermMonths = &months
		}
	}
	if in.OpenedUnknown {
		in.OpenedAt = s.today()
		in.PreStart = true
		in.Comment = withNote(in.Comment, "дата открытия неизвестна, проценты считаются с даты записи")
	}
	if in.OpenedAt.IsZero() {
		in.OpenedAt = s.today()
	}
	if !validDate(in.OpenedAt) {
		return domain.DepositView{}, fmt.Errorf("%w: дата открытия должна быть в формате YYYY-MM-DD", domain.ErrValidation)
	}
	in.OpenedAt = dateOnly(in.OpenedAt, s.location)
	in.Bank = strings.TrimSpace(in.Bank)
	currency, err := s.depositCurrency(ctx, in.Currency)
	if err != nil {
		return domain.DepositView{}, err
	}
	in.Currency = currency
	if !in.AllowDuplicate {
		existing, err := s.repo.ListDeposits(ctx, &in.UserID)
		if err != nil {
			return domain.DepositView{}, err
		}
		for _, d := range existing {
			if d.Principal == in.Principal && d.RateBP == in.RateBP && d.OpenedAt.Format("2006-01-02") == in.OpenedAt.Format("2006-01-02") && s.now().Sub(d.CreatedAt) < duplicateWindow {
				return domain.DepositView{}, fmt.Errorf("%w: вклад %s ₽ под %d.%02d%% от %s", domain.ErrDuplicate, d.Principal, d.RateBP/100, d.RateBP%100, d.OpenedAt.Format("2006-01-02"))
			}
		}
	}
	deposit, err := s.repo.CreateDeposit(ctx, in)
	if err != nil {
		return domain.DepositView{}, err
	}
	return s.depositView(ctx, deposit), nil
}

func (s *Investments) ListDeposits(ctx context.Context, userID *int64) ([]domain.DepositView, error) {
	if userID != nil && *userID <= 0 {
		return nil, fmt.Errorf("%w: некорректный user_id", domain.ErrValidation)
	}
	deposits, err := s.repo.ListDeposits(ctx, userID)
	if err != nil {
		return nil, err
	}
	views := make([]domain.DepositView, 0, len(deposits))
	for _, deposit := range deposits {
		views = append(views, s.depositView(ctx, deposit))
	}
	return views, nil
}

func (s *Investments) UpdateDeposit(ctx context.Context, id int64, userID *int64, in domain.UpdateDeposit) (domain.DepositView, error) {
	if id <= 0 {
		return domain.DepositView{}, fmt.Errorf("%w: некорректный ID вклада", domain.ErrValidation)
	}
	if in == (domain.UpdateDeposit{}) {
		return domain.DepositView{}, fmt.Errorf("%w: нужно указать хотя бы одно поле для изменения", domain.ErrValidation)
	}
	if in.Principal != nil && !in.Principal.Valid() {
		return domain.DepositView{}, fmt.Errorf("%w: сумма вклада должна быть больше нуля", domain.ErrValidation)
	}
	if in.RateBP != nil && (*in.RateBP <= 0 || *in.RateBP > 100000) {
		return domain.DepositView{}, fmt.Errorf("%w: ставка должна быть от 0.01%% до 1000%%", domain.ErrValidation)
	}
	if in.Payout != nil && !in.Payout.Valid() {
		return domain.DepositView{}, fmt.Errorf("%w: период выплат: daily, monthly, quarterly, yearly или end", domain.ErrValidation)
	}
	if in.TermMonths != nil && (*in.TermMonths < 1 || *in.TermMonths > 120) {
		return domain.DepositView{}, fmt.Errorf("%w: срок вклада должен быть от 1 до 120 месяцев", domain.ErrValidation)
	}
	if in.OpenedAt != nil {
		if !validDate(*in.OpenedAt) {
			return domain.DepositView{}, fmt.Errorf("%w: дата открытия должна быть в формате YYYY-MM-DD", domain.ErrValidation)
		}
		date := dateOnly(*in.OpenedAt, s.location)
		in.OpenedAt = &date
	}
	if in.Bank != nil {
		bank := strings.TrimSpace(*in.Bank)
		in.Bank = &bank
	}
	if strings.TrimSpace(in.Currency) != "" {
		currency, err := s.depositCurrency(ctx, in.Currency)
		if err != nil {
			return domain.DepositView{}, err
		}
		in.Currency = currency
	}
	deposit, err := s.repo.UpdateDeposit(ctx, id, userID, in)
	if err != nil {
		return domain.DepositView{}, err
	}
	return domain.DepositView{Deposit: deposit, State: deposit.StateAt(s.today())}, nil
}

func (s *Investments) depositCurrency(ctx context.Context, currency string) (string, error) {
	currency = strings.ToUpper(strings.TrimSpace(currency))
	if currency == "" || currency == "RUB" {
		return "RUB", nil
	}
	if !currencyPattern.MatchString(currency) {
		return "", fmt.Errorf("%w: код валюты должен состоять из трёх латинских букв, например GEL", domain.ErrValidation)
	}
	if s.rates == nil {
		return "", fmt.Errorf("%w: вклады в валюте не поддерживаются, укажите сумму в рублях", domain.ErrValidation)
	}
	if _, err := s.rates.Rate(ctx, currency, s.today()); err != nil {
		return "", fmt.Errorf("%w: не удалось получить курс %s", domain.ErrValidation, currency)
	}
	return currency, nil
}

func (s *Investments) rubles(ctx context.Context, amount domain.Money, currency string, date time.Time) (domain.Money, bool) {
	if currency == "" || currency == "RUB" {
		return amount, true
	}
	if s.rates == nil {
		return 0, false
	}
	rate, err := s.rates.Rate(ctx, currency, date)
	if err != nil {
		return 0, false
	}
	return domain.ConvertAt(amount, rate), true
}

func (s *Investments) depositView(ctx context.Context, deposit domain.Deposit) domain.DepositView {
	view := domain.DepositView{Deposit: deposit, State: deposit.StateAt(s.today())}
	if value, ok := s.rubles(ctx, view.State.Balance+view.State.AccruedInterest, deposit.Currency, s.today()); ok {
		view.ValueRUB = &value
	}
	return view
}

func (s *Investments) DeleteDeposit(ctx context.Context, id int64, userID *int64) (domain.Deposit, error) {
	if id <= 0 {
		return domain.Deposit{}, fmt.Errorf("%w: некорректный ID вклада", domain.ErrValidation)
	}
	return s.repo.DeleteDeposit(ctx, id, userID)
}

// NetWorth считает капитал: summary — доходы и расходы за всё время для того же пользователя.
func (s *Investments) NetWorth(ctx context.Context, userID *int64, summary domain.Summary) (domain.NetWorth, error) {
	portfolio, err := s.Portfolio(ctx, userID)
	if err != nil {
		return domain.NetWorth{}, err
	}
	deposits, err := s.ListDeposits(ctx, userID)
	if err != nil {
		return domain.NetWorth{}, err
	}
	openings, err := s.openings(ctx, userID)
	if err != nil {
		return domain.NetWorth{}, err
	}
	worth := domain.NetWorth{IncomeAmount: summary.IncomeAmount, ExpenseAmount: summary.ExpenseAmount, Warning: portfolio.Warning}
	for _, opening := range openings {
		worth.OpeningCash += opening.Cash
	}
	for _, position := range portfolio.Positions {
		if position.ValueRUB == nil {
			worth.Warning = "Для части активов нет котировок, они не учтены в итоге"
			continue
		}
		worth.AssetsValue += *position.ValueRUB
		if position.AssetType == domain.CryptoAsset {
			worth.CryptoValue += *position.ValueRUB
		} else {
			worth.StocksValue += *position.ValueRUB
		}
		for _, lot := range position.Lots {
			if openings[lot.UserID].Owned(lot.PreStart, lot.BoughtAt) {
				continue
			}
			if cost := s.lotCostRUB(ctx, position, lot); cost != nil {
				worth.InvestedInAssets += *cost
			}
		}
	}
	today := s.today()
	for _, deposit := range deposits {
		if deposit.ValueRUB == nil {
			worth.Warning = "Для части вкладов нет курса валюты, они не учтены в итоге"
			continue
		}
		worth.DepositsValue += *deposit.ValueRUB
		opening := openings[deposit.UserID]
		paid := deposit.State.PaidInterest
		if opening.Owned(deposit.PreStart, deposit.OpenedAt) {
			// Вклад был до начала учёта: на карту с тех пор пришли только выплаты после старта.
			paid -= deposit.StateAt(minDate(opening.StartedAt, today)).PaidInterest
		} else if principal, ok := s.rubles(ctx, deposit.Principal, deposit.Currency, deposit.OpenedAt); ok {
			worth.InvestedInDeposits += principal
		}
		if paidRUB, ok := s.rubles(ctx, paid, deposit.Currency, today); ok {
			worth.DepositPaidOut += paidRUB
		}
	}
	worth.FreeCash = worth.OpeningCash + worth.IncomeAmount - worth.ExpenseAmount - worth.InvestedInAssets - worth.InvestedInDeposits + worth.DepositPaidOut
	worth.Total = worth.FreeCash + worth.AssetsValue + worth.DepositsValue
	return worth, nil
}

func minDate(a, b time.Time) time.Time {
	if a.Format("2006-01-02") < b.Format("2006-01-02") {
		return a
	}
	return b
}

func (s *Investments) openings(ctx context.Context, userID *int64) (map[int64]domain.Opening, error) {
	list, err := s.repo.ListOpenings(ctx, userID)
	if err != nil {
		return nil, err
	}
	openings := make(map[int64]domain.Opening, len(list))
	for _, opening := range list {
		openings[opening.UserID] = opening
	}
	return openings, nil
}

func (s *Investments) Openings(ctx context.Context, userID *int64) ([]domain.Opening, error) {
	if userID != nil && *userID <= 0 {
		return nil, fmt.Errorf("%w: некорректный user_id", domain.ErrValidation)
	}
	return s.repo.ListOpenings(ctx, userID)
}

// SetOpening записывает деньги на руках к началу учёта; без даты началом учёта считается сегодня.
func (s *Investments) SetOpening(ctx context.Context, in domain.Opening) (domain.Opening, error) {
	if in.UserID <= 0 {
		return domain.Opening{}, fmt.Errorf("%w: требуется user_id", domain.ErrValidation)
	}
	if in.Cash < 0 {
		return domain.Opening{}, fmt.Errorf("%w: стартовая сумма не может быть отрицательной", domain.ErrValidation)
	}
	if in.StartedAt.IsZero() {
		in.StartedAt = s.today()
		existing, err := s.repo.ListOpenings(ctx, &in.UserID)
		if err != nil {
			return domain.Opening{}, err
		}
		if len(existing) > 0 && !existing[0].StartedAt.IsZero() {
			in.StartedAt = existing[0].StartedAt
		}
	}
	if !validDate(in.StartedAt) {
		return domain.Opening{}, fmt.Errorf("%w: дата начала учёта должна быть в формате YYYY-MM-DD", domain.ErrValidation)
	}
	in.StartedAt = dateOnly(in.StartedAt, s.location)
	if in.StartedAt.After(s.today()) {
		return domain.Opening{}, fmt.Errorf("%w: дата начала учёта не может быть в будущем", domain.ErrValidation)
	}
	if currency := strings.ToUpper(strings.TrimSpace(in.Currency)); currency != "" && currency != "RUB" {
		if !currencyPattern.MatchString(currency) {
			return domain.Opening{}, fmt.Errorf("%w: код валюты должен состоять из трёх латинских букв, например GEL", domain.ErrValidation)
		}
		if s.rates == nil {
			return domain.Opening{}, fmt.Errorf("%w: суммы в валюте не поддерживаются, укажите сумму в рублях", domain.ErrValidation)
		}
		rate, err := s.rates.Rate(ctx, currency, in.StartedAt)
		if err != nil {
			return domain.Opening{}, fmt.Errorf("%w: не удалось получить курс %s, укажите сумму в рублях", domain.ErrValidation, currency)
		}
		in.Cash = domain.ConvertAt(in.Cash, rate)
	}
	return s.repo.SetOpening(ctx, in)
}

func (s *Investments) lotCostRUB(ctx context.Context, position domain.Position, lot domain.Holding) *domain.Money {
	if lot.CostCurrency != domain.RUB && s.rates != nil {
		if rate, err := s.rates.Rate(ctx, string(lot.CostCurrency), lot.BoughtAt); err == nil {
			converted := domain.ConvertAt(lot.Cost, rate)
			return &converted
		}
	}
	return costRUB(position, lot.Cost)
}

func (s *Investments) positionCostRUB(ctx context.Context, position domain.Position) *domain.Money {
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

// Budget считает, куда ушли деньги за период; summary — доходы и расходы за тот же период.
func (s *Investments) Budget(ctx context.Context, userID *int64, from, to *time.Time, summary domain.Summary) (domain.Budget, error) {
	if from != nil && !validDate(*from) || to != nil && !validDate(*to) {
		return domain.Budget{}, fmt.Errorf("%w: даты должны быть в формате YYYY-MM-DD", domain.ErrValidation)
	}
	inPeriod := func(date time.Time) bool {
		day := date.Format("2006-01-02")
		return (from == nil || day >= from.Format("2006-01-02")) && (to == nil || day <= to.Format("2006-01-02"))
	}
	portfolio, err := s.portfolio(ctx, userID, false)
	if err != nil {
		return domain.Budget{}, err
	}
	deposits, err := s.repo.ListDeposits(ctx, userID)
	if err != nil {
		return domain.Budget{}, err
	}
	openings, err := s.openings(ctx, userID)
	if err != nil {
		return domain.Budget{}, err
	}
	budget := domain.Budget{IncomeAmount: summary.IncomeAmount, ExpenseAmount: summary.ExpenseAmount}
	for _, position := range portfolio.Positions {
		for _, lot := range position.Lots {
			if !inPeriod(lot.BoughtAt) || openings[lot.UserID].Owned(lot.PreStart, lot.BoughtAt) {
				continue
			}
			if cost := s.lotCostRUB(ctx, position, lot); cost != nil {
				budget.InvestedInAssets += *cost
			} else {
				budget.Warning = "Для части валютных покупок нет курса, они не учтены во вложениях"
			}
		}
	}
	upper := s.today()
	if to != nil && to.Format("2006-01-02") < upper.Format("2006-01-02") {
		upper = *to
	}
	for _, deposit := range deposits {
		opening := openings[deposit.UserID]
		if inPeriod(deposit.OpenedAt) && !opening.Owned(deposit.PreStart, deposit.OpenedAt) {
			if principal, ok := s.rubles(ctx, deposit.Principal, deposit.Currency, deposit.OpenedAt); ok {
				budget.InvestedInDeposits += principal
			}
		}
		lower := deposit.OpenedAt.AddDate(0, 0, -1)
		if from != nil {
			lower = from.AddDate(0, 0, -1)
		}
		if opening.Owned(deposit.PreStart, deposit.OpenedAt) && lower.Format("2006-01-02") < opening.StartedAt.Format("2006-01-02") {
			lower = opening.StartedAt
		}
		if lower.Format("2006-01-02") < upper.Format("2006-01-02") {
			if paid, ok := s.rubles(ctx, deposit.StateAt(upper).PaidInterest-deposit.StateAt(lower).PaidInterest, deposit.Currency, upper); ok {
				budget.DepositPaidOut += paid
			}
		}
	}
	budget.Saved = budget.IncomeAmount - budget.ExpenseAmount
	budget.FreeCash = budget.Saved - budget.InvestedInAssets - budget.InvestedInDeposits + budget.DepositPaidOut
	return budget, nil
}
