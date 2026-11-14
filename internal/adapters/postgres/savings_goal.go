package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5"
)

func (p *Store) UpdateSavingsGoal(ctx context.Context, userID, accountID int64, target *domain.Money) error {
	err := pgx.BeginFunc(ctx, p.db(ctx), func(tx pgx.Tx) error {
		var id int64
		if err := tx.QueryRow(ctx, `SELECT telegram_id FROM users WHERE telegram_id=$1 FOR NO KEY UPDATE`, userID).Scan(&id); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return domain.ErrUnauthorized
			}
			return fmt.Errorf("заблокировать профиль: %w", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE accounts SET savings_target=NULL WHERE user_id=$1 AND id <> $2 AND savings_target IS NOT NULL`, userID, accountID); err != nil {
			return fmt.Errorf("снять предыдущую цель: %w", err)
		}
		if target == nil {
			return nil
		}
		result, err := tx.Exec(ctx, `UPDATE accounts SET savings_target=$3 WHERE user_id=$1 AND id=$2 AND NOT archived`, userID, accountID, *target)
		if err != nil {
			return fmt.Errorf("записать цель на счёт: %w", err)
		}
		if result.RowsAffected() == 0 {
			return domain.ErrAccountNotFound
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("изменить цель накопления: %w", err)
	}
	return nil
}
