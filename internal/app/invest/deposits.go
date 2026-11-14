package invest

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (s *Service) CreateDeposit(ctx context.Context, in domain.CreateDeposit) (domain.DepositView, error) {
	in, err := s.prepareDeposit(ctx, in)
	if err != nil {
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

func (s *Service) prepareDeposit(ctx context.Context, in domain.CreateDeposit) (domain.CreateDeposit, error) {
	if in.UserID <= 0 {
		return domain.CreateDeposit{}, fmt.Errorf("%w: требуется user_id", domain.ErrValidation)
	}
	if !in.Principal.Valid() {
		return domain.CreateDeposit{}, fmt.Errorf("%w: сумма вклада должна быть больше нуля", domain.ErrValidation)
	}
	if in.RateBP <= 0 || in.RateBP > 100000 {
		return domain.CreateDeposit{}, fmt.Errorf("%w: ставка должна быть от 0.01%% до 1000%%", domain.ErrValidation)
	}
	if in.Payout == "" {
		in.Payout = domain.PayoutMonthly
	}
	if !in.Payout.Valid() {
		return domain.CreateDeposit{}, fmt.Errorf("%w: период выплат: daily, monthly, quarterly, yearly или end", domain.ErrValidation)
	}
	if err := validateDepositTerm(in.TermMonths, in.TermDays); err != nil {
		return domain.CreateDeposit{}, err
	}
	if in.MaturityAt != nil {
		if !budget.ValidDate(*in.MaturityAt) {
			return domain.CreateDeposit{}, fmt.Errorf("%w: дата окончания должна быть в формате YYYY-MM-DD", domain.ErrValidation)
		}
		maturity := budget.DateOnly(*in.MaturityAt, s.location)
		in.MaturityAt = &maturity
		switch {
		case in.OpenedAt.IsZero() && in.TermMonths != nil:
			in.OpenedAt = domain.AddMonths(maturity, -*in.TermMonths)
			in.OpenedUnknown = false
		case in.OpenedAt.IsZero() && in.TermDays != nil:
			in.OpenedAt = maturity.AddDate(0, 0, -*in.TermDays)
			in.OpenedUnknown = false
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
		return domain.CreateDeposit{}, fmt.Errorf("%w: дата открытия должна быть в формате YYYY-MM-DD", domain.ErrValidation)
	}
	in.OpenedAt = budget.DateOnly(in.OpenedAt, s.location)
	months, days, err := depositTerm(in.OpenedAt, in.TermMonths, in.TermDays, in.MaturityAt)
	if err != nil {
		return domain.CreateDeposit{}, err
	}
	in.TermMonths, in.TermDays = months, days
	if in.Payout == domain.PayoutAtEnd && months == nil && days == nil {
		return domain.CreateDeposit{}, fmt.Errorf("%w: для выплаты в конце срока укажи срок или дату окончания", domain.ErrValidation)
	}
	in.Bank = strings.TrimSpace(in.Bank)
	currency, err := s.depositCurrency(ctx, in.Currency)
	if err != nil {
		return domain.CreateDeposit{}, err
	}
	in.Currency = currency
	if in.AccountID, err = s.pickAccount(ctx, in.UserID, in.AccountID, in.Currency); err != nil {
		return domain.CreateDeposit{}, err
	}
	return in, nil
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
	if err := validateDepositTerm(in.TermMonths, in.TermDays); err != nil {
		return domain.DepositView{}, err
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
	if in.AccountID != nil || in.MaturityAt != nil || in.Payout != nil {
		deposits, err := s.repo.ListDeposits(ctx, userID)
		if err != nil {
			return domain.DepositView{}, err
		}
		var current domain.Deposit
		for _, deposit := range deposits {
			if deposit.ID == id {
				current = deposit
			}
		}
		if current.UserID == 0 || current.ClosedAt != nil {
			return domain.DepositView{}, domain.ErrDepositNotFound
		}
		if in.MaturityAt != nil {
			if !budget.ValidDate(*in.MaturityAt) {
				return domain.DepositView{}, fmt.Errorf("%w: дата окончания должна быть в формате YYYY-MM-DD", domain.ErrValidation)
			}
			maturity := budget.DateOnly(*in.MaturityAt, s.location)
			opened := budget.DateOnly(current.OpenedAt.Time, s.location)
			if in.OpenedAt != nil {
				opened = *in.OpenedAt
			}
			in.TermMonths, in.TermDays, err = depositTerm(opened, in.TermMonths, in.TermDays, &maturity)
			if err != nil {
				return domain.DepositView{}, err
			}
		}
		months, days := current.TermMonths, current.TermDays
		if in.TermMonths != nil {
			months, days = in.TermMonths, nil
		} else if in.TermDays != nil {
			months, days = nil, in.TermDays
		}
		payout := current.Payout
		if in.Payout != nil {
			payout = *in.Payout
		}
		if payout == domain.PayoutAtEnd && months == nil && days == nil {
			return domain.DepositView{}, fmt.Errorf("%w: для выплаты в конце срока укажи срок или дату окончания", domain.ErrValidation)
		}
		if in.AccountID != nil {
			if in.AccountID, err = s.movedAccount(ctx, current.UserID, in.AccountID); err != nil {
				return domain.DepositView{}, err
			}
		}
	}
	deposit, err := s.repo.UpdateDeposit(ctx, id, userID, in)
	if err != nil {
		return domain.DepositView{}, err
	}
	return domain.DepositView{Deposit: deposit, State: deposit.StateAt(s.today())}, nil
}

func validateDepositTerm(months, days *int) error {
	if months != nil && days != nil {
		return fmt.Errorf("%w: укажи срок в месяцах или в днях", domain.ErrValidation)
	}
	if months != nil && (*months < 1 || *months > 120) {
		return fmt.Errorf("%w: срок вклада должен быть от 1 до 120 месяцев", domain.ErrValidation)
	}
	if days != nil && (*days < 1 || *days > 3660) {
		return fmt.Errorf("%w: срок вклада должен быть от 1 до 3660 дней", domain.ErrValidation)
	}
	return nil
}

func depositTerm(opened time.Time, months, days *int, maturity *time.Time) (*int, *int, error) {
	if maturity != nil {
		if !maturity.After(opened) {
			return nil, nil, fmt.Errorf("%w: дата окончания должна быть позже даты открытия", domain.ErrValidation)
		}
		if months == nil && days == nil {
			count, exact := domain.MonthsBetween(opened, *maturity)
			if exact {
				months = &count
			} else {
				start := time.Date(opened.Year(), opened.Month(), opened.Day(), 0, 0, 0, 0, time.UTC)
				end := time.Date(maturity.Year(), maturity.Month(), maturity.Day(), 0, 0, 0, 0, time.UTC)
				count = int(end.Sub(start) / (24 * time.Hour))
				days = &count
			}
		}
		deposit := domain.Deposit{OpenedAt: domain.Date{Time: opened}, TermMonths: months, TermDays: days}
		if end := deposit.MaturityAt(); end == nil || !end.Equal(*maturity) {
			return nil, nil, fmt.Errorf("%w: срок вклада не совпадает с датой окончания", domain.ErrValidation)
		}
	}
	if err := validateDepositTerm(months, days); err != nil {
		return nil, nil, err
	}
	return months, days, nil
}

func (s *Service) CloseDeposit(ctx context.Context, id int64, userID *int64) (domain.Deposit, error) {
	if id <= 0 {
		return domain.Deposit{}, fmt.Errorf("%w: некорректный ID вклада", domain.ErrValidation)
	}
	deposits, err := s.repo.ListDeposits(ctx, userID)
	if err != nil {
		return domain.Deposit{}, err
	}
	closedAt := s.today()
	for _, deposit := range deposits {
		if maturity := deposit.MaturityAt(); deposit.ID == id && maturity != nil && !after(*maturity, closedAt) {
			closedAt = budget.DateOnly(*maturity, s.location)
		}
	}
	return s.repo.CloseDeposit(ctx, id, userID, closedAt)
}

func (s *Service) ProlongDeposit(ctx context.Context, id int64, userID *int64, in domain.ProlongDeposit) (domain.DepositView, error) {
	if id <= 0 {
		return domain.DepositView{}, fmt.Errorf("%w: некорректный ID вклада", domain.ErrValidation)
	}
	if in.RateBP <= 0 || in.RateBP > 100000 {
		return domain.DepositView{}, fmt.Errorf("%w: ставка должна быть от 0.01%% до 1000%%", domain.ErrValidation)
	}
	if in.Payout != nil && !in.Payout.Valid() {
		return domain.DepositView{}, fmt.Errorf("%w: период выплат: daily, monthly, quarterly, yearly или end", domain.ErrValidation)
	}
	if err := validateDepositTerm(in.TermMonths, in.TermDays); err != nil {
		return domain.DepositView{}, err
	}
	deposits, err := s.repo.ListDeposits(ctx, userID)
	if err != nil {
		return domain.DepositView{}, err
	}
	var owner int64
	for _, deposit := range deposits {
		if deposit.ID == id && (userID == nil || deposit.UserID == *userID) {
			owner = deposit.UserID
		}
	}
	if owner == 0 {
		return domain.DepositView{}, domain.ErrDepositNotFound
	}
	var created domain.Deposit
	run := func(txCtx context.Context) error {
		current, err := s.userDeposit(txCtx, owner, id)
		if err != nil {
			return err
		}
		if current.ClosedAt != nil {
			return fmt.Errorf("%w: вклад уже закрыт", domain.ErrValidation)
		}
		maturity := current.MaturityAt()
		if maturity == nil {
			return fmt.Errorf("%w: у вклада нет срока, продлевать нечего", domain.ErrValidation)
		}
		if after(*maturity, s.today()) {
			return fmt.Errorf("%w: срок вклада закончится %s, продлить можно с этого дня", domain.ErrValidation, maturity.Format("02.01.2006"))
		}
		next := domain.CreateDeposit{UserID: current.UserID, Bank: current.Bank, Principal: current.Payoff(*maturity), RateBP: in.RateBP,
			OpenedAt: budget.DateOnly(*maturity, s.location), TermMonths: current.TermMonths, TermDays: current.TermDays, Payout: current.Payout,
			Capitalization: current.Capitalization, Comment: current.Comment, Currency: current.Currency, AccountID: current.AccountID}
		if in.TermMonths != nil || in.TermDays != nil {
			next.TermMonths, next.TermDays = in.TermMonths, in.TermDays
		}
		if in.Payout != nil {
			next.Payout = *in.Payout
		}
		if in.Capitalization != nil {
			next.Capitalization = *in.Capitalization
		}
		if _, err := s.repo.CloseDeposit(txCtx, current.ID, &current.UserID, next.OpenedAt); err != nil {
			return err
		}
		created, err = s.repo.CreateDeposit(txCtx, next)
		return err
	}
	if locker, ok := s.repo.(interface {
		WithDepositLock(context.Context, int64, int64, func(context.Context) error) error
	}); ok {
		err = locker.WithDepositLock(ctx, owner, id, run)
	} else {
		err = run(ctx)
	}
	if err != nil {
		return domain.DepositView{}, err
	}
	return s.depositView(ctx, created), nil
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
		return "", fmt.Errorf("%w: вклады в валюте не поддерживаются, укажи сумму в рублях", domain.ErrValidation)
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
