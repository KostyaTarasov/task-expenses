package invest

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type depositLockContext struct{}

type concurrentDepositRepo struct {
	*memoryInvestments
	operation sync.Mutex
	data      sync.Mutex
	reads     atomic.Int32
	ready     chan struct{}
}

func (r *concurrentDepositRepo) WithDepositLock(ctx context.Context, _, _ int64, run func(context.Context) error) error {
	r.operation.Lock()
	defer r.operation.Unlock()
	return run(context.WithValue(ctx, depositLockContext{}, true))
}

func (r *concurrentDepositRepo) ListDeposits(ctx context.Context, userID *int64) ([]domain.Deposit, error) {
	r.data.Lock()
	list, err := r.memoryInvestments.ListDeposits(ctx, userID)
	r.data.Unlock()
	if ctx.Value(depositLockContext{}) != true {
		read := r.reads.Add(1)
		if read == 2 {
			close(r.ready)
		}
		if read <= 2 {
			<-r.ready
		}
	}
	return list, err
}

func (r *concurrentDepositRepo) AddDepositEvent(ctx context.Context, in domain.CreateDepositEvent, validators ...func(domain.Deposit) error) (domain.DepositEvent, error) {
	r.data.Lock()
	defer r.data.Unlock()
	return r.memoryInvestments.AddDepositEvent(ctx, in, validators...)
}

func TestConcurrentDepositReconciliationAddsOneCorrection(t *testing.T) {
	s, memory, _, _ := newTestInvestments()
	memory.deposits = []domain.Deposit{{ID: 1, UserID: 1, Principal: 100000, Currency: "RUB", RateBP: 1200, OpenedAt: domain.Date{Time: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)}, Payout: domain.PayoutMonthly}}
	repo := &concurrentDepositRepo{memoryInvestments: memory, ready: make(chan struct{})}
	s.repo = repo
	results := make(chan domain.DepositReconciliation, 2)
	errors := make(chan error, 2)
	for range 2 {
		go func() {
			result, err := s.ReconcileDeposit(context.Background(), 1, 1, 110000)
			results <- result
			errors <- err
		}()
	}
	first, second := <-results, <-results
	if err := <-errors; err != nil {
		t.Fatal(err)
	}
	if err := <-errors; err != nil {
		t.Fatal(err)
	}
	if len(memory.deposits[0].Events) != 1 || first.Difference+second.Difference != 10000 {
		t.Fatalf("events = %+v; differences = %v, %v", memory.deposits[0].Events, first.Difference, second.Difference)
	}
}
