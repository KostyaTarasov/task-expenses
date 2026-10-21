package debt

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type Repository interface {
	CreateDebt(context.Context, domain.CreateDebt) (domain.Debt, error)
	GetDebt(context.Context, int64, int64) (domain.Debt, error)
	ListDebts(context.Context, domain.DebtFilter) ([]domain.Debt, error)
	UpdateDebt(context.Context, int64, int64, domain.UpdateDebt) (domain.Debt, error)
	DeleteDebt(context.Context, int64, int64) (domain.Debt, error)
	AddDebtPayment(context.Context, domain.CreateDebtPayment) (domain.DebtPayment, error)
	DeleteDebtPayment(context.Context, int64, int64) (domain.DebtPayment, error)
}

type Service struct {
	repo     Repository
	now      func() time.Time
	location *time.Location
}

const maxCounterparty = 64

func New(repo Repository, location *time.Location) *Service {
	return &Service{repo: repo, location: location, now: time.Now}
}

func (s *Service) today() time.Time { return budget.DateOnly(s.now().In(s.location), s.location) }

func (s *Service) Create(ctx context.Context, in domain.CreateDebt) (domain.Debt, error) {
	if in.UserID <= 0 {
		return domain.Debt{}, fmt.Errorf("%w: требуется user_id", domain.ErrValidation)
	}
	if !in.Direction.Valid() {
		return domain.Debt{}, fmt.Errorf("%w: укажите, кто кому должен: owed_to_me или i_owe", domain.ErrValidation)
	}
	name, err := counterparty(in.Counterparty)
	if err != nil {
		return domain.Debt{}, err
	}
	in.Counterparty = name
	if !in.Amount.Valid() {
		return domain.Debt{}, fmt.Errorf("%w: сумма долга должна быть больше нуля", domain.ErrValidation)
	}
	if err := rublesOnly(in.Currency); err != nil {
		return domain.Debt{}, err
	}
	if in.LentAt.IsZero() {
		in.LentAt = s.today()
	}
	if in.LentAt, err = s.date(in.LentAt, "дата долга"); err != nil {
		return domain.Debt{}, err
	}
	if in.DueAt != nil {
		due, err := s.date(*in.DueAt, "срок возврата")
		if err != nil {
			return domain.Debt{}, err
		}
		if due.Before(in.LentAt) {
			return domain.Debt{}, fmt.Errorf("%w: срок возврата не может быть раньше даты долга", domain.ErrValidation)
		}
		in.DueAt = &due
	}
	in.Comment = strings.TrimSpace(in.Comment)
	if !in.AllowDuplicate {
		existing, err := s.repo.ListDebts(ctx, domain.DebtFilter{UserID: in.UserID, IncludeClosed: true})
		if err != nil {
			return domain.Debt{}, err
		}
		for _, d := range existing {
			d = d.ViewedBy(in.UserID)
			if d.Direction == in.Direction && d.Amount == in.Amount && strings.EqualFold(d.Counterparty, in.Counterparty) && s.now().Sub(d.CreatedAt) < budget.DuplicateWindow {
				return domain.Debt{}, fmt.Errorf("%w: долг %s ₽ «%s»", domain.ErrDuplicate, d.Amount, d.Counterparty)
			}
		}
	}
	created, err := s.repo.CreateDebt(ctx, in)
	if err != nil {
		return domain.Debt{}, err
	}
	return created.ViewedBy(in.UserID), nil
}

func (s *Service) Get(ctx context.Context, id, userID int64) (domain.Debt, error) {
	if id <= 0 {
		return domain.Debt{}, fmt.Errorf("%w: некорректный ID долга", domain.ErrValidation)
	}
	if userID <= 0 {
		return domain.Debt{}, fmt.Errorf("%w: требуется user_id", domain.ErrValidation)
	}
	d, err := s.repo.GetDebt(ctx, id, userID)
	if err != nil {
		return domain.Debt{}, err
	}
	return d.ViewedBy(userID), nil
}

func (s *Service) List(ctx context.Context, f domain.DebtFilter) (domain.DebtList, error) {
	if f.UserID <= 0 {
		return domain.DebtList{}, fmt.Errorf("%w: требуется user_id", domain.ErrValidation)
	}
	debts, err := s.repo.ListDebts(ctx, f)
	if err != nil {
		return domain.DebtList{}, err
	}
	list := domain.DebtList{Items: make([]domain.Debt, 0, len(debts))}
	for _, d := range debts {
		d = d.ViewedBy(f.UserID)
		list.Items = append(list.Items, d)
		if d.Direction == domain.OwedToMe {
			list.OwedToMe += d.Remaining
		} else {
			list.IOwe += d.Remaining
		}
	}
	return list, nil
}

func (s *Service) Update(ctx context.Context, id, userID int64, in domain.UpdateDebt) (domain.Debt, error) {
	if in == (domain.UpdateDebt{}) {
		return domain.Debt{}, fmt.Errorf("%w: нужно указать хотя бы одно поле для изменения", domain.ErrValidation)
	}
	current, err := s.Get(ctx, id, userID)
	if err != nil {
		return domain.Debt{}, err
	}
	if in.Counterparty != nil {
		name, err := counterparty(*in.Counterparty)
		if err != nil {
			return domain.Debt{}, err
		}
		in.Counterparty = &name
	}
	if in.Amount != nil {
		if !in.Amount.Valid() {
			return domain.Debt{}, fmt.Errorf("%w: сумма долга должна быть больше нуля", domain.ErrValidation)
		}
		if *in.Amount < current.Repaid {
			return domain.Debt{}, fmt.Errorf("%w: уже вернули %s ₽, сумма долга не может быть меньше", domain.ErrValidation, current.Repaid)
		}
	}
	lent := current.LentAt.Time
	if in.LentAt != nil {
		if lent, err = s.date(*in.LentAt, "дата долга"); err != nil {
			return domain.Debt{}, err
		}
		in.LentAt = &lent
	}
	var due *time.Time
	if current.DueAt != nil {
		due = &current.DueAt.Time
	}
	if in.DueAt != nil {
		value, err := s.date(*in.DueAt, "срок возврата")
		if err != nil {
			return domain.Debt{}, err
		}
		in.DueAt, due = &value, &value
	}
	if due != nil && budget.DateOnly(*due, s.location).Before(budget.DateOnly(lent, s.location)) {
		return domain.Debt{}, fmt.Errorf("%w: срок возврата не может быть раньше даты долга", domain.ErrValidation)
	}
	if in.Comment != nil {
		comment := strings.TrimSpace(*in.Comment)
		in.Comment = &comment
	}
	updated, err := s.repo.UpdateDebt(ctx, id, userID, in)
	if err != nil {
		return domain.Debt{}, err
	}
	return updated.ViewedBy(userID), nil
}

func (s *Service) Delete(ctx context.Context, id, userID int64) (domain.Debt, error) {
	if id <= 0 {
		return domain.Debt{}, fmt.Errorf("%w: некорректный ID долга", domain.ErrValidation)
	}
	if userID <= 0 {
		return domain.Debt{}, fmt.Errorf("%w: требуется user_id", domain.ErrValidation)
	}
	deleted, err := s.repo.DeleteDebt(ctx, id, userID)
	if err != nil {
		return domain.Debt{}, err
	}
	return deleted.ViewedBy(userID), nil
}

func (s *Service) Repay(ctx context.Context, in domain.CreateDebtPayment) (domain.DebtPayment, domain.Debt, error) {
	current, err := s.Get(ctx, in.DebtID, in.UserID)
	if err != nil {
		return domain.DebtPayment{}, domain.Debt{}, err
	}
	if current.Remaining <= 0 {
		return domain.DebtPayment{}, domain.Debt{}, fmt.Errorf("%w: долг «%s» уже полностью возвращён", domain.ErrValidation, current.Counterparty)
	}
	if in.Amount == 0 {
		in.Amount = current.Remaining
	}
	if !in.Amount.Valid() {
		return domain.DebtPayment{}, domain.Debt{}, fmt.Errorf("%w: сумма возврата должна быть больше нуля", domain.ErrValidation)
	}
	if in.Amount > current.Remaining {
		return domain.DebtPayment{}, domain.Debt{}, fmt.Errorf("%w: возврат %s ₽ больше остатка долга «%s» %s ₽", domain.ErrValidation, in.Amount, current.Counterparty, current.Remaining)
	}
	if err := rublesOnly(in.Currency); err != nil {
		return domain.DebtPayment{}, domain.Debt{}, err
	}
	if in.PaidAt.IsZero() {
		in.PaidAt = s.today()
	}
	if in.PaidAt, err = s.date(in.PaidAt, "дата возврата"); err != nil {
		return domain.DebtPayment{}, domain.Debt{}, err
	}
	in.Comment = strings.TrimSpace(in.Comment)
	payment, err := s.repo.AddDebtPayment(ctx, in)
	if err != nil {
		return domain.DebtPayment{}, domain.Debt{}, err
	}
	updated, err := s.Get(ctx, in.DebtID, in.UserID)
	if err != nil {
		return domain.DebtPayment{}, domain.Debt{}, err
	}
	return payment, updated, nil
}

func (s *Service) DeletePayment(ctx context.Context, id, userID int64) (domain.DebtPayment, domain.Debt, error) {
	if id <= 0 {
		return domain.DebtPayment{}, domain.Debt{}, fmt.Errorf("%w: некорректный ID возврата", domain.ErrValidation)
	}
	if userID <= 0 {
		return domain.DebtPayment{}, domain.Debt{}, fmt.Errorf("%w: требуется user_id", domain.ErrValidation)
	}
	payment, err := s.repo.DeleteDebtPayment(ctx, id, userID)
	if err != nil {
		return domain.DebtPayment{}, domain.Debt{}, err
	}
	updated, err := s.Get(ctx, payment.DebtID, userID)
	if err != nil {
		return domain.DebtPayment{}, domain.Debt{}, err
	}
	return payment, updated, nil
}

func (s *Service) date(value time.Time, what string) (time.Time, error) {
	if !budget.ValidDate(value) {
		return time.Time{}, fmt.Errorf("%w: %s должна быть в формате YYYY-MM-DD", domain.ErrValidation, what)
	}
	return budget.DateOnly(value, s.location), nil
}

func counterparty(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		return "", fmt.Errorf("%w: укажите, с кем долг", domain.ErrValidation)
	}
	if utf8.RuneCountInString(name) > maxCounterparty {
		return "", fmt.Errorf("%w: имя должно быть не длиннее %d символов", domain.ErrValidation, maxCounterparty)
	}
	return name, nil
}

func rublesOnly(currency string) error {
	currency = strings.ToUpper(strings.TrimSpace(currency))
	if currency != "" && currency != "RUB" {
		return fmt.Errorf("%w: долги пока ведутся только в рублях, укажите сумму в рублях", domain.ErrValidation)
	}
	return nil
}
