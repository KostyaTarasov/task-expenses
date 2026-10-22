package invest

import (
	"context"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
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
	ListOpenings(context.Context, *int64) ([]domain.Opening, error)
	SetOpening(context.Context, domain.Opening) (domain.Opening, error)
}

type Quotes interface {
	Fetch(context.Context, []domain.Asset) ([]domain.AssetPrice, error)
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
	rates       *budget.RateCache
	debts       Debts
}

type Debts interface {
	Balance(context.Context, int64, time.Time) (domain.DebtBalance, error)
}

const minRefreshInterval = time.Minute

var tickerPattern = regexp.MustCompile(`^[A-Z0-9]{1,15}$`)

func New(repo Repository, quotes Quotes, priceTTL time.Duration, location *time.Location) *Service {
	return &Service{repo: repo, quotes: quotes, priceTTL: priceTTL, now: time.Now, location: location}
}

func (s *Service) WithRates(rates budget.Rates) *Service {
	s.rates = budget.NewRateCache(rates, func() time.Time { return s.now() }, s.today)
	return s
}

func (s *Service) WithDebts(debts Debts) *Service {
	s.debts = debts
	return s
}

func (s *Service) today() time.Time { return budget.DateOnly(s.now().In(s.location), s.location) }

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

func minDate(a, b time.Time) time.Time {
	if a.Format("2006-01-02") < b.Format("2006-01-02") {
		return a
	}
	return b
}
