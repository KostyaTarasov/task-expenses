package budget

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type reconcileCountRepo struct {
	Repository
	lock        sync.Mutex
	reads       atomic.Int32
	ready       chan struct{}
	corrections atomic.Int32
}

func (r *reconcileCountRepo) WithAccountLock(ctx context.Context, _, _ int64, run func(context.Context) error) error {
	r.lock.Lock()
	defer r.lock.Unlock()
	return run(context.WithValue(ctx, accountLockContext{}, true))
}

func (r *reconcileCountRepo) CreateIncome(_ context.Context, in domain.CreateIncome) (domain.Income, error) {
	r.corrections.Add(1)
	return domain.Income{Amount: in.Amount}, nil
}

type accountLockContext struct{}

func TestConcurrentAccountReconciliationAddsOneCorrection(t *testing.T) {
	repo := &reconcileCountRepo{Repository: memory.New(), ready: make(chan struct{})}
	s := New(repo, time.UTC)
	errors := make(chan error, 2)
	differences := make(chan domain.Money, 2)
	for range 2 {
		go func() {
			result, err := s.ReconcileCurrent(context.Background(), 1, 0, 110000, false,
				func(ctx context.Context) (domain.AccountBalance, error) {
					if ctx.Value(accountLockContext{}) != true {
						read := repo.reads.Add(1)
						if read == 2 {
							close(repo.ready)
						}
						if read <= 2 {
							<-repo.ready
						}
					}
					return domain.AccountBalance{Account: domain.MainAccount(1), Balance: 100000 + domain.Money(repo.corrections.Load())*10000}, nil
				}, s.Reconcile)
			differences <- result.Difference
			errors <- err
		}()
	}
	if err := <-errors; err != nil {
		t.Fatal(err)
	}
	if err := <-errors; err != nil {
		t.Fatal(err)
	}
	first, second := <-differences, <-differences
	if got := repo.corrections.Load(); got != 1 || first+second != 10000 {
		t.Fatalf("corrections = %d, differences = %v, %v; want one", got, first, second)
	}
}
