package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5"
)

func (p *Store) RecordProductStart(ctx context.Context, userID int64, name, sourceTag string) error {
	_, err := p.db(ctx).Exec(ctx, `WITH profile AS (
		INSERT INTO users (telegram_id, name) VALUES ($1, $2)
		ON CONFLICT (telegram_id) DO UPDATE SET name = EXCLUDED.name
		RETURNING telegram_id
	), first_start AS (
		INSERT INTO product_events (user_id, kind, source_tag)
		SELECT telegram_id, 'start', NULLIF($3, '') FROM profile
		ON CONFLICT DO NOTHING
		RETURNING user_id, source_tag
	)
	INSERT INTO receipt_analytics_cohorts (user_id, source)
	SELECT user_id, 'external' FROM first_start WHERE source_tag IS NOT NULL
	ON CONFLICT (user_id) DO NOTHING`, userID, name, sourceTag)
	if err != nil {
		return fmt.Errorf("записать первый запуск: %w", err)
	}
	return nil
}

func (p *Store) UndoExpense(ctx context.Context, id, userID int64) (domain.Expense, error) {
	expense, err := scanExpense(p.db(ctx).QueryRow(ctx, `WITH removed AS (
		DELETE FROM expenses WHERE id = $1 AND user_id = $2 AND transfer_id IS NULL
		RETURNING *
	), event AS (
		INSERT INTO product_events (user_id, kind)
		SELECT user_id, 'undo' FROM removed
	)
	SELECT `+expenseColumns+` FROM removed`, id, userID))
	if errors.Is(err, pgx.ErrNoRows) {
		return expense, domain.ErrNotFound
	}
	if err != nil {
		return expense, fmt.Errorf("отменить расход и учесть событие: %w", err)
	}
	return expense, nil
}
