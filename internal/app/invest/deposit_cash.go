package invest

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

// depositCash — деньги, прошедшие между вкладом и счетами за окно (lower, upper]: invested — что ушло во
// вклад (открытие и пополнения), paidOut — пришедшие проценты (выплаты и полученные при закрытии),
// returned — вложенное, вернувшееся снятиями и при закрытии. Вклад, открытый до начала учёта, уже был
// в капитале, поэтому его деньги считаются только с начала учёта, а при закрытии к вложенному
// возвращаются и проценты, накопленные на нём до начала учёта.
type depositCash struct {
	invested domain.Money
	paidOut  domain.Money
	returned domain.Money
	warning  string
	moves    []domain.CapitalMove
}

func after(date, bound time.Time) bool {
	return date.Format(domain.DateLayout) > bound.Format(domain.DateLayout)
}

func (s *Service) CanBookDepositPayout(ctx context.Context, deposit domain.Deposit, accountCurrency string, payout domain.Money) bool {
	if deposit.ClosedAt == nil {
		return false
	}
	if payout == 0 || deposit.Currency == accountCurrency {
		return true
	}
	day := deposit.ClosedAt.Time
	rub, ok := s.rubles(ctx, payout, deposit.Currency, day)
	if !ok {
		return false
	}
	_, ok = s.fromRubles(ctx, rub, accountCurrency, day)
	return ok
}

func (s *Service) depositCash(ctx context.Context, deposit domain.Deposit, opening domain.Opening, lower, upper time.Time, flows *accountFlows) depositCash {
	var cash depositCash
	owned := opening.Owned(deposit.PreStart, deposit.OpenedAt.Time)
	// День начала учёта уже учитывается, как траты и доходы этого дня.
	beforeStart := opening.StartedAt.AddDate(0, 0, -1)
	if owned && after(beforeStart, lower) {
		lower = beforeStart
	}
	if !after(upper, lower) {
		return cash
	}
	inWindow := func(date time.Time) bool { return after(date, lower) && !after(date, upper) }
	move := func(target *domain.Money, kind domain.CapitalMoveKind, sign domain.Money, amount domain.Money, date time.Time) {
		if amount == 0 {
			return
		}
		value, ok := s.rubles(ctx, amount, deposit.Currency, date)
		if !ok {
			cash.warning = "Для части операций по вкладам нет курса, рублёвая оценка неполная"
			if flows != nil && deposit.AccountID != nil && flows.currency[*deposit.AccountID] == deposit.Currency {
				flows.add(ctx, deposit.AccountID, sign*amount, deposit.Currency, 0, date)
			}
			return
		}
		*target += value
		cash.moves = append(cash.moves, domain.CapitalMove{Date: date, Kind: kind, Amount: value, Title: deposit.Bank})
		flows.add(ctx, deposit.AccountID, sign*amount, deposit.Currency, sign*value, date)
	}
	if !owned && inWindow(deposit.OpenedAt.Time) {
		move(&cash.invested, domain.MoveDeposit, -1, deposit.Principal, deposit.OpenedAt.Time)
	}
	for _, event := range deposit.Events {
		if !inWindow(event.HappenedAt.Time) || deposit.ClosedAt != nil && after(event.HappenedAt.Time, deposit.ClosedAt.Time) {
			continue
		}
		switch event.Kind {
		case domain.DepositTopUp:
			move(&cash.invested, domain.MoveDeposit, -1, event.Amount, event.HappenedAt.Time)
		case domain.DepositWithdrawal:
			move(&cash.returned, domain.MoveReturned, 1, event.Amount, event.HappenedAt.Time)
		}
	}
	paidUntil := upper
	if deposit.ClosedAt != nil && after(paidUntil, deposit.ClosedAt.Time) {
		paidUntil = deposit.ClosedAt.Time
	}
	if after(paidUntil, lower) {
		for _, payout := range deposit.PaidPayouts(paidUntil) {
			if after(payout.Day, lower) {
				move(&cash.paidOut, domain.MoveInterest, 1, payout.Amount, payout.Day)
			}
		}
	}
	if deposit.ClosedAt != nil && inWindow(deposit.ClosedAt.Time) {
		closed := deposit.StateAt(deposit.ClosedAt.Time)
		returned := closed.Deposited
		if owned {
			atStart := deposit.StateAt(beforeStart)
			returned += atStart.Balance - atStart.Deposited
		}
		move(&cash.returned, domain.MoveReturned, 1, returned, deposit.ClosedAt.Time)
		move(&cash.paidOut, domain.MoveInterest, 1, closed.Balance+closed.AccruedInterest-returned, deposit.ClosedAt.Time)
	}
	return cash
}

func (s *Service) AddDepositEvent(ctx context.Context, in domain.CreateDepositEvent) (domain.DepositView, error) {
	if !in.Kind.Valid() {
		return domain.DepositView{}, fmt.Errorf("%w: операция по вкладу — topup, withdrawal, rate, correction, capitalize или pay_out", domain.ErrValidation)
	}
	if len(in.RequestKey) > 80 || strings.ContainsAny(in.RequestKey, " \t\n\r") {
		return domain.DepositView{}, fmt.Errorf("%w: некорректный ключ операции по вкладу", domain.ErrValidation)
	}
	deposit, err := s.userDeposit(ctx, in.UserID, in.DepositID)
	if err != nil {
		return domain.DepositView{}, err
	}
	if deposit.ClosedAt != nil {
		return domain.DepositView{}, fmt.Errorf("%w: вклад уже закрыт", domain.ErrValidation)
	}
	if in.HappenedAt.IsZero() {
		in.HappenedAt = s.today()
	}
	if !budget.ValidDate(in.HappenedAt) {
		return domain.DepositView{}, fmt.Errorf("%w: дата операции должна быть в формате YYYY-MM-DD", domain.ErrValidation)
	}
	in.HappenedAt = budget.DateOnly(in.HappenedAt, s.location)
	if in.HappenedAt.After(s.today()) {
		return domain.DepositView{}, fmt.Errorf("%w: дата операции не может быть в будущем", domain.ErrValidation)
	}
	if in.HappenedAt.Format(domain.DateLayout) < deposit.OpenedAt.Format(domain.DateLayout) {
		return domain.DepositView{}, fmt.Errorf("%w: вклад открыт %s, операция не может быть раньше", domain.ErrValidation, deposit.OpenedAt.Format(domain.DateLayout))
	}
	if maturity := deposit.MaturityAt(); maturity != nil && !in.HappenedAt.Before(*maturity) {
		return domain.DepositView{}, fmt.Errorf("%w: срок вклада закончился %s — закрой его или открой новый", domain.ErrValidation, maturity.Format(domain.DateLayout))
	}
	switch in.Kind {
	case domain.DepositTopUp, domain.DepositWithdrawal:
		if !in.Amount.Valid() {
			return domain.DepositView{}, fmt.Errorf("%w: сумма операции должна быть больше нуля", domain.ErrValidation)
		}
		in.RateBP = 0
	case domain.DepositRateChange:
		if in.RateBP <= 0 || in.RateBP > 100000 {
			return domain.DepositView{}, fmt.Errorf("%w: ставка должна быть от 0.01%% до 1000%%", domain.ErrValidation)
		}
		in.Amount = 0
	case domain.DepositCapitalize, domain.DepositPayOut:
		in.Amount, in.RateBP = 0, 0
	case domain.DepositCorrection:
		if in.Amount == 0 {
			return domain.DepositView{}, fmt.Errorf("%w: корректировка не может быть нулевой", domain.ErrValidation)
		}
		in.RateBP = 0
	}
	validate := func(current domain.Deposit) error {
		if current.ClosedAt != nil {
			return fmt.Errorf("%w: вклад уже закрыт", domain.ErrValidation)
		}
		if in.HappenedAt.Format(domain.DateLayout) < current.OpenedAt.Format(domain.DateLayout) {
			return fmt.Errorf("%w: операция раньше открытия вклада", domain.ErrValidation)
		}
		if maturity := current.MaturityAt(); maturity != nil && !in.HappenedAt.Before(*maturity) {
			return fmt.Errorf("%w: срок вклада закончился %s — закрой его или открой новый", domain.ErrValidation, maturity.Format(domain.DateLayout))
		}
		current.Events = append(current.Events, domain.DepositEvent{Kind: in.Kind, Amount: in.Amount, RateBP: in.RateBP, HappenedAt: domain.Date{Time: in.HappenedAt}})
		if in.Kind != domain.DepositWithdrawal && in.Kind != domain.DepositCorrection {
			return nil
		}
		return s.checkDepositBalance(current, in.HappenedAt)
	}
	if _, err := s.repo.AddDepositEvent(ctx, in, validate); err != nil {
		return domain.DepositView{}, err
	}
	updated, err := s.userDeposit(ctx, in.UserID, in.DepositID)
	if err != nil {
		return domain.DepositView{}, err
	}
	return s.depositView(ctx, updated), nil
}

func (s *Service) ReconcileDeposit(ctx context.Context, userID, depositID int64, actual domain.Money) (domain.DepositReconciliation, error) {
	var result domain.DepositReconciliation
	run := func(txCtx context.Context) error {
		deposit, err := s.userDeposit(txCtx, userID, depositID)
		if err != nil {
			return err
		}
		if actual < 0 {
			return fmt.Errorf("%w: остаток вклада не может быть отрицательным", domain.ErrValidation)
		}
		today := s.today()
		state := deposit.StateAt(today)
		result = domain.DepositReconciliation{DepositID: deposit.ID, Bank: deposit.Bank, Currency: deposit.Currency, Before: state.Balance, After: actual, Difference: actual - state.Balance}
		if result.Difference == 0 {
			return nil
		}
		_, err = s.AddDepositEvent(txCtx, domain.CreateDepositEvent{UserID: userID, DepositID: depositID, Kind: domain.DepositCorrection, Amount: result.Difference, HappenedAt: today})
		return err
	}
	var err error
	if locker, ok := s.repo.(interface {
		WithDepositLock(context.Context, int64, int64, func(context.Context) error) error
	}); ok {
		err = locker.WithDepositLock(ctx, userID, depositID, run)
	} else {
		err = run(ctx)
	}
	if err != nil {
		return domain.DepositReconciliation{}, err
	}
	return result, nil
}

func (s *Service) DeleteDepositEvent(ctx context.Context, id int64, userID *int64) (domain.DepositEvent, error) {
	if id <= 0 {
		return domain.DepositEvent{}, fmt.Errorf("%w: некорректный ID операции", domain.ErrValidation)
	}
	return s.repo.DeleteDepositEvent(ctx, id, userID, func(current domain.Deposit, removed domain.DepositEvent) error {
		return s.checkDepositBalance(current, removed.HappenedAt.Time)
	})
}

func (s *Service) checkDepositBalance(current domain.Deposit, from time.Time) error {
	for _, event := range current.Events {
		if !event.HappenedAt.Before(from) && current.StateAt(event.HappenedAt.Time).Balance < 0 {
			return fmt.Errorf("%w: операция делает остаток вклада отрицательным на %s", domain.ErrValidation, event.HappenedAt.Format(domain.DateLayout))
		}
	}
	if current.StateAt(s.today()).Balance < 0 {
		return fmt.Errorf("%w: операция делает остаток вклада отрицательным", domain.ErrValidation)
	}
	return nil
}

func (s *Service) userDeposit(ctx context.Context, userID, id int64) (domain.Deposit, error) {
	deposits, err := s.repo.ListDeposits(ctx, &userID)
	if err != nil {
		return domain.Deposit{}, err
	}
	for _, deposit := range deposits {
		if deposit.ID == id {
			return deposit, nil
		}
	}
	return domain.Deposit{}, domain.ErrDepositNotFound
}
