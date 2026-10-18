package evalrepo

import (
	"context"
	"sync"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type Repository struct {
	mu       sync.Mutex
	nextID   int64
	expenses map[int64]domain.Expense
}

func New() *Repository {
	return &Repository{expenses: make(map[int64]domain.Expense)}
}

func (r *Repository) UpsertUser(context.Context, int64, string) error { return nil }

func (r *Repository) CreateExpense(_ context.Context, in domain.CreateExpense) (domain.Expense, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.nextID++
	now := time.Now()
	expense := domain.Expense{
		ID:        r.nextID,
		UserID:    in.UserID,
		Amount:    in.Amount,
		Category:  in.Category,
		SpentAt:   in.SpentAt,
		Comment:   in.Comment,
		CreatedAt: now,
		UpdatedAt: now,
	}
	r.expenses[expense.ID] = expense
	return expense, nil
}

func (r *Repository) GetExpense(_ context.Context, id int64, userID *int64) (domain.Expense, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.getExpense(id, userID)
}

func (r *Repository) ListExpenses(_ context.Context, filter domain.ExpenseFilter) (domain.ExpenseList, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	result := domain.ExpenseList{Items: []domain.Expense{}}
	for _, expense := range r.expenses {
		if filter.UserID != nil && expense.UserID != *filter.UserID {
			continue
		}
		if filter.Category != nil && expense.Category != *filter.Category {
			continue
		}
		if filter.From != nil && expense.SpentAt.Before(*filter.From) {
			continue
		}
		if filter.To != nil && expense.SpentAt.After(*filter.To) {
			continue
		}
		result.Items = append(result.Items, expense)
		result.TotalCount++
		result.TotalAmount += expense.Amount
	}
	return result, nil
}

func (r *Repository) UpdateExpense(
	_ context.Context,
	id int64,
	userID *int64,
	update domain.UpdateExpense,
) (domain.Expense, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	expense, err := r.getExpense(id, userID)
	if err != nil {
		return domain.Expense{}, err
	}
	if update.Amount != nil {
		expense.Amount = *update.Amount
	}
	if update.Category != nil {
		expense.Category = *update.Category
	}
	if update.SpentAt != nil {
		expense.SpentAt = *update.SpentAt
	}
	if update.Comment != nil {
		expense.Comment = *update.Comment
	}
	r.expenses[id] = expense
	return expense, nil
}

func (r *Repository) DeleteExpense(_ context.Context, id int64, userID *int64) (domain.Expense, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	expense, err := r.getExpense(id, userID)
	if err != nil {
		return domain.Expense{}, err
	}
	delete(r.expenses, id)
	return expense, nil
}

func (r *Repository) ListUsers(context.Context) ([]domain.User, error) {
	return []domain.User{{TelegramID: 1, Name: "Eval"}}, nil
}

func (r *Repository) getExpense(id int64, userID *int64) (domain.Expense, error) {
	expense, exists := r.expenses[id]
	if !exists || userID != nil && expense.UserID != *userID {
		return domain.Expense{}, domain.ErrNotFound
	}
	return expense, nil
}
