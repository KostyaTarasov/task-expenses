package budget

import (
	"context"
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

type savedRates []domain.DailyPrice

func (s savedRates) ListDailyPrices(_ context.Context, assets []domain.Asset, currency domain.Currency, from time.Time) ([]domain.DailyPrice, error) {
	var result []domain.DailyPrice
	for _, price := range s {
		if price.Asset == assets[0] && price.Currency == currency && !price.Day.Before(from) {
			result = append(result, price)
		}
	}
	return result, nil
}

func TestRateCacheReadsSavedRateForExactDay(t *testing.T) {
	day := time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)
	saved := savedRates{{Asset: domain.Asset{Type: domain.FXAsset, Ticker: "USD"}, Currency: domain.RUB, Day: domain.Date{Time: day}, Price: 82_1911_0000}}
	tests := []struct {
		name     string
		currency string
		date     time.Time
		want     domain.Price
		calls    int32
	}{
		{"saved day", "USD", day, 82_1911_0000, 0},
		{"USDT as dollar", "USDT", day, 82_1911_0000, 0},
		{"local midnight", "USD", time.Date(2026, 11, 23, 0, 0, 0, 0, time.FixedZone("+04", 4*60*60)), 82_1911_0000, 0},
		{"day missing in history", "USD", day.AddDate(0, 0, -1), 31_0084_0000, 1},
		{"currency missing in history", "GEL", day, 31_0084_0000, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source := &countingRates{}
			cache := NewRateCache(source, func() time.Time { return day }, func() time.Time { return day }).WithHistory(saved)
			got, err := cache.Rate(context.Background(), tt.currency, tt.date)
			if err != nil || got != tt.want || source.calls.Load() != tt.calls {
				t.Fatalf("rate=%v err=%v calls=%d; want %v and %d calls", got, err, source.calls.Load(), tt.want, tt.calls)
			}
		})
	}
}
