package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5"
)

func (p *Store) WeeklyDigestEnabled(ctx context.Context, userID int64) (bool, error) {
	var enabled bool
	err := p.db(ctx).QueryRow(ctx, `SELECT weekly_digest_enabled FROM users WHERE telegram_id=$1`, userID).Scan(&enabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return enabled, nil
}

func (p *Store) SetWeeklyDigestEnabled(ctx context.Context, userID int64, enabled bool) error {
	tag, err := p.db(ctx).Exec(ctx, `UPDATE users SET weekly_digest_enabled=$2 WHERE telegram_id=$1`, userID, enabled)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("%w: пользователь не найден", domain.ErrValidation)
	}
	return nil
}

func (p *Store) WeeklyDigestRecipients(ctx context.Context, day time.Time) ([]int64, error) {
	rows, err := p.db(ctx).Query(ctx, `SELECT telegram_id FROM users WHERE weekly_digest_enabled=TRUE AND (weekly_digest_sent_on IS NULL OR weekly_digest_sent_on < $1) ORDER BY telegram_id`, day)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (p *Store) MarkWeeklyDigestSent(ctx context.Context, userID int64, day time.Time) error {
	_, err := p.db(ctx).Exec(ctx, `UPDATE users SET weekly_digest_sent_on=$2 WHERE telegram_id=$1`, userID, day)
	return err
}
