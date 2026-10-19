package service

import (
	"context"
	"sync"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type Rates interface {
	Rate(context.Context, string, time.Time) (domain.Price, error)
}

const todayRateTTL = time.Hour

type cachedRate struct {
	rate    domain.Price
	expires time.Time
}

type rateCache struct {
	rates Rates
	now   func() time.Time
	today func() time.Time

	mu    sync.Mutex
	cache map[string]cachedRate
}

func newRateCache(rates Rates, now, today func() time.Time) *rateCache {
	return &rateCache{rates: rates, now: now, today: today, cache: map[string]cachedRate{}}
}

func (c *rateCache) Rate(ctx context.Context, currency string, date time.Time) (domain.Price, error) {
	day := date.Format("2006-01-02")
	key := currency + day
	c.mu.Lock()
	cached, ok := c.cache[key]
	c.mu.Unlock()
	if ok && (cached.expires.IsZero() || c.now().Before(cached.expires)) {
		return cached.rate, nil
	}
	rate, err := c.rates.Rate(ctx, currency, date)
	if err != nil {
		return 0, err
	}
	entry := cachedRate{rate: rate}
	if day >= c.today().Format("2006-01-02") {
		entry.expires = c.now().Add(todayRateTTL)
	}
	c.mu.Lock()
	c.cache[key] = entry
	c.mu.Unlock()
	return rate, nil
}
