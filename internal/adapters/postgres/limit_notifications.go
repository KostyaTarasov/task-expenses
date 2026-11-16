package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5"
)

func (p *Store) SetCategoryLimitAndQueue(ctx context.Context, limit domain.CategoryLimit, month time.Time) error {
	if limit.Amount == 0 {
		return p.SetCategoryLimit(ctx, limit)
	}
	_, err := p.db(ctx).Exec(ctx, `WITH changed AS (
		INSERT INTO category_limits (user_id,category,amount,currency) VALUES ($1,$2,$3,COALESCE(NULLIF($5,''),'RUB'))
		ON CONFLICT (user_id,category) DO UPDATE SET amount=EXCLUDED.amount,currency=EXCLUDED.currency,updated_at=now()
		RETURNING user_id,category
	), queued AS (
		INSERT INTO category_limit_events (user_id,category,month) SELECT user_id,category,$4::date FROM changed
		ON CONFLICT (user_id,category,month) DO UPDATE SET revision=category_limit_events.revision+1,available_at=now()
		RETURNING user_id
	) SELECT pg_notify('category_limit_events','changed') FROM queued`, limit.UserID, limit.Category, limit.Amount, month, limit.Currency)
	return err
}

func (p *Store) CategoryLimitSpent(ctx context.Context, userID int64, category domain.Category, from, to time.Time) (domain.Money, error) {
	if userID <= 0 || !category.Valid() {
		return 0, domain.ErrValidation
	}
	var spent domain.Money
	err := p.db(ctx).QueryRow(ctx, `SELECT coalesce(sum(amount),0) FROM expenses
		WHERE user_id=$1 AND category=$2 AND spent_at BETWEEN $3 AND $4`, userID, category, from, to).Scan(&spent)
	return spent, err
}

func (p *Store) SentLimitLevel(ctx context.Context, event domain.CategoryLimitEvent) (int, error) {
	var level int
	err := p.db(ctx).QueryRow(ctx, `SELECT sent_level FROM category_limit_notifications WHERE user_id=$1 AND category=$2 AND month=$3`, event.UserID, event.Category, event.Month.Time).Scan(&level)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return level, err
}

func (p *Store) ClaimLimitEvent(ctx context.Context, token string, now, until time.Time) (domain.CategoryLimitEvent, bool, error) {
	if token == "" || !until.After(now) {
		return domain.CategoryLimitEvent{}, false, domain.ErrValidation
	}
	var event domain.CategoryLimitEvent
	err := p.db(ctx).QueryRow(ctx, `WITH next AS (
		SELECT user_id, category, month FROM category_limit_events
		WHERE available_at<=$2 AND (locked_until IS NULL OR locked_until<=$2)
		ORDER BY available_at, user_id, category, month FOR UPDATE SKIP LOCKED LIMIT 1
	)
	UPDATE category_limit_events e SET claim_token=$1, locked_until=$3 FROM next n
	WHERE e.user_id=n.user_id AND e.category=n.category AND e.month=n.month
	RETURNING e.user_id,e.category,e.month,e.revision`, token, now, until).Scan(&event.UserID, &event.Category, &event.Month, &event.Revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return event, false, nil
	}
	return event, err == nil, err
}

func (p *Store) FinishLimitEvent(ctx context.Context, event domain.CategoryLimitEvent, token string, level int, retryAt time.Time) (err error) {
	if level != 0 && level != 80 && level != 100 {
		return domain.ErrValidation
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if rollbackErr := tx.Rollback(ctx); rollbackErr != nil && !errors.Is(rollbackErr, pgx.ErrTxClosed) {
			err = errors.Join(err, rollbackErr)
		}
	}()
	var revision int64
	err = tx.QueryRow(ctx, `SELECT revision FROM category_limit_events
		WHERE user_id=$1 AND category=$2 AND month=$3 AND claim_token=$4 FOR UPDATE`, event.UserID, event.Category, event.Month.Time, token).Scan(&revision)
	if err != nil {
		return err
	}
	if level > 0 {
		_, err = tx.Exec(ctx, `INSERT INTO category_limit_notifications (user_id,category,month,sent_level) VALUES ($1,$2,$3,$4)
			ON CONFLICT (user_id,category,month) DO UPDATE SET sent_level=greatest(category_limit_notifications.sent_level,EXCLUDED.sent_level)`, event.UserID, event.Category, event.Month.Time, level)
		if err != nil {
			return err
		}
	}
	if revision == event.Revision && (level > 0 || retryAt.IsZero()) {
		_, err = tx.Exec(ctx, `DELETE FROM category_limit_events WHERE user_id=$1 AND category=$2 AND month=$3 AND claim_token=$4`, event.UserID, event.Category, event.Month.Time, token)
	} else {
		_, err = tx.Exec(ctx, `UPDATE category_limit_events SET claim_token=NULL,locked_until=NULL,
			available_at=CASE WHEN revision=$5 THEN $6 ELSE available_at END
			WHERE user_id=$1 AND category=$2 AND month=$3 AND claim_token=$4`, event.UserID, event.Category, event.Month.Time, token, event.Revision, retryAt)
		if err == nil {
			_, err = tx.Exec(ctx, `SELECT pg_notify('category_limit_events','changed')`)
		}
	}
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (p *Store) WatchLimitEvents(ctx context.Context, run func(context.Context) error) (err error) {
	conn, err := pgx.ConnectConfig(ctx, p.pool.Config().ConnConfig.Copy())
	if err != nil {
		return err
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err = errors.Join(err, conn.Close(closeCtx))
	}()
	if _, err := conn.Exec(ctx, `LISTEN category_limit_events`); err != nil {
		return err
	}
	for ctx.Err() == nil {
		if err := run(ctx); err != nil {
			return err
		}
		var next *time.Time
		if err := p.pool.QueryRow(ctx, `SELECT min(greatest(available_at,coalesce(locked_until,available_at))) FROM category_limit_events`).Scan(&next); err != nil {
			return err
		}
		waitCtx, cancel := context.WithCancel(ctx)
		if next != nil {
			cancel()
			waitCtx, cancel = context.WithDeadline(ctx, *next)
		}
		_, err := conn.WaitForNotification(waitCtx)
		cancel()
		if err != nil && !errors.Is(err, context.DeadlineExceeded) {
			return err
		}
	}
	return ctx.Err()
}
