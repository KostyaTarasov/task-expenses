package memory

import (
	"context"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (r *Repository) PaymentDetails(_ context.Context, userIDs []int64) (map[int64]domain.PaymentDetails, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	details := map[int64]domain.PaymentDetails{}
	for _, id := range userIDs {
		if found, ok := r.paymentDetails[id]; ok && found.Number != "" {
			details[id] = found
		}
	}
	return details, nil
}

func (r *Repository) SetPaymentDetails(_ context.Context, userID int64, details domain.PaymentDetails) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.paymentDetails == nil {
		r.paymentDetails = map[int64]domain.PaymentDetails{}
		r.paymentPrompted = map[int64]bool{}
	}
	r.paymentDetails[userID] = details
	r.paymentPrompted[userID] = true
	return nil
}

func (r *Repository) MarkPaymentPrompted(_ context.Context, userID int64) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.paymentPrompted == nil {
		r.paymentDetails = map[int64]domain.PaymentDetails{}
		r.paymentPrompted = map[int64]bool{}
	}
	if r.paymentPrompted[userID] || r.paymentDetails[userID].Number != "" {
		return false, nil
	}
	r.paymentPrompted[userID] = true
	return true, nil
}
