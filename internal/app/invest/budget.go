package invest

import (
	"context"
	"fmt"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (s *Service) Budget(ctx context.Context, userID *int64, from, to *time.Time, summary domain.Summary) (domain.Budget, error) {
	if from != nil && !budget.ValidDate(*from) || to != nil && !budget.ValidDate(*to) {
		return domain.Budget{}, fmt.Errorf("%w: даты должны быть в формате YYYY-MM-DD", domain.ErrValidation)
	}
	inPeriod := func(date time.Time) bool {
		day := date.Format("2006-01-02")
		return (from == nil || day >= from.Format("2006-01-02")) && (to == nil || day <= to.Format("2006-01-02"))
	}
	portfolio, err := s.portfolio(ctx, userID, false)
	if err != nil {
		return domain.Budget{}, err
	}
	deposits, err := s.repo.ListDeposits(ctx, userID)
	if err != nil {
		return domain.Budget{}, err
	}
	openings, err := s.openings(ctx, userID)
	if err != nil {
		return domain.Budget{}, err
	}
	budget := domain.Budget{IncomeAmount: summary.IncomeAmount, ExpenseAmount: summary.ExpenseAmount, HasDeposits: len(deposits) > 0}
	for _, position := range portfolio.All() {
		invested, kind := &budget.InvestedInStocks, domain.MoveStocks
		budget.HasStocks = budget.HasStocks || position.AssetType == domain.StockAsset
		if position.AssetType == domain.CryptoAsset {
			invested, kind = &budget.InvestedInCrypto, domain.MoveCrypto
			budget.HasCrypto = true
		}
		for _, lot := range position.Lots {
			if !inPeriod(lot.BoughtAt.Time) || openings[lot.UserID].Owned(lot.PreStart, lot.BoughtAt.Time) {
				continue
			}
			if cost := s.lotCostRUB(ctx, position, lot); cost != nil {
				budget.InvestedInAssets += *cost
				*invested += *cost
				budget.Moves = append(budget.Moves, domain.CapitalMove{Date: lot.BoughtAt.Time, Kind: kind, Amount: *cost, Title: position.Ticker})
			} else {
				budget.Warning = "Для части валютных покупок нет курса, они не учтены во вложениях"
			}
		}
		for _, sale := range position.Sales {
			if !inPeriod(sale.SoldAt.Time) || openings[sale.UserID].Before(sale.SoldAt.Time) {
				continue
			}
			if proceeds := s.saleRUB(ctx, position, sale); proceeds != nil {
				budget.AssetsSold += *proceeds
				budget.Moves = append(budget.Moves, domain.CapitalMove{Date: sale.SoldAt.Time, Kind: domain.MoveSold, Amount: *proceeds, Title: position.Ticker})
			} else {
				budget.Warning = "Для части валютных продаж нет курса, они не учтены в свободных деньгах"
			}
		}
	}
	upper := s.today()
	if to != nil && to.Format("2006-01-02") < upper.Format("2006-01-02") {
		upper = *to
	}
	for _, deposit := range deposits {
		lower := deposit.OpenedAt.AddDate(0, 0, -1)
		if from != nil {
			lower = from.AddDate(0, 0, -1)
		}
		cash := s.depositCash(ctx, deposit, openings[deposit.UserID], lower, upper, nil)
		budget.InvestedInDeposits += cash.invested
		budget.DepositReturned += cash.returned
		budget.DepositPaidOut += cash.paidOut
		budget.Moves = append(budget.Moves, cash.moves...)
		if cash.warning != "" {
			budget.Warning = cash.warning
		}
	}
	budget.Saved = budget.IncomeAmount - budget.ExpenseAmount
	budget.FreeCash = budget.Saved - budget.InvestedInAssets - budget.InvestedInDeposits + budget.DepositReturned + budget.DepositPaidOut + budget.AssetsSold
	return budget, nil
}
