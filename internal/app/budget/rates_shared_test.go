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
