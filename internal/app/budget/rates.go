package budget

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type Rates interface {
	Rate(context.Context, string, time.Time) (domain.Price, error)
}

type RateHistory interface {
	ListDailyPrices(context.Context, []domain.Asset, domain.Currency, time.Time) ([]domain.DailyPrice, error)
}

const (
	todayRateTTL   = time.Hour
	rateRetryDelay = time.Minute
)

type cachedRate struct {
	rate    domain.Price
	err     error
	expires time.Time
}

type rateFetch struct {
	done  chan struct{}
	rate  domain.Price
	err   error
	retry bool
}

type RateCache struct {
	rates   Rates
	history RateHistory
	now     func() time.Time
	today   func() time.Time

	mu       sync.Mutex
	cache    map[string]cachedRate
	inFlight map[string]*rateFetch
}

func NewRateCache(rates Rates, now, today func() time.Time) *RateCache {
	return &RateCache{rates: rates, now: now, today: today, cache: map[string]cachedRate{}, inFlight: map[string]*rateFetch{}}
}

func (c *RateCache) WithHistory(history RateHistory) *RateCache {
	c.history = history
	return c
}

// SharedRates — один кэш курсов ЦБ на весь процесс: бюджет, долги и инвестиции берут курс из него, и курс на
// дату скачивается один раз, а не каждым сервисом отдельно.
func SharedRates(rates Rates, location *time.Location) *RateCache {
	return NewRateCache(rates, time.Now, func() time.Time { return DateOnly(time.Now().In(location), location) })
}

// CacheFor — кэш курсов для сервиса: общий используется как есть, чтобы срок свежести сегодняшнего курса
// не складывался из двух кэшей; для обычного источника заводится свой.
func CacheFor(rates Rates, now, today func() time.Time) *RateCache {
	if shared, ok := rates.(*RateCache); ok {
		return shared
	}
	return NewRateCache(rates, now, today)
}

func (c *RateCache) Rate(ctx context.Context, currency string, date time.Time) (domain.Price, error) {
	if currency == "USDT" {
		currency = "USD"
	}
	day := date.Format("2006-01-02")
	key := currency + day
	for {
		c.mu.Lock()
		cached, ok := c.cache[key]
		if ok && (cached.expires.IsZero() || c.now().Before(cached.expires)) {
			c.mu.Unlock()
			return cached.rate, cached.err
		}
		if pending := c.inFlight[key]; pending != nil {
			c.mu.Unlock()
			select {
			case <-ctx.Done():
				return 0, ctx.Err()
			case <-pending.done:
				if err := ctx.Err(); err != nil {
					return 0, err
				}
				if pending.retry {
					continue
				}
				return pending.rate, pending.err
			}
		}
		pending := &rateFetch{done: make(chan struct{})}
		c.inFlight[key] = pending
		c.mu.Unlock()

		rate, err := c.fetch(ctx, currency, date)
		entry := cachedRate{rate: rate}
		if day >= c.today().Format("2006-01-02") {
			entry.expires = c.now().Add(todayRateTTL)
		}
		c.mu.Lock()
		pending.retry = err != nil && ctx.Err() != nil && errors.Is(err, ctx.Err())
		if err != nil {
			rate = 0
			entry = cachedRate{err: err, expires: c.now().Add(rateRetryDelay)}
		}
		if !pending.retry {
			c.cache[key] = entry
		}
		pending.rate, pending.err = rate, err
		delete(c.inFlight, key)
		close(pending.done)
		c.mu.Unlock()
		return rate, err
	}
}

func (c *RateCache) fetch(ctx context.Context, currency string, date time.Time) (domain.Price, error) {
	if c.history != nil {
		day := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.UTC)
		saved, err := c.history.ListDailyPrices(ctx, []domain.Asset{{Type: domain.FXAsset, Ticker: currency}}, domain.RUB, day)
		if err != nil {
			return 0, err
		}
		if len(saved) > 0 && saved[0].Day.Equal(day) {
			return saved[0].Price, nil
		}
	}
	return c.rates.Rate(ctx, currency, date)
}
