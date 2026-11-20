package invest

import (
	"context"
	"fmt"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"log/slog"
	"regexp"
	"sync"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type Repository interface {
	CreateHolding(context.Context, domain.CreateHolding) (domain.Holding, error)
	ListHoldings(context.Context, *int64) ([]domain.Holding, error)
	UpdateHolding(context.Context, int64, *int64, domain.UpdateHolding) (domain.Holding, error)
	DeleteHolding(context.Context, int64, *int64) (domain.Holding, error)
	StaleAssets(context.Context, time.Time) ([]domain.Asset, error)
	ListPrices(context.Context, []domain.Asset) ([]domain.AssetPrice, error)
	UpsertPrices(context.Context, []domain.AssetPrice) error
	CreateDeposit(context.Context, domain.CreateDeposit) (domain.Deposit, error)
	ListDeposits(context.Context, *int64) ([]domain.Deposit, error)
	CloseDeposit(context.Context, int64, *int64, time.Time) (domain.Deposit, error)
	UpdateDeposit(context.Context, int64, *int64, domain.UpdateDeposit) (domain.Deposit, error)
	AddDepositEvent(context.Context, domain.CreateDepositEvent, ...func(domain.Deposit) error) (domain.DepositEvent, error)
	DeleteDepositEvent(context.Context, int64, *int64, ...func(domain.Deposit, domain.DepositEvent) error) (domain.DepositEvent, error)
	ListOpenings(context.Context, *int64) ([]domain.Opening, error)
	SetOpening(context.Context, domain.Opening) (domain.Opening, error)
}

type Quotes interface {
	Fetch(context.Context, []domain.Asset) ([]domain.AssetPrice, error)
}

type quoteResolver interface {
	Resolve(context.Context, domain.Asset) ([]domain.AssetPrice, error)
}

// Service хранит крипту, акции и вклады. Котировки общие для всех пользователей: при чтении
// портфеля устаревшие цены всех активов обновляются одним запросом на провайдера, не чаще priceTTL.
type Service struct {
	repo     Repository
	quotes   Quotes
	priceTTL time.Duration
	now      func() time.Time
	location *time.Location

	refreshMu   sync.Mutex
	fetchMu     sync.Mutex
	lastAttempt time.Time
	lastErr     error
	rates       *budget.RateCache
	debts       Debts
	accounts    AccountPicker
	logger      *slog.Logger

	history       PriceHistoryRepository
	historySource PriceHistorySource

	maturityStore    MaturityStore
	maturityNotifier MaturityNotifier
}

// AccountPicker выбирает счёт операции: явно указанный (0 — основной), иначе единственный счёт в валюте
// суммы, иначе основной (nil).
type AccountPicker interface {
	PickAccount(ctx context.Context, userID int64, requested *int64, currency string) (*int64, error)
}

// WithAccounts включает привязку покупок и вкладов к счетам.
func (s *Service) WithAccounts(accounts AccountPicker) *Service {
	s.accounts = accounts
	return s
}

// pickAccount выбирает счёт новой операции; без подключённых счетов — основной.
func (s *Service) pickAccount(ctx context.Context, userID int64, requested *int64, currency string) (*int64, error) {
	if s.accounts == nil {
		return nil, nil
	}
	return s.accounts.PickAccount(ctx, userID, requested, currency)
}

// movedAccount проверяет новый счёт существующей операции; 0 — перенести на основной.
func (s *Service) movedAccount(ctx context.Context, owner int64, requested *int64) (*int64, error) {
	if requested == nil {
		return nil, nil
	}
	if s.accounts == nil && *requested != 0 {
		return nil, fmt.Errorf("%w: счета не подключены", domain.ErrValidation)
	}
	picked, err := s.pickAccount(ctx, owner, requested, "")
	if err != nil || picked != nil {
		return picked, err
	}
	main := int64(0)
	return &main, nil
}

type Debts interface {
	Balance(context.Context, int64, time.Time) (domain.DebtBalance, error)
}

const minRefreshInterval = time.Minute

var tickerPattern = regexp.MustCompile(`^[A-Z0-9]{1,15}$`)

func New(repo Repository, quotes Quotes, priceTTL time.Duration, location *time.Location) *Service {
	return &Service{repo: repo, quotes: quotes, priceTTL: priceTTL, now: time.Now, location: location}
}

func (s *Service) WithLogger(logger *slog.Logger) *Service {
	s.logger = logger
	return s
}

func (s *Service) WithRates(rates budget.Rates) *Service {
	s.rates = budget.CacheFor(rates, func() time.Time { return s.now() }, s.today)
	return s
}

func (s *Service) WithDebts(debts Debts) *Service {
	s.debts = debts
	return s
}

func (s *Service) today() time.Time { return budget.DateOnly(s.now().In(s.location), s.location) }

func (s *Service) ParseDate(value string) (time.Time, error) {
	return budget.ParseDate(value, s.location)
}

func (s *Service) rubles(ctx context.Context, amount domain.Money, currency string, date time.Time) (domain.Money, bool) {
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
