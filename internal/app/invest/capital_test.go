package invest

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type capitalTestInputs struct {
	*memoryInvestments
	summary domain.Summary
	extras  domain.AccountList
	gate    func(context.Context, int) error
	errs    [5]error
	mu      sync.Mutex
	calls   [5]int
	users   [5][]int64
}

func (r *capitalTestInputs) enter(ctx context.Context, index int, user *int64) error {
	r.mu.Lock()
	r.calls[index]++
	if user == nil {
		r.users[index] = append(r.users[index], 0)
	} else {
		r.users[index] = append(r.users[index], *user)
	}
	r.mu.Unlock()
	if r.gate != nil {
		if err := r.gate(ctx, index); err != nil {
			return err
		}
	}
	return r.errs[index]
}

func (r *capitalTestInputs) Summary(ctx context.Context, f domain.SummaryFilter) (domain.Summary, error) {
	return r.summary, r.enter(ctx, 0, f.UserID)
}

func (r *capitalTestInputs) AccountBalances(ctx context.Context, user *int64) (domain.AccountList, error) {
	return r.extras, r.enter(ctx, 1, user)
}

func (r *capitalTestInputs) ListHoldings(ctx context.Context, user *int64) ([]domain.Holding, error) {
	if err := r.enter(ctx, 2, user); err != nil {
		return nil, err
	}
	return r.memoryInvestments.ListHoldings(ctx, user)
}

func (r *capitalTestInputs) ListDeposits(ctx context.Context, user *int64) ([]domain.Deposit, error) {
	if err := r.enter(ctx, 3, user); err != nil {
		return nil, err
	}
	return r.memoryInvestments.ListDeposits(ctx, user)
}

func (r *capitalTestInputs) ListOpenings(ctx context.Context, user *int64) ([]domain.Opening, error) {
	if err := r.enter(ctx, 4, user); err != nil {
		return nil, err
	}
	return r.memoryInvestments.ListOpenings(ctx, user)
}

func TestCapitalForUserLoadsFiveIndependentInputsTogetherAndKeepsScope(t *testing.T) {
	s, base, _, _ := newTestInvestments()
	var logs strings.Builder
	s.WithLogger(slog.New(slog.NewTextHandler(&logs, nil)))
	started := make(chan int, 5)
	release := make(chan struct{})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r := &capitalTestInputs{memoryInvestments: base, gate: func(ctx context.Context, index int) error {
		started <- index
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}}
	s.repo = r
	done := make(chan error, 1)
	go func() {
		_, _, err := s.CapitalForUser(ctx, 7, r)
		done <- err
	}()
	seen := map[int]bool{}
	for len(seen) < 5 {
		select {
		case index := <-started:
			seen[index] = true
		case err := <-done:
			t.Fatalf("calculation finished before all five inputs started: %v, seen=%v", err, seen)
		case <-ctx.Done():
			t.Fatalf("independent inputs were serialized: %v", seen)
		}
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"summary_ms=", "accounts_ms=", "portfolio_ms=", "deposits_ms=", "openings_ms=", "calculation_ms=", "total_ms="} {
		if !strings.Contains(logs.String(), field) {
			t.Errorf("capital log has no %s: %s", field, logs.String())
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.calls != [5]int{1, 1, 1, 1, 1} {
		t.Fatalf("redundant or missing input queries: %v", r.calls)
	}
	for index, users := range r.users {
		if !reflect.DeepEqual(users, []int64{7}) {
			t.Fatalf("input %d escaped the current user's scope: %v", index, users)
		}
	}
}

func TestCapitalForUserPreservesErrorPriorityAndJoinsEveryInput(t *testing.T) {
	for first := 0; first < 5; first++ {
		t.Run(fmt.Sprint(first), func(t *testing.T) {
			s, base, _, _ := newTestInvestments()
			r := &capitalTestInputs{memoryInvestments: base}
			for index := first; index < 5; index++ {
				r.errs[index] = fmt.Errorf("input %d failed", index)
			}
			s.repo = r
			worth, list, err := s.CapitalForUser(context.Background(), 7, r)
			if !errors.Is(err, r.errs[first]) {
				t.Fatalf("got error %v, want %v", err, r.errs[first])
			}
			if !reflect.DeepEqual(worth, domain.NetWorth{}) || !reflect.DeepEqual(list, domain.AccountList{}) {
				t.Fatal("partial financial result escaped after an input error")
			}
			r.mu.Lock()
			defer r.mu.Unlock()
			if r.calls != [5]int{1, 1, 1, 1, 1} {
				t.Fatalf("not all branches completed before the error returned: %v", r.calls)
			}
		})
	}
}

func TestCapitalForUserCancelsUnneededLoadsAfterSummaryFailure(t *testing.T) {
	s, base, _, _ := newTestInvestments()
	started := make(chan int, 5)
	finished := make(chan int, 4)
	releaseSummary := make(chan struct{})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	failure := errors.New("summary unavailable")
	r := &capitalTestInputs{memoryInvestments: base}
	r.errs[0] = failure
	r.gate = func(child context.Context, index int) error {
		started <- index
		if index == 0 {
			select {
			case <-releaseSummary:
				return nil
			case <-child.Done():
				return child.Err()
			}
		}
		<-child.Done()
		finished <- index
		return child.Err()
	}
	s.repo = r
	done := make(chan error, 1)
	go func() {
		_, _, err := s.CapitalForUser(ctx, 7, r)
		done <- err
	}()
	for count := 0; count < 5; count++ {
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("input loads did not start")
		}
	}
	close(releaseSummary)
	select {
	case err := <-done:
		if !errors.Is(err, failure) || ctx.Err() != nil {
			t.Fatalf("summary failure waited for the parent deadline or was replaced: err=%v parent=%v", err, ctx.Err())
		}
		if len(finished) != 4 {
			t.Fatalf("returned before all cancelled loads completed: %d", len(finished))
		}
	case <-ctx.Done():
		t.Fatal("summary failure did not cancel unneeded loads")
	}
}

func TestCapitalForUserValidatesBeforeStartingInputs(t *testing.T) {
	s, base, _, _ := newTestInvestments()
	r := &capitalTestInputs{memoryInvestments: base}
	s.repo = r
	if _, _, err := s.CapitalForUser(context.Background(), 0, r); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("invalid user: %v", err)
	}
	if _, _, err := s.CapitalForUser(context.Background(), 7, nil); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("missing source: %v", err)
	}
	if r.calls != [5]int{} {
		t.Fatalf("invalid request performed input reads: %v", r.calls)
	}
}

type capitalTestRates struct{ fail bool }

func (r capitalTestRates) Rate(context.Context, string, time.Time) (domain.Price, error) {
	if r.fail {
		return 0, errors.New("rates unavailable")
	}
	return 9_000_000_000, nil
}

func capitalTestFixture(kind string) (*Service, *capitalTestInputs) {
	s, base, quotes, now := newTestInvestments()
	r := &capitalTestInputs{memoryInvestments: base}
	s.repo = r
	if kind == "empty" {
		return s, r
	}
	date := func(day int) domain.Date { return domain.Date{Time: time.Date(2026, 10, day, 0, 0, 0, 0, time.UTC)} }
	usdAccount, rubAccount := int64(7), int64(8)
	usdValue, rubValue := domain.Money(9_000_000), domain.Money(500_000)
	r.summary = domain.Summary{IncomeAmount: 16_500_000, ExpenseAmount: 600_000}
	r.extras = domain.AccountList{Items: []domain.AccountBalance{
		{Account: domain.Account{ID: usdAccount, UserID: 1, Name: "USD", Currency: "USD", OpeningBalance: 100_000, OpeningRUB: 8_000_000, OpeningUntracked: true, OpenedAt: date(1)}, Balance: 100_000, BookedRUB: 8_000_000, ValueRUB: &usdValue},
		{Account: domain.Account{ID: rubAccount, UserID: 1, Name: "RUB", Currency: "RUB", OpeningBalance: 500_000, OpeningRUB: 500_000, OpenedAt: date(1)}, Balance: 500_000, BookedRUB: 500_000, ValueRUB: &rubValue},
	}}
	base.openings = []domain.Opening{{UserID: 1, Cash: 20_000_000, Set: true, StartedAt: date(1)}}
	base.holdings = []domain.Holding{
		{ID: 1, UserID: 1, AssetType: domain.CryptoAsset, Ticker: "ETH", Quantity: 25_000_000, Cost: 50_000, CostCurrency: domain.USD, BoughtAt: date(10), AccountID: &usdAccount},
		{ID: 2, UserID: 1, AssetType: domain.StockAsset, Ticker: "SBER", Quantity: 100_000_000, Cost: 30_000, CostCurrency: domain.RUB, BoughtAt: date(5), AccountID: &rubAccount},
		{ID: 3, UserID: 2, AssetType: domain.CryptoAsset, Ticker: "ETH", Quantity: 100_000_000, Cost: 100_000, CostCurrency: domain.USD, BoughtAt: date(10)},
	}
	closed := date(18)
	base.deposits = []domain.Deposit{
		{ID: 1, UserID: 1, Principal: 30_000, Currency: "USD", RateBP: 1200, OpenedAt: date(7), Payout: domain.PayoutMonthly, AccountID: &usdAccount, Events: []domain.DepositEvent{
			{ID: 1, DepositID: 1, Kind: domain.DepositTopUp, Amount: 10_000, HappenedAt: date(15)},
			{ID: 2, DepositID: 1, Kind: domain.DepositWithdrawal, Amount: 5_000, HappenedAt: date(17)},
		}},
		{ID: 2, UserID: 1, Principal: 500_000, Currency: "RUB", RateBP: 900, OpenedAt: date(2), ClosedAt: &closed, Payout: domain.PayoutMonthly, AccountID: &rubAccount},
	}
	s.WithRates(capitalTestRates{fail: kind == "rates unavailable" || kind == "all warnings"})
	balance := domain.DebtBalance{OwedToMe: 300_000, IOwe: 200_000, CashShift: 900_000, Flows: []domain.DebtFlow{{AccountID: &usdAccount, Amount: 10_000, Currency: "USD", RUB: 900_000}}}
	if kind == "all warnings" {
		balance.Warning = "Для части долгов нет курса, они не учтены в итоге"
		r.extras.Warning = "Для части валютных счетов нет курса ЦБ на сегодня, они учтены по курсу на дни операций"
		r.extras.Items[0].ValueRUB = nil
	}
	s.WithDebts(fakeDebts{balance: balance})
	if kind == "quotes unavailable" || kind == "all warnings" {
		quotes.fail = true
		asset := domain.Asset{Type: domain.CryptoAsset, Ticker: "ETH"}
		base.prices = map[domain.Asset]map[domain.Currency]domain.AssetPrice{asset: {
			domain.USD: {Asset: asset, Currency: domain.USD, Price: 200_000_000_000, UpdatedAt: now.Add(-time.Hour)},
			domain.RUB: {Asset: asset, Currency: domain.RUB, Price: 16_000_000_000_000, UpdatedAt: now.Add(-time.Hour)},
		}}
	}
	return s, r
}

func capitalSequential(ctx context.Context, s *Service, user int64, source CapitalSource) (domain.NetWorth, domain.AccountList, error) {
	summary, err := source.Summary(ctx, domain.SummaryFilter{UserID: &user})
	if err != nil {
		return domain.NetWorth{}, domain.AccountList{}, err
	}
	extras, err := source.AccountBalances(ctx, &user)
	if err != nil {
		return domain.NetWorth{}, domain.AccountList{}, err
	}
	portfolio, err := s.Portfolio(ctx, &user)
	if err != nil {
		return domain.NetWorth{}, domain.AccountList{}, err
	}
	worth, accounts, err := s.netWorth(ctx, &user, summary, extras.Items, portfolio)
	if err != nil {
		return domain.NetWorth{}, domain.AccountList{}, err
	}
	list, err := s.accountList(ctx, user, worth, accounts, extras)
	return worth, list, err
}

func TestCapitalForUserMatchesSequentialResultsAndWarnings(t *testing.T) {
	for _, kind := range []string{"empty", "complete", "rates unavailable", "quotes unavailable", "all warnings"} {
		t.Run(kind, func(t *testing.T) {
			sequential, oldInputs := capitalTestFixture(kind)
			parallel, inputs := capitalTestFixture(kind)
			wantWorth, wantList, wantErr := capitalSequential(context.Background(), sequential, 1, oldInputs)
			if wantErr != nil {
				t.Fatal(wantErr)
			}
			gotWorth, gotList, err := parallel.CapitalForUser(context.Background(), 1, inputs)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(gotWorth, wantWorth) || !reflect.DeepEqual(gotList, wantList) {
				t.Fatalf("changed financial output:\nworth got=%+v\nworth want=%+v\naccounts got=%+v\naccounts want=%+v", gotWorth, wantWorth, gotList, wantList)
			}
			if kind != "empty" && kind != "complete" && gotWorth.Warning == "" {
				t.Fatal("missing warning for partial upstream failure")
			}
			if gotWorth.StalePrices != (kind == "quotes unavailable" || kind == "all warnings") {
				t.Fatalf("stale prices = %v for %s", gotWorth.StalePrices, kind)
			}
			if inputs.calls != [5]int{1, 1, 1, 1, 1} || oldInputs.calls != [5]int{1, 1, 1, 1, 2} {
				t.Fatalf("query counts: parallel=%v sequential=%v", inputs.calls, oldInputs.calls)
			}
		})
	}
}

func BenchmarkCapitalForUserIndependentLoads(b *testing.B) {
	for _, parallel := range []bool{false, true} {
		name := "sequential"
		if parallel {
			name = "parallel"
		}
		b.Run(name, func(b *testing.B) {
			s, inputs := capitalTestFixture("empty")
			inputs.gate = func(ctx context.Context, _ int) error {
				timer := time.NewTimer(10 * time.Millisecond)
				defer timer.Stop()
				select {
				case <-timer.C:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				var err error
				if parallel {
					_, _, err = s.CapitalForUser(context.Background(), 1, inputs)
				} else {
					_, _, err = capitalSequential(context.Background(), s, 1, inputs)
				}
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestMissingValuationDoesNotRestoreSpentCash(t *testing.T) {
	s, _, _, now := newTestInvestments()
	user := int64(1)
	start := now.AddDate(0, 0, -2)
	openings := map[int64]domain.Opening{user: {UserID: user, Cash: 1000000, StartedAt: domain.Date{Time: start}, Set: true}}
	portfolio := domain.Portfolio{Positions: []domain.Position{{AssetType: domain.CryptoAsset, CostCurrency: domain.RUB, Lots: []domain.Holding{{UserID: user, Cost: 100000, CostCurrency: domain.RUB, BoughtAt: domain.Date{Time: *now}}}}}}
	worth, _, err := s.netWorthPrepared(context.Background(), domain.Summary{}, nil, portfolio, nil, openings)
	if err != nil || worth.FreeCash != 900000 || worth.InvestedInAssets != 100000 || worth.Warning == "" {
		t.Fatalf("worth=%+v error=%v", worth, err)
	}
}
