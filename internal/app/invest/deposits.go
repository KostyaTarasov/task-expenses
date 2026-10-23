package invest

import (
	"context"
	"fmt"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (s *Service) CreateDeposit(ctx context.Context, in domain.CreateDeposit) (domain.DepositView, error) {
	if in.UserID <= 0 {
		return domain.DepositView{}, fmt.Errorf("%w: требуется user_id", domain.ErrValidation)
	}
	if !in.Principal.Valid() {
		return domain.DepositView{}, fmt.Errorf("%w: сумма вклада должна быть больше нуля", domain.ErrValidation)
	}
	if in.RateBP <= 0 || in.RateBP > 100000 {
		return domain.DepositView{}, fmt.Errorf("%w: ставка должна быть от 0.01%% до 1000%%", domain.ErrValidation)
	}
	if in.Payout == "" {
		in.Payout = domain.PayoutMonthly
	}
	if !in.Payout.Valid() {
		return domain.DepositView{}, fmt.Errorf("%w: период выплат: daily, monthly, quarterly, yearly или end", domain.ErrValidation)
	}
	if in.TermMonths != nil && (*in.TermMonths < 1 || *in.TermMonths > 120) {
		return domain.DepositView{}, fmt.Errorf("%w: срок вклада должен быть от 1 до 120 месяцев", domain.ErrValidation)
	}
	if in.Payout == domain.PayoutAtEnd && in.TermMonths == nil {
		return domain.DepositView{}, fmt.Errorf("%w: для выплаты в конце срока укажите срок в месяцах", domain.ErrValidation)
	}
	if in.MaturityAt != nil {
		if !budget.ValidDate(*in.MaturityAt) {
			return domain.DepositView{}, fmt.Errorf("%w: дата окончания должна быть в формате YYYY-MM-DD", domain.ErrValidation)
		}
		maturity := budget.DateOnly(*in.MaturityAt, s.location)
		switch {
		case in.OpenedAt.IsZero() && in.TermMonths != nil:
			in.OpenedAt = domain.AddMonths(maturity, -*in.TermMonths)
			in.OpenedUnknown = false
		case !in.OpenedAt.IsZero() && in.TermMonths == nil:
			months, exact := domain.MonthsBetween(budget.DateOnly(in.OpenedAt, s.location), maturity)
			if !exact {
				return domain.DepositView{}, fmt.Errorf("%w: между датой открытия и окончания должно быть целое число месяцев, укажите срок", domain.ErrValidation)
			}
			in.TermMonths = &months
		}
	}
	if in.OpenedUnknown {
		in.OpenedAt = s.today()
		in.PreStart = true
		in.Comment = budget.WithNote(in.Comment, "дата открытия неизвестна, проценты считаются с даты записи")
	}
	if in.OpenedAt.IsZero() {
		in.OpenedAt = s.today()
	}
	if !budget.ValidDate(in.OpenedAt) {
		return domain.DepositView{}, fmt.Errorf("%w: дата открытия должна быть в формате YYYY-MM-DD", domain.ErrValidation)
	}
	in.OpenedAt = budget.DateOnly(in.OpenedAt, s.location)
	in.Bank = strings.TrimSpace(in.Bank)
	currency, err := s.depositCurrency(ctx, in.Currency)
	if err != nil {
		return domain.DepositView{}, err
	}
	in.Currency = currency
	if in.AccountID, err = s.pickAccount(ctx, in.UserID, in.AccountID, in.Currency); err != nil {
		return domain.DepositView{}, err
	}
	if !in.AllowDuplicate {
		existing, err := s.repo.ListDeposits(ctx, &in.UserID)
		if err != nil {
			return domain.DepositView{}, err
		}
		for _, d := range existing {
			if d.ClosedAt != nil {
				continue
			}
			if d.Principal == in.Principal && d.RateBP == in.RateBP && d.OpenedAt.Format("2006-01-02") == in.OpenedAt.Format("2006-01-02") && s.now().Sub(d.CreatedAt) < budget.DuplicateWindow {
				return domain.DepositView{}, fmt.Errorf("%w: вклад %s ₽ под %d.%02d%% от %s", domain.ErrDuplicate, d.Principal, d.RateBP/100, d.RateBP%100, d.OpenedAt.Format("2006-01-02"))
			}
		}
	}
	deposit, err := s.repo.CreateDeposit(ctx, in)
	if err != nil {
		return domain.DepositView{}, err
	}
	return s.depositView(ctx, deposit), nil
}

func (s *Service) ListDeposits(ctx context.Context, userID *int64) ([]domain.DepositView, error) {
	if userID != nil && *userID <= 0 {
		return nil, fmt.Errorf("%w: некорректный user_id", domain.ErrValidation)
	}
	deposits, err := s.repo.ListDeposits(ctx, userID)
	if err != nil {
		return nil, err
	}
	views := make([]domain.DepositView, 0, len(deposits))
	for _, deposit := range deposits {
		views = append(views, s.depositView(ctx, deposit))
	}
	return views, nil
}

func (s *Service) UpdateDeposit(ctx context.Context, id int64, userID *int64, in domain.UpdateDeposit) (domain.DepositView, error) {
	if id <= 0 {
		return domain.DepositView{}, fmt.Errorf("%w: некорректный ID вклада", domain.ErrValidation)
	}
	if in == (domain.UpdateDeposit{}) {
		return domain.DepositView{}, fmt.Errorf("%w: нужно указать хотя бы одно поле для изменения", domain.ErrValidation)
	}
	if in.Principal != nil && !in.Principal.Valid() {
		return domain.DepositView{}, fmt.Errorf("%w: сумма вклада должна быть больше нуля", domain.ErrValidation)
	}
	if in.RateBP != nil && (*in.RateBP <= 0 || *in.RateBP > 100000) {
		return domain.DepositView{}, fmt.Errorf("%w: ставка должна быть от 0.01%% до 1000%%", domain.ErrValidation)
	}
	if in.Payout != nil && !in.Payout.Valid() {
		return domain.DepositView{}, fmt.Errorf("%w: период выплат: daily, monthly, quarterly, yearly или end", domain.ErrValidation)
	}
	if in.TermMonths != nil && (*in.TermMonths < 1 || *in.TermMonths > 120) {
		return domain.DepositView{}, fmt.Errorf("%w: срок вклада должен быть от 1 до 120 месяцев", domain.ErrValidation)
	}
	if in.OpenedAt != nil {
		if !budget.ValidDate(*in.OpenedAt) {
			return domain.DepositView{}, fmt.Errorf("%w: дата открытия должна быть в формате YYYY-MM-DD", domain.ErrValidation)
		}
		date := budget.DateOnly(*in.OpenedAt, s.location)
		in.OpenedAt = &date
	}
	if in.Bank != nil {
		bank := strings.TrimSpace(*in.Bank)
		in.Bank = &bank
	}
	if strings.TrimSpace(in.Currency) != "" {
		currency, err := s.depositCurrency(ctx, in.Currency)
		if err != nil {
			return domain.DepositView{}, err
		}
		in.Currency = currency
	}
	if in.AccountID != nil {
		deposits, err := s.repo.ListDeposits(ctx, userID)
		if err != nil {
			return domain.DepositView{}, err
		}
		owner := int64(0)
		for _, deposit := range deposits {
			if deposit.ID == id {
				owner = deposit.UserID
			}
		}
		if owner == 0 {
			return domain.DepositView{}, domain.ErrDepositNotFound
		}
		if in.AccountID, err = s.movedAccount(ctx, owner, in.AccountID); err != nil {
			return domain.DepositView{}, err
		}
	}
	deposit, err := s.repo.UpdateDeposit(ctx, id, userID, in)
	if err != nil {
		return domain.DepositView{}, err
	}
	return domain.DepositView{Deposit: deposit, State: deposit.StateAt(s.today())}, nil
}

func (s *Service) CloseDeposit(ctx context.Context, id int64, userID *int64) (domain.Deposit, error) {
	if id <= 0 {
		return domain.Deposit{}, fmt.Errorf("%w: некорректный ID вклада", domain.ErrValidation)
	}
	return s.repo.CloseDeposit(ctx, id, userID, s.today())
}

func (s *Service) depositCurrency(ctx context.Context, currency string) (string, error) {
	currency = strings.ToUpper(strings.TrimSpace(currency))
	if currency == "" || currency == "RUB" {
		return "RUB", nil
	}
	if !budget.ValidCurrency(currency) {
		return "", fmt.Errorf("%w: код валюты должен состоять из трёх латинских букв, например GEL", domain.ErrValidation)
	}
	if s.rates == nil {
		return "", fmt.Errorf("%w: вклады в валюте не поддерживаются, укажите сумму в рублях", domain.ErrValidation)
	}
	if _, err := s.rates.Rate(ctx, currency, s.today()); err != nil {
		return "", fmt.Errorf("%w: не удалось получить курс %s", domain.ErrValidation, currency)
	}
	return currency, nil
}

func (s *Service) depositView(ctx context.Context, deposit domain.Deposit) domain.DepositView {
	asOf := s.today()
	if deposit.ClosedAt != nil {
		asOf = deposit.ClosedAt.Time
	}
	view := domain.DepositView{Deposit: deposit, State: deposit.StateAt(asOf)}
	if deposit.ClosedAt == nil {
		if value, ok := s.rubles(ctx, view.State.Balance+view.State.AccruedInterest, deposit.Currency, asOf); ok {
			view.ValueRUB = &value
		}
	}
	return view
}
