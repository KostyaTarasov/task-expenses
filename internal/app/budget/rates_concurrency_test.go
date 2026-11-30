package budget

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type rateSourceFunc func(context.Context, string, time.Time) (domain.Price, error)

func (f rateSourceFunc) Rate(ctx context.Context, currency string, date time.Time) (domain.Price, error) {
	return f(ctx, currency, date)
}

type waitingRateContext struct {
	context.Context
	waiting chan struct{}
	once    sync.Once
}

func (c *waitingRateContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.waiting) })
	return c.Context.Done()
}

type rateResult struct {
	value domain.Price
	err   error
}

func startRate(cache *RateCache, ctx context.Context, currency string, date time.Time) <-chan rateResult {
	result := make(chan rateResult, 1)
	go func() { value, err := cache.Rate(ctx, currency, date); result <- rateResult{value, err} }()
	return result
}
func testRateCache(source Rates) (*RateCache, time.Time) {
	day := time.Date(2026, 10, 28, 0, 0, 0, 0, time.UTC)
	return NewRateCache(source, func() time.Time { return day }, func() time.Time { return day }), day
}
func awaitRate(t *testing.T, ctx context.Context, result <-chan rateResult) rateResult {
	t.Helper()
	select {
	case got := <-result:
		return got
	case <-ctx.Done():
		t.Fatal("rate request did not complete")
		return rateResult{}
	}
}
func awaitRateSignal(t *testing.T, ctx context.Context, signal <-chan struct{}) {
	t.Helper()
	select {
	case <-signal:
	case <-ctx.Done():
		t.Fatal("rate request did not reach expected state")
	}
}

func TestRateCacheCoalescesConcurrentRequests(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	started, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	cache, day := testRateCache(rateSourceFunc(func(ctx context.Context, _ string, _ time.Time) (domain.Price, error) {
		if calls.Add(1) == 1 {
			close(started)
		}
		select {
		case <-release:
			return 31_0084_0000, nil
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}))
	leader := startRate(cache, ctx, "GEL", day)
	awaitRateSignal(t, ctx, started)
	results := []<-chan rateResult{leader}
	for range 12 {
		waiter := &waitingRateContext{Context: ctx, waiting: make(chan struct{})}
		results = append(results, startRate(cache, waiter, "GEL", day))
		awaitRateSignal(t, ctx, waiter.waiting)
	}
	close(release)
	for _, result := range results {
		if got := awaitRate(t, ctx, result); got.err != nil || got.value != 31_0084_0000 {
			t.Fatalf("rate=%+v", got)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("source calls=%d; want 1", calls.Load())
	}
}

func TestRateCacheWaiterCancellationDoesNotCancelSharedRequest(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	started, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	cache, day := testRateCache(rateSourceFunc(func(ctx context.Context, _ string, _ time.Time) (domain.Price, error) {
		calls.Add(1)
		close(started)
		select {
		case <-release:
			return 31_0084_0000, nil
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}))
	leader := startRate(cache, ctx, "GEL", day)
	awaitRateSignal(t, ctx, started)
	waiterCtx, cancelWaiter := context.WithCancel(ctx)
	waiter := &waitingRateContext{Context: waiterCtx, waiting: make(chan struct{})}
	result := startRate(cache, waiter, "GEL", day)
	awaitRateSignal(t, ctx, waiter.waiting)
	cancelWaiter()
	if got := awaitRate(t, ctx, result); !errors.Is(got.err, context.Canceled) {
		t.Fatalf("waiter=%+v", got)
	}
	close(release)
	if got := awaitRate(t, ctx, leader); got.err != nil {
		t.Fatal(got.err)
	}
	if _, err := cache.Rate(ctx, "GEL", day); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("source calls=%d; want 1", calls.Load())
	}
}

func TestRateCacheLiveWaiterRetriesCancelledLeader(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	started := make(chan struct{})
	var calls atomic.Int32
	cache, day := testRateCache(rateSourceFunc(func(ctx context.Context, _ string, _ time.Time) (domain.Price, error) {
		if calls.Add(1) == 1 {
			close(started)
			<-ctx.Done()
			return 0, fmt.Errorf("source: %w", ctx.Err())
		}
		return 31_0084_0000, nil
	}))
	leaderCtx, cancelLeader := context.WithCancel(ctx)
	leader := startRate(cache, leaderCtx, "GEL", day)
	awaitRateSignal(t, ctx, started)
	waiter := &waitingRateContext{Context: ctx, waiting: make(chan struct{})}
	result := startRate(cache, waiter, "GEL", day)
	awaitRateSignal(t, ctx, waiter.waiting)
	cancelLeader()
	if got := awaitRate(t, ctx, leader); !errors.Is(got.err, context.Canceled) {
		t.Fatalf("leader=%+v", got)
	}
	if got := awaitRate(t, ctx, result); got.err != nil || got.value != 31_0084_0000 {
		t.Fatalf("waiter=%+v", got)
	}
	if calls.Load() != 2 {
		t.Fatalf("source calls=%d; want 2", calls.Load())
	}
}

func TestRateCacheSharesFailureAndRetriesAfterDelay(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	started, release := make(chan struct{}), make(chan struct{})
	failure := errors.New("provider unavailable")
	var calls atomic.Int32
	day := time.Date(2026, 10, 28, 0, 0, 0, 0, time.UTC)
	now := day
	cache := NewRateCache(rateSourceFunc(func(ctx context.Context, _ string, _ time.Time) (domain.Price, error) {
		if calls.Add(1) == 1 {
			close(started)
			select {
			case <-release:
				return 0, failure
			case <-ctx.Done():
				return 0, ctx.Err()
			}
		}
		return 31_0084_0000, nil
	}), func() time.Time { return now }, func() time.Time { return day })
	leader := startRate(cache, ctx, "GEL", day)
	awaitRateSignal(t, ctx, started)
	waiter := &waitingRateContext{Context: ctx, waiting: make(chan struct{})}
	result := startRate(cache, waiter, "GEL", day)
	awaitRateSignal(t, ctx, waiter.waiting)
	close(release)
	for _, result := range []<-chan rateResult{leader, result} {
		if got := awaitRate(t, ctx, result); !errors.Is(got.err, failure) {
			t.Fatalf("rate=%+v", got)
		}
	}
	if _, err := cache.Rate(ctx, "GEL", day); !errors.Is(err, failure) || calls.Load() != 1 {
		t.Fatalf("retry during delay: err=%v calls=%d", err, calls.Load())
	}
	now = now.Add(rateRetryDelay)
	if _, err := cache.Rate(ctx, "GEL", day); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Fatalf("source calls=%d; want 2", calls.Load())
	}
}

func TestRateCacheFetchesOneRateAtATime(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var running, most atomic.Int32
	cache, day := testRateCache(rateSourceFunc(func(context.Context, string, time.Time) (domain.Price, error) {
		now := running.Add(1)
		for {
			seen := most.Load()
			if now <= seen || most.CompareAndSwap(seen, now) {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
		running.Add(-1)
		return 31_0084_0000, nil
	}))
	results := []<-chan rateResult{
		startRate(cache, ctx, "GEL", day),
		startRate(cache, ctx, "USD", day),
		startRate(cache, ctx, "GEL", day.AddDate(0, 0, -1)),
	}
	for _, result := range results {
		if got := awaitRate(t, ctx, result); got.err != nil {
			t.Fatal(got.err)
		}
	}
	if most.Load() != 1 {
		t.Fatalf("parallel source calls=%d; want 1", most.Load())
	}
}

func TestRateCacheHistoricalRateKeepsOriginalLifetime(t *testing.T) {
	now := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)
	var calls atomic.Int32
	cache := NewRateCache(rateSourceFunc(func(context.Context, string, time.Time) (domain.Price, error) {
		calls.Add(1)
		return 31_0084_0000, nil
	}), func() time.Time { return now }, func() time.Time { return DateOnly(now, time.UTC) })
	historical := now.AddDate(0, 0, -1)
	if _, err := cache.Rate(context.Background(), "GEL", historical); err != nil {
		t.Fatal(err)
	}
	now = now.AddDate(1, 0, 0)
	if _, err := cache.Rate(context.Background(), "GEL", historical); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("historical rate fetched %d times", calls.Load())
	}
}
