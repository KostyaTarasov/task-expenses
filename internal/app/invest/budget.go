package invest

import (
	"context"
	"fmt"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

// Budget считает, куда ушли деньги за период; summary — доходы и расходы за тот же период.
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
	budget := domain.Budget{IncomeAmount: summary.IncomeAmount, ExpenseAmount: summary.ExpenseAmount}
	for _, position := range portfolio.Positions {
		for _, lot := range position.Lots {
			if !inPeriod(lot.BoughtAt.Time) || openings[lot.UserID].Owned(lot.PreStart, lot.BoughtAt.Time) {
				continue
			}
			if cost := s.lotCostRUB(ctx, position, lot); cost != nil {
				budget.InvestedInAssets += *cost
			} else {
				budget.Warning = "Для части валютных покупок нет курса, они не учтены во вложениях"
			}
		}
	}
	upper := s.today()
	if to != nil && to.Format("2006-01-02") < upper.Format("2006-01-02") {
		upper = *to
	}
	for _, deposit := range deposits {
		opening := openings[deposit.UserID]
		if inPeriod(deposit.OpenedAt.Time) && !opening.Owned(deposit.PreStart, deposit.OpenedAt.Time) {
			if principal, ok := s.rubles(ctx, deposit.Principal, deposit.Currency, deposit.OpenedAt.Time); ok {
				budget.InvestedInDeposits += principal
			}
		}
		lower := deposit.OpenedAt.AddDate(0, 0, -1)
		if from != nil {
			lower = from.AddDate(0, 0, -1)
		}
		if opening.Owned(deposit.PreStart, deposit.OpenedAt.Time) && lower.Format("2006-01-02") < opening.StartedAt.Format("2006-01-02") {
			lower = opening.StartedAt.Time
		}
		if lower.Format("2006-01-02") < upper.Format("2006-01-02") {
			if paid, ok := s.rubles(ctx, deposit.StateAt(upper).PaidInterest-deposit.StateAt(lower).PaidInterest, deposit.Currency, upper); ok {
				budget.DepositPaidOut += paid
			}
		}
		if deposit.ClosedAt == nil || !inPeriod(deposit.ClosedAt.Time) {
			continue
		}
		returned, ok := s.rubles(ctx, deposit.Principal, deposit.Currency, deposit.ClosedAt.Time)
		if ok {
			budget.DepositReturned += returned
		} else {
			budget.Warning = "Для части закрытых валютных вкладов нет курса на дату закрытия"
		}
		settled := deposit.StateAt(deposit.ClosedAt.Time)
		realizedInterest := settled.AccruedInterest
		if deposit.Capitalization {
			realizedInterest = settled.Balance - deposit.Principal + settled.PaidInterest + settled.AccruedInterest
			if opening.Owned(deposit.PreStart, deposit.OpenedAt.Time) {
				baseline := opening.StartedAt.Time
				if deposit.ClosedAt.Before(baseline) {
					baseline = deposit.ClosedAt.Time
				}
				beforeStart := deposit.StateAt(baseline)
				realizedInterest -= beforeStart.Balance - deposit.Principal + beforeStart.PaidInterest + beforeStart.AccruedInterest
			}
		}
		paid, ok := s.rubles(ctx, realizedInterest, deposit.Currency, deposit.ClosedAt.Time)
		if ok {
			budget.DepositPaidOut += paid
		} else if realizedInterest != 0 {
			budget.Warning = "Для части закрытых валютных вкладов нет курса на дату закрытия"
		}
	}
	budget.Saved = budget.IncomeAmount - budget.ExpenseAmount
	budget.FreeCash = budget.Saved - budget.InvestedInAssets - budget.InvestedInDeposits + budget.DepositReturned + budget.DepositPaidOut
	return budget, nil
}
