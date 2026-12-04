package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5"
)

func (p *Store) RecordProductStart(ctx context.Context, userID int64, name, sourceTag string) (bool, error) {
	var first bool
	if err := p.db(ctx).QueryRow(ctx, `SELECT NOT EXISTS (SELECT 1 FROM product_events WHERE user_id = $1 AND kind = 'start')`, userID).Scan(&first); err != nil {
		return false, fmt.Errorf("проверить первый запуск: %w", err)
	}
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
		return false, fmt.Errorf("записать первый запуск: %w", err)
	}
	return first, nil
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

func (p *Store) RecordPhotoIntent(ctx context.Context, key, choice string, day domain.Date) error {
	_, err := p.db(ctx).Exec(ctx, `INSERT INTO anonymous_product_events (event_key,kind,choice,occurred_on)
		VALUES ($1,'photo_intent',$2,$3::date) ON CONFLICT DO NOTHING`, key, choice, day.String())
	if err != nil {
		return fmt.Errorf("учесть действие с фото: %w", err)
	}
	return nil
}

func (p *Store) RecordExpiredReceipts(ctx context.Context, now time.Time) error {
	_, err := p.db(ctx).Exec(ctx, `INSERT INTO anonymous_product_events (event_key,kind,occurred_on)
		SELECT md5('receipt-expiry:' || id),'receipt_expired',(expires_at AT TIME ZONE 'UTC')::date
		FROM receipt_drafts d
		WHERE status='draft' AND collaboration->>'state'='collecting' AND expires_at <= $1
			AND NOT EXISTS (SELECT FROM anonymous_product_events e
				WHERE e.kind='receipt_expired' AND e.event_key=md5('receipt-expiry:' || d.id))
		ORDER BY expires_at LIMIT 500 ON CONFLICT DO NOTHING`, now)
	if err != nil {
		return fmt.Errorf("учесть истёкшие чеки: %w", err)
	}
	return nil
}
