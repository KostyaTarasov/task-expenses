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
	var profit, loss domain.Money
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
				budget.Moves = append(budget.Moves, capitalMove(lot.BoughtAt.Time, kind, *cost, position.Ticker, lot.Cost, lot.CostCurrency))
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
				budget.Moves = append(budget.Moves, capitalMove(sale.SoldAt.Time, domain.MoveSold, *proceeds, position.Ticker, sale.Proceeds, sale.Currency))
				if result := s.amountRUB(ctx, position, sale.Profit, sale.Currency, sale.SoldAt); result != nil && *result != 0 {
					budget.AssetsResult += *result
					move := domain.CapitalMove{Date: sale.SoldAt.Time, Kind: domain.MoveProfit, Amount: *result, Title: position.Ticker}
					if *result < 0 {
						move.Kind, move.Amount = domain.MoveLoss, -*result
						loss += move.Amount
					} else {
						profit += move.Amount
					}
					budget.Moves = append(budget.Moves, move)
				}
			} else {
				budget.Warning = "Для части валютных продаж нет курса, они не учтены в свободных деньгах"
			}
		}
	}
	cash := s.depositsCash(ctx, deposits, openings, from, to)
	budget.InvestedInDeposits = cash.invested
	budget.DepositReturned = cash.returned
	budget.DepositPaidOut = cash.paidOut
	budget.Moves = append(budget.Moves, cash.moves...)
	if cash.warning != "" {
		budget.Warning = cash.warning
	}
	budget.IncomeAmount += budget.DepositPaidOut + profit
	budget.ExpenseAmount += loss
	budget.Saved = budget.IncomeAmount - budget.ExpenseAmount
	budget.FreeCash = budget.Saved - budget.InvestedInAssets - budget.InvestedInDeposits + budget.DepositReturned + budget.AssetsSold - budget.AssetsResult
	return budget, nil
}

func (s *Service) InvestmentResults(ctx context.Context, userID *int64, from, to *time.Time) ([]domain.OperationTotal, []domain.OperationTotal, error) {
	budget, err := s.Budget(ctx, userID, from, to, domain.Summary{})
	if err != nil {
		return nil, nil, err
	}
	var incomes, expenses []domain.OperationTotal
	for _, move := range budget.Moves {
		row := domain.OperationTotal{Date: move.Date, Amount: move.Amount}
		switch move.Kind {
		case domain.MoveInterest:
			row.Category = string(domain.Deposits)
			incomes = append(incomes, row)
		case domain.MoveProfit:
			row.Category, row.Comment = string(domain.AssetProfit), move.Title
			incomes = append(incomes, row)
		case domain.MoveLoss:
			row.Category, row.Comment = string(domain.AssetLoss), move.Title
			expenses = append(expenses, row)
		}
	}
	return incomes, expenses, nil
}

func (s *Service) depositsCash(ctx context.Context, deposits []domain.Deposit, openings map[int64]domain.Opening, from, to *time.Time) depositCash {
	upper := s.today()
	if to != nil && to.Format(domain.DateLayout) < upper.Format(domain.DateLayout) {
		upper = *to
	}
	var total depositCash
	for _, deposit := range deposits {
		lower := deposit.OpenedAt.AddDate(0, 0, -1)
		if from != nil {
			lower = from.AddDate(0, 0, -1)
		}
		cash := s.depositCash(ctx, deposit, openings[deposit.UserID], lower, upper, nil)
		total.invested += cash.invested
		total.returned += cash.returned
		total.paidOut += cash.paidOut
		total.moves = append(total.moves, cash.moves...)
		if cash.warning != "" {
			total.warning = cash.warning
		}
	}
	return total
}

func capitalMove(date time.Time, kind domain.CapitalMoveKind, amount domain.Money, title string, originalAmount domain.Money, originalCurrency domain.Currency) domain.CapitalMove {
	move := domain.CapitalMove{Date: date, Kind: kind, Amount: amount, Title: title}
	if originalCurrency != "" && originalCurrency != domain.RUB {
		move.OriginalAmount = originalAmount
		move.OriginalCurrency = originalCurrency
	}
	return move
}
