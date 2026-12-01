package budget

import (
	"context"
	"fmt"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const EditSessionTTL = 10 * time.Minute

func (s *Service) SaveEditSession(ctx context.Context, userID int64, expenseIDs, incomeIDs []int64) (string, error) {
	if userID <= 0 {
		return "", domain.ErrUnauthorized
	}
	token, err := s.repo.CreateOperationEditSession(ctx, userID, expenseIDs, incomeIDs, s.now().Add(EditSessionTTL))
	if err != nil {
		return "", fmt.Errorf("сохранить сессию редактирования: %w", err)
	}
	return token, nil
}

func (s *Service) GetEditSession(ctx context.Context, token string, userID int64) ([]domain.Expense, []domain.Income, error) {
	if userID <= 0 || token == "" {
		return nil, nil, domain.ErrUnauthorized
	}
	expenseIDs, incomeIDs, err := s.repo.GetOperationEditSession(ctx, token, userID)
	if err != nil {
		return nil, nil, err
	}
	expenses := make([]domain.Expense, 0, len(expenseIDs))
	for _, id := range expenseIDs {
		e, err := s.repo.GetExpense(ctx, id, &userID)
		if err != nil {
			continue
		}
		expenses = append(expenses, e)
	}
	incomes := make([]domain.Income, 0, len(incomeIDs))
	for _, id := range incomeIDs {
		i, err := s.repo.GetIncome(ctx, id, &userID)
		if err != nil {
			continue
		}
		incomes = append(incomes, i)
	}
	return expenses, incomes, nil
}

func (s *Service) DeleteEditSession(ctx context.Context, token string, userID int64) error {
	if userID <= 0 || token == "" {
		return domain.ErrUnauthorized
	}
	return s.repo.DeleteOperationEditSession(ctx, token, userID)
}
