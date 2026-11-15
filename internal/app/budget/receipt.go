package budget

import (
	"context"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (s *Service) ReceiptPlacement(ctx context.Context, userID int64, requested *int64, original domain.Money, currency string, rubles domain.Money, date time.Time) (*int64, domain.Money, error) {
	if requested == nil || *requested == 0 {
		return s.placeOperation(ctx, userID, requested, original, currency, rubles, date)
	}
	account, amount, err := s.movedOperation(ctx, userID, requested, nil, &original, currency, rubles, nil, date)
	if err != nil {
		return nil, 0, err
	}
	return account, *amount, nil
}
