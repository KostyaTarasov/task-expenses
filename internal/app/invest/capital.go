package invest

import (
	"context"
	"fmt"
	"sync"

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
			summary, errs[0] = source.Summary(ctx, domain.SummaryFilter{UserID: &userID})
		}()
		go func() {
			defer wg.Done()
			defer close(done[1])
			extras, errs[1] = source.AccountBalances(ctx, &userID)
		}()
	} else {
		close(done[0])
		close(done[1])
	}
	wg.Add(3)
	go func() {
		defer wg.Done()
		defer close(done[2])
		portfolio, errs[2] = s.Portfolio(ctx, &userID)
	}()
	go func() {
		defer wg.Done()
		defer close(done[3])
		deposits, errs[3] = s.ListDeposits(ctx, &userID)
	}()
	go func() {
		defer wg.Done()
		defer close(done[4])
		openings, errs[4] = s.openings(ctx, &userID)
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
	worth, accounts, err := s.netWorthPrepared(ctx, summary, extras.Items, portfolio, deposits, openings)
	if err != nil {
		return domain.NetWorth{}, domain.AccountList{}, err
	}
	return worth, capitalAccountList(userID, worth, accounts, extras, openings[userID]), nil
}
