package memory

import (
	"context"
	"slices"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (r *Repository) PaymentDetails(_ context.Context, userIDs []int64) (map[int64][]domain.PaymentDetails, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	details := map[int64][]domain.PaymentDetails{}
	for _, id := range userIDs {
		if found := r.paymentDetails[id]; len(found) > 0 {
			details[id] = slices.Clone(found)
		}
	}
	return details, nil
}

func (r *Repository) AddPaymentDetails(_ context.Context, userID int64, details []domain.PaymentDetails) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.initPayments()
	for _, d := range details {
		mine := r.paymentDetails[userID]
		if i := slices.IndexFunc(mine, func(found domain.PaymentDetails) bool { return found.Number == d.Number }); i >= 0 {
			mine[i].Bank = d.Bank
			continue
		}
		r.nextID++
		d.ID = r.nextID
		r.paymentDetails[userID] = append(mine, d)
	}
	r.paymentPrompted[userID] = true
	return nil
}

func (r *Repository) DeletePaymentDetails(_ context.Context, userID, id int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.initPayments()
	r.paymentDetails[userID] = slices.DeleteFunc(r.paymentDetails[userID], func(d domain.PaymentDetails) bool { return d.ID == id })
	return nil
}

func (r *Repository) MarkPaymentPrompted(_ context.Context, userID int64) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.initPayments()
	if r.paymentPrompted[userID] || len(r.paymentDetails[userID]) > 0 {
		return false, nil
	}
	r.paymentPrompted[userID] = true
	return true, nil
}

func (r *Repository) initPayments() {
	if r.paymentPrompted == nil {
		r.paymentDetails = map[int64][]domain.PaymentDetails{}
		r.paymentPrompted = map[int64]bool{}
	}
}
