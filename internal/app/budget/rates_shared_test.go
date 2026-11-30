package budget

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type countingRates struct{ calls atomic.Int32 }

func (c *countingRates) Rate(context.Context, string, time.Time) (domain.Price, error) {
	c.calls.Add(1)
	return 31_0084_0000, nil
}

func TestSharedRatesAreFetchedOnceForAllServices(t *testing.T) {
	source := &countingRates{}
	shared := SharedRates(source, time.UTC)
	now, today := time.Now, func() time.Time { return DateOnly(time.Now(), time.UTC) }
	first, second := CacheFor(shared, now, today), CacheFor(shared, now, today)
	if first != shared || second != shared {
		t.Fatal("services must use the shared cache itself, not a cache on top of it")
	}
	for _, cache := range []*RateCache{first, second, shared} {
		if _, err := cache.Rate(context.Background(), "GEL", today()); err != nil {
			t.Fatal(err)
		}
	}
	if source.calls.Load() != 1 {
		t.Fatalf("rate fetched %d times; want once", source.calls.Load())
	}
	// Обычный источник по-прежнему получает свой кэш.
	if own := CacheFor(source, now, today); own == shared {
		t.Fatal("plain source got the shared cache")
	}
}

type savedRates struct {
	mu     sync.Mutex
	prices map[string]domain.Price
}

func (s *savedRates) DailyPrice(_ context.Context, asset domain.Asset, currency domain.Currency, day time.Time) (domain.Price, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	price, ok := s.prices[asset.Ticker+day.Format("2006-01-02")]
	return price, ok && asset.Type == domain.FXAsset && currency == domain.RUB, nil
}

func (s *savedRates) UpsertDailyPrices(_ context.Context, prices []domain.DailyPrice) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, price := range prices {
		s.prices[price.Ticker+price.Day.Format("2006-01-02")] = price.Price
	}
	return nil
}

type publishedRates struct {
	calls   atomic.Int32
	from    time.Time
	records []domain.DailyPrice
	err     error
}

func (p *publishedRates) RateRange(_ context.Context, currency string, from, to time.Time) ([]domain.DailyPrice, error) {
	p.calls.Add(1)
	p.from = from
	var result []domain.DailyPrice
	for _, record := range p.records {
		if record.Ticker == currency && !record.Day.Before(from) && !record.Day.After(to) {
			result = append(result, record)
		}
	}
	return result, p.err
}

func TestRateCacheUsesSavedAndPublishedRates(t *testing.T) {
	today := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	date := func(value string) time.Time {
		day, err := time.Parse("2006-01-02", value)
		if err != nil {
			t.Fatal(err)
		}
		return day
	}
	published := []domain.DailyPrice{
		rateOn("USD", date("2024-03-14"), 91_0000_0000),
		rateOn("USD", date("2025-12-31"), 76_0000_0000),
		rateOn("USD", date("2026-01-13"), 77_0000_0000),
		rateOn("USD", date("2026-11-27"), 82_1265_0000),
		rateOn("USD", date("2026-11-28"), 82_2732_0000),
	}
	tests := []struct {
		name       string
		currency   string
		date       time.Time
		rangeErr   error
		want       domain.Price
		wantErr    bool
		rangeCalls int32
		mirror     int32
		saved      []string
		notSaved   []string
	}{
		{name: "saved day", currency: "USD", date: date("2026-11-23"), want: 82_1911_0000},
		{name: "USDT as dollar", currency: "USDT", date: date("2026-11-23"), want: 82_1911_0000},
		{name: "local midnight", currency: "USD", date: time.Date(2026, 11, 23, 0, 0, 0, 0, time.FixedZone("+04", 4*60*60)), want: 82_1911_0000},
		{name: "sunday from last published day and year saved", currency: "USD", date: date("2026-11-29"), want: 82_2732_0000, rangeCalls: 1, saved: []string{"2026-01-01", "2026-11-28", "2026-11-29"}, notSaved: []string{"2026-11-30"}},
		{name: "new year pause", currency: "USD", date: date("2026-01-12"), want: 76_0000_0000, rangeCalls: 1},
		{name: "older than a year", currency: "USD", date: date("2024-03-17"), want: 91_0000_0000, rangeCalls: 1, saved: []string{"2024-03-17"}},
		{name: "today is not saved", currency: "USD", date: today, want: 82_2732_0000, rangeCalls: 1, notSaved: []string{"2026-11-30"}},
		{name: "no published rate", currency: "GEL", date: date("2026-11-27"), wantErr: true, rangeCalls: 1},
		{name: "mirror when range fails", currency: "GEL", date: date("2026-11-27"), rangeErr: errors.New("cbr.ru unavailable"), want: 31_0084_0000, rangeCalls: 1, mirror: 1, saved: []string{"2026-11-27"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			history := &savedRates{prices: map[string]domain.Price{"USD2026-11-23": 82_1911_0000}}
			ranges := &publishedRates{records: published, err: tt.rangeErr}
			mirror := &countingRates{}
			cache := NewRateCache(mirror, func() time.Time { return today }, func() time.Time { return today }).WithHistory(history, ranges)
			got, err := cache.Rate(context.Background(), tt.currency, tt.date)
			if (err != nil) != tt.wantErr || got != tt.want || ranges.calls.Load() != tt.rangeCalls || mirror.calls.Load() != tt.mirror {
				t.Fatalf("rate=%v err=%v range calls=%d mirror calls=%d", got, err, ranges.calls.Load(), mirror.calls.Load())
			}
			ticker := strings.Replace(tt.currency, "USDT", "USD", 1)
			for _, day := range tt.saved {
				if _, ok := history.prices[ticker+day]; !ok {
					t.Errorf("%s is not saved", day)
				}
			}
			for _, day := range tt.notSaved {
				if _, ok := history.prices[ticker+day]; ok {
					t.Errorf("%s is saved", day)
				}
			}
		})
	}
}

func TestRateCacheLoadsYearBehindRequestedDay(t *testing.T) {
	today := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	date := func(year int, month time.Month, day int) time.Time {
		return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	}
	ranges := &publishedRates{records: []domain.DailyPrice{
		rateOn("GEL", date(2023, 3, 5), 28_0000_0000),
		rateOn("GEL", date(2023, 6, 1), 29_0000_0000),
		rateOn("GEL", date(2024, 3, 14), 30_0000_0000),
	}}
	history := &savedRates{prices: map[string]domain.Price{}}
	cache := NewRateCache(&countingRates{}, func() time.Time { return today }, func() time.Time { return today }).WithHistory(history, ranges)
	for _, day := range []time.Time{date(2024, 3, 17), date(2024, 3, 16), date(2023, 6, 6), date(2023, 3, 10)} {
		if _, err := cache.Rate(context.Background(), "GEL", day); err != nil {
			t.Fatalf("%s: %v", day.Format("2006-01-02"), err)
		}
	}
	if ranges.calls.Load() != 2 {
		t.Fatalf("range calls=%d; want 2", ranges.calls.Load())
	}
}

func TestRateCacheLoadsOnlyRecentDaysWhenYesterdayIsSaved(t *testing.T) {
	today := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	ranges := &publishedRates{records: []domain.DailyPrice{rateOn("GEL", today.AddDate(0, 0, -2), 30_4101_0000)}}
	history := &savedRates{prices: map[string]domain.Price{"GEL2026-11-29": 30_4101_0000}}
	cache := NewRateCache(&countingRates{}, func() time.Time { return today }, func() time.Time { return today }).WithHistory(history, ranges)
	if rate, err := cache.Rate(context.Background(), "GEL", today); err != nil || rate != 30_4101_0000 {
		t.Fatalf("rate=%v err=%v", rate, err)
	}
	if want := today.AddDate(0, 0, -rateLookbackDays); !ranges.from.Equal(want) {
		t.Fatalf("range from=%s; want %s", ranges.from.Format("2006-01-02"), want.Format("2006-01-02"))
	}
}
