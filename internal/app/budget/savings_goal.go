package budget

import (
	"context"
	"fmt"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type SavingsGoalRepository interface {
	UpdateSavingsGoal(ctx context.Context, userID, accountID int64, target *domain.Money) error
}

func (s *Service) WithSavingsGoals(repo SavingsGoalRepository) *Service {
	s.savingsGoals = repo
	return s
}

func (s *Service) SetSavingsGoal(ctx context.Context, userID, accountID int64, target domain.Money) error {
	if accountID <= 0 {
		return fmt.Errorf("%w: выбери отдельный счёт для накоплений", domain.ErrValidation)
	}
	if !target.Valid() {
		return fmt.Errorf("%w: сумма цели должна быть больше нуля", domain.ErrValidation)
	}
	return s.updateSavingsGoal(ctx, userID, accountID, &target)
}

func (s *Service) RemoveSavingsGoal(ctx context.Context, userID int64) error {
	return s.updateSavingsGoal(ctx, userID, 0, nil)
}

func (s *Service) updateSavingsGoal(ctx context.Context, userID, accountID int64, target *domain.Money) error {
	if userID <= 0 {
		return domain.ErrUnauthorized
	}
	if s.savingsGoals == nil {
		return fmt.Errorf("%w: цели накопления недоступны", domain.ErrValidation)
	}
	return s.savingsGoals.UpdateSavingsGoal(ctx, userID, accountID, target)
}
