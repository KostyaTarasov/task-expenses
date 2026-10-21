package memory

import (
	"context"
	"sort"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (r *Repository) CreateDebt(_ context.Context, in domain.CreateDebt) (domain.Debt, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.nextDebtID++
	now := time.Now()
	creditor, debtor := domain.DebtParties(in.UserID, in.Direction)
	d := domain.Debt{
		ID:           r.nextDebtID,
		CreatedBy:    in.UserID,
		CreditorID:   creditor,
		DebtorID:     debtor,
		Counterparty: in.Counterparty,
		Amount:       in.Amount,
		LentAt:       domain.Date{Time: in.LentAt},
		Comment:      in.Comment,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if in.DueAt != nil {
		d.DueAt = &domain.Date{Time: *in.DueAt}
	}
	r.debts[d.ID] = d
	return r.withPayments(d), nil
}

func (r *Repository) GetDebt(_ context.Context, id, userID int64) (domain.Debt, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	d, err := r.getDebt(id, userID)
	if err != nil {
		return domain.Debt{}, err
	}
	return r.withPayments(d), nil
}

func (r *Repository) ListDebts(_ context.Context, f domain.DebtFilter) ([]domain.Debt, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	debts := []domain.Debt{}
	for _, d := range r.debts {
		if !party(d, f.UserID) {
			continue
		}
		d = r.withPayments(d)
		if !f.IncludeClosed && d.Repaid >= d.Amount {
			continue
		}
		debts = append(debts, d)
	}
	sort.Slice(debts, func(i, j int) bool {
		if !debts[i].LentAt.Equal(debts[j].LentAt.Time) {
			return debts[i].LentAt.Before(debts[j].LentAt.Time)
		}
		return debts[i].ID < debts[j].ID
	})
	return debts, nil
}

func (r *Repository) UpdateDebt(_ context.Context, id, userID int64, in domain.UpdateDebt) (domain.Debt, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	d, err := r.getDebt(id, userID)
	if err != nil {
		return domain.Debt{}, err
	}
	if in.Counterparty != nil {
		d.Counterparty = *in.Counterparty
	}
	if in.Amount != nil {
		d.Amount = *in.Amount
	}
	if in.LentAt != nil {
		d.LentAt = domain.Date{Time: *in.LentAt}
	}
	if in.DueAt != nil {
		d.DueAt = &domain.Date{Time: *in.DueAt}
	}
	if in.Comment != nil {
		d.Comment = *in.Comment
	}
	d.UpdatedAt = time.Now()
	r.debts[id] = d
	return r.withPayments(d), nil
}

func (r *Repository) DeleteDebt(_ context.Context, id, userID int64) (domain.Debt, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	d, err := r.getDebt(id, userID)
	if err != nil {
		return domain.Debt{}, err
	}
	d = r.withPayments(d)
	for _, payment := range d.Payments {
		delete(r.payments, payment.ID)
	}
	delete(r.debts, id)
	return d, nil
}

func (r *Repository) AddDebtPayment(_ context.Context, in domain.CreateDebtPayment) (domain.DebtPayment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, err := r.getDebt(in.DebtID, in.UserID); err != nil {
		return domain.DebtPayment{}, err
	}
	r.nextPaymentID++
	payment := domain.DebtPayment{
		ID:        r.nextPaymentID,
		DebtID:    in.DebtID,
		CreatedBy: in.UserID,
		Amount:    in.Amount,
		PaidAt:    domain.Date{Time: in.PaidAt},
		Comment:   in.Comment,
		CreatedAt: time.Now(),
	}
	r.payments[payment.ID] = payment
	return payment, nil
}

func (r *Repository) DeleteDebtPayment(_ context.Context, id, userID int64) (domain.DebtPayment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	payment, ok := r.payments[id]
	if !ok {
		return domain.DebtPayment{}, domain.ErrPaymentNotFound
	}
	if _, err := r.getDebt(payment.DebtID, userID); err != nil {
		return domain.DebtPayment{}, domain.ErrPaymentNotFound
	}
	delete(r.payments, id)
	return payment, nil
}

func (r *Repository) getDebt(id, userID int64) (domain.Debt, error) {
	d, ok := r.debts[id]
	if !ok || !party(d, userID) {
		return domain.Debt{}, domain.ErrDebtNotFound
	}
	return d, nil
}

func (r *Repository) withPayments(d domain.Debt) domain.Debt {
	d.Repaid, d.Payments = 0, []domain.DebtPayment{}
	for _, payment := range r.payments {
		if payment.DebtID == d.ID {
			d.Payments = append(d.Payments, payment)
			d.Repaid += payment.Amount
		}
	}
	sort.Slice(d.Payments, func(i, j int) bool { return d.Payments[i].ID < d.Payments[j].ID })
	return d
}

func party(d domain.Debt, userID int64) bool {
	return d.CreditorID != nil && *d.CreditorID == userID || d.DebtorID != nil && *d.DebtorID == userID
}
