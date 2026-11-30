package budget

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type Rates interface {
	Rate(context.Context, string, time.Time) (domain.Price, error)
}

type RateHistory interface {
	DailyPrice(context.Context, domain.Asset, domain.Currency, time.Time) (domain.Price, bool, error)
	UpsertDailyPrices(context.Context, []domain.DailyPrice) error
}

type RateRanges interface {
	RateRange(context.Context, string, time.Time, time.Time) ([]domain.DailyPrice, error)
}

const (
	todayRateTTL     = time.Hour
	rateRetryDelay   = time.Minute
	rateLookbackDays = 15
	ratePreloadDays  = 365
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
	ranges  RateRanges
	network chan struct{}
	now     func() time.Time
	today   func() time.Time

	mu       sync.Mutex
	cache    map[string]cachedRate
	inFlight map[string]*rateFetch
}

func NewRateCache(rates Rates, now, today func() time.Time) *RateCache {
	return &RateCache{rates: rates, network: make(chan struct{}, 1), now: now, today: today, cache: map[string]cachedRate{}, inFlight: map[string]*rateFetch{}}
}

func (c *RateCache) WithHistory(history RateHistory, ranges RateRanges) *RateCache {
	c.history, c.ranges = history, ranges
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
	day := utcDay(date)
	if rate, ok, err := c.saved(ctx, currency, day); err != nil || ok {
		return rate, err
	}
	select {
	case c.network <- struct{}{}:
	case <-ctx.Done():
		return 0, ctx.Err()
	}
	defer func() { <-c.network }()
	if rate, ok, err := c.saved(ctx, currency, day); err != nil || ok {
		return rate, err
	}
	var rangeErr error
	if c.history != nil {
		rate, ok, err := c.loadRange(ctx, currency, day)
		if err == nil && ok {
			return rate, nil
		}
		if err == nil {
			return 0, fmt.Errorf("ЦБ не публиковал курс %s на %s", currency, day.Format("2006-01-02"))
		}
		rangeErr = err
	}
	rate, err := c.rates.Rate(ctx, currency, date)
	if err != nil {
		return 0, errors.Join(rangeErr, err)
	}
	if c.history != nil && day.Before(utcDay(c.today())) {
		if err := c.history.UpsertDailyPrices(ctx, []domain.DailyPrice{rateOn(currency, day, rate)}); err != nil {
			return 0, err
		}
	}
	return rate, nil
}

func (c *RateCache) saved(ctx context.Context, currency string, day time.Time) (domain.Price, bool, error) {
	if c.history == nil {
		return 0, false, nil
	}
	return c.history.DailyPrice(ctx, domain.Asset{Type: domain.FXAsset, Ticker: currency}, domain.RUB, day)
}

func (c *RateCache) loadRange(ctx context.Context, currency string, day time.Time) (domain.Price, bool, error) {
	today := utcDay(c.today())
	from, to := day, day
	if from.After(today) {
		from = today
	}
	if to.Before(today) {
		to = today
	}
	_, known, err := c.saved(ctx, currency, from.AddDate(0, 0, -1))
	if err != nil {
		return 0, false, err
	}
	if !known {
		from = from.AddDate(0, 0, -ratePreloadDays)
	}
	published, err := c.ranges.RateRange(ctx, currency, from.AddDate(0, 0, -rateLookbackDays), to)
	if err != nil {
		return 0, false, err
	}
	daily := fillRates(currency, published, from, to)
	var past []domain.DailyPrice
	var rate domain.Price
	var found bool
	for _, price := range daily {
		if price.Day.Before(today) {
			past = append(past, price)
		}
		if price.Day.Equal(day) {
			rate, found = price.Price, true
		}
	}
	if len(past) > 0 {
		if err := c.history.UpsertDailyPrices(ctx, past); err != nil {
			return 0, false, err
		}
	}
	return rate, found, nil
}

func fillRates(currency string, published []domain.DailyPrice, from, to time.Time) []domain.DailyPrice {
	sort.Slice(published, func(i, j int) bool { return published[i].Day.Before(published[j].Day.Time) })
	var daily []domain.DailyPrice
	next, last := 0, -1
	for day := from; !day.After(to); day = day.AddDate(0, 0, 1) {
		for next < len(published) && !published[next].Day.After(day) {
			last, next = next, next+1
		}
		if last >= 0 && published[last].Day.After(day.AddDate(0, 0, -rateLookbackDays)) {
			daily = append(daily, rateOn(currency, day, published[last].Price))
		}
	}
	return daily
}

func rateOn(currency string, day time.Time, rate domain.Price) domain.DailyPrice {
	return domain.DailyPrice{Asset: domain.Asset{Type: domain.FXAsset, Ticker: currency}, Currency: domain.RUB, Day: domain.Date{Time: day}, Price: rate}
}

func utcDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}
