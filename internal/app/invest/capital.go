package invest

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type CapitalSource interface {
	Summary(context.Context, domain.SummaryFilter) (domain.Summary, error)
	AccountBalances(context.Context, *int64) (domain.AccountList, error)
}

func (s *Service) CapitalForUser(ctx context.Context, userID int64, source CapitalSource) (domain.NetWorth, domain.AccountList, error) {
	if source == nil {
		return domain.NetWorth{}, domain.AccountList{}, fmt.Errorf("%w: источник остатков недоступен", domain.ErrValidation)
	}
	return s.capital(ctx, userID, domain.Summary{}, domain.AccountList{}, source)
}

func (s *Service) capital(ctx context.Context, userID int64, summary domain.Summary, extras domain.AccountList, source CapitalSource) (domain.NetWorth, domain.AccountList, error) {
	if userID <= 0 {
		return domain.NetWorth{}, domain.AccountList{}, fmt.Errorf("%w: некорректный user_id", domain.ErrValidation)
	}
	started := time.Now()
	var stage [6]time.Duration
	if source != nil && s.logger != nil {
		defer func() {
			s.logger.Info("этапы капитала", "user_id", userID, "summary_ms", stage[0].Milliseconds(), "accounts_ms", stage[1].Milliseconds(), "portfolio_ms", stage[2].Milliseconds(), "deposits_ms", stage[3].Milliseconds(), "openings_ms", stage[4].Milliseconds(), "calculation_ms", stage[5].Milliseconds(), "total_ms", time.Since(started).Milliseconds())
		}()
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var portfolio domain.Portfolio
	var deposits []domain.DepositView
	var openings map[int64]domain.Opening
	var errs [5]error
	var done [5]chan struct{}
	for i := range done {
		done[i] = make(chan struct{})
	}
	var wg sync.WaitGroup
	if source != nil {
		wg.Add(2)
		go func() {
			defer wg.Done()
			defer close(done[0])
			start := time.Now()
			summary, errs[0] = source.Summary(ctx, domain.SummaryFilter{UserID: &userID})
			stage[0] = time.Since(start)
		}()
		go func() {
			defer wg.Done()
			defer close(done[1])
			start := time.Now()
			extras, errs[1] = source.AccountBalances(ctx, &userID)
			stage[1] = time.Since(start)
		}()
	} else {
		close(done[0])
		close(done[1])
	}
	wg.Add(3)
	go func() {
		defer wg.Done()
		defer close(done[2])
		start := time.Now()
		portfolio, errs[2] = s.Portfolio(ctx, &userID)
		stage[2] = time.Since(start)
	}()
	go func() {
		defer wg.Done()
		defer close(done[3])
		start := time.Now()
		deposits, errs[3] = s.ListDeposits(ctx, &userID)
		stage[3] = time.Since(start)
	}()
	go func() {
		defer wg.Done()
		defer close(done[4])
		start := time.Now()
		openings, errs[4] = s.openings(ctx, &userID)
		stage[4] = time.Since(start)
	}()
	for i, completed := range done {
		<-completed
		if errs[i] != nil {
			cancel()
			wg.Wait()
			return domain.NetWorth{}, domain.AccountList{}, errs[i]
		}
	}
	wg.Wait()
	calculationStarted := time.Now()
	worth, accounts, err := s.netWorthPrepared(ctx, summary, extras.Items, portfolio, deposits, openings)
	stage[5] = time.Since(calculationStarted)
	if err != nil {
		return domain.NetWorth{}, domain.AccountList{}, err
	}
	return worth, capitalAccountList(userID, worth, accounts, extras, openings[userID]), nil
}
