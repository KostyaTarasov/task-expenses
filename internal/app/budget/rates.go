package budget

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

type RateCache struct {
	rates Rates
	now   func() time.Time
	today func() time.Time

	mu    sync.Mutex
	cache map[string]cachedRate
}

func NewRateCache(rates Rates, now, today func() time.Time) *RateCache {
	return &RateCache{rates: rates, now: now, today: today, cache: map[string]cachedRate{}}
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
