package memory

import (
	"context"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (r *Repository) OperationDetails(_ context.Context, f domain.OperationFilter, income bool) ([]domain.OperationDetail, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	result := []domain.OperationDetail{}
	add := func(user int64, row domain.OperationDetail) {
		if f.UserID != nil && user != *f.UserID || f.From != nil && row.Date.Before(*f.From) || f.To != nil && row.Date.After(*f.To) {
			return
		}
		if f.Category != "" && f.Category != row.Category || !strings.Contains(strings.ToLower(row.Comment), strings.ToLower(strings.TrimSpace(f.Query))) {
			return
		}
		result = append(result, row)
	}
	if income {
		for _, e := range r.incomes {
			add(e.UserID, domain.OperationDetail{ID: e.ID, Source: e.Source, AccountAmount: e.AccountAmount, OperationTotal: domain.OperationTotal{Date: e.ReceivedAt.Time, Category: string(e.Category), Comment: e.Comment, Amount: e.Amount}})
		}
	} else {
		for _, e := range r.expenses {
			add(e.UserID, domain.OperationDetail{ID: e.ID, Source: e.Source, AccountAmount: e.AccountAmount, OperationTotal: domain.OperationTotal{Date: e.SpentAt.Time, Category: string(e.Category), Comment: e.Comment, Amount: e.Amount}})
		}
	}
	return result, nil
}
