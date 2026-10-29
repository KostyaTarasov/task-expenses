package postgres

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type executor interface {
	Begin(context.Context) (pgx.Tx, error)
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}
type transactionKey struct{}
type serialTransaction struct {
	tx pgx.Tx
	mu sync.Mutex
}

func (p *Store) db(ctx context.Context) executor {
	if tx, ok := ctx.Value(transactionKey{}).(*serialTransaction); ok {
		return tx
	}
	return p.pool
}
func (t *serialTransaction) Begin(ctx context.Context) (pgx.Tx, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.tx.Begin(ctx)
}
func (t *serialTransaction) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.tx.Exec(ctx, sql, args...)
}
func (t *serialTransaction) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	t.mu.Lock()
	rows, err := t.tx.Query(ctx, sql, args...)
	if err != nil {
		t.mu.Unlock()
		return nil, err
	}
	return &serialRows{Rows: rows, release: t.mu.Unlock}, nil
}
func (t *serialTransaction) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	t.mu.Lock()
	return serialRow{row: t.tx.QueryRow(ctx, sql, args...), release: t.mu.Unlock}
}

type serialRow struct {
	row     pgx.Row
	release func()
}

func (r serialRow) Scan(args ...any) error { defer r.release(); return r.row.Scan(args...) }

type serialRows struct {
	pgx.Rows
	release func()
	once    sync.Once
}

func (r *serialRows) Close() { r.Rows.Close(); r.once.Do(r.release) }
func (r *serialRows) Next() bool {
	next := r.Rows.Next()
	if !next {
		r.Close()
	}
	return next
}

func (p *Store) ExecuteEffect(ctx context.Context, userID int64, update string, slot int, fingerprint string, run func(context.Context) string, committedError func(error) string) (string, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `INSERT INTO assistant_effects(user_id,update_key,slot,fingerprint) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, userID, update, slot, fingerprint)
	if err != nil {
		return "", err
	}
	if tag.RowsAffected() == 0 {
		var stored, result string
		if err := tx.QueryRow(ctx, `SELECT fingerprint,result FROM assistant_effects WHERE user_id=$1 AND update_key=$2 AND slot=$3`, userID, update, slot).Scan(&stored, &result); err != nil {
			return "", err
		}
		if stored != fingerprint {
			return "", errors.New("повтор сообщения содержит другую команду; проверьте ранее сохранённые записи")
		}
		return result, nil
	}
	callbacks := []func() error{}
	effectCtx := domain.WithCommitCallbacks(context.WithValue(ctx, transactionKey{}, &serialTransaction{tx: tx}), &callbacks)
	result := run(effectCtx)
	stored := result
	if len(callbacks) > 0 {
		stored = committedError(nil)
	}
	if _, err := tx.Exec(ctx, `UPDATE assistant_effects SET result=$4 WHERE user_id=$1 AND update_key=$2 AND slot=$3`, userID, update, slot, stored); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	var deliveryErr error
	for _, callback := range callbacks {
		deliveryErr = errors.Join(deliveryErr, callback())
	}
	if len(callbacks) > 0 {
		if deliveryErr != nil {
			result = committedError(deliveryErr)
		}
		updateCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if _, err := p.pool.Exec(updateCtx, `UPDATE assistant_effects SET result=$4 WHERE user_id=$1 AND update_key=$2 AND slot=$3`, userID, update, slot, result); err != nil {
			return stored, err
		}
	}
	return result, nil
}

func (p *Store) PreviousEffects(ctx context.Context, userID int64, update string) ([]string, error) {
	rows, err := p.pool.Query(ctx, `SELECT result FROM assistant_effects WHERE user_id=$1 AND update_key=$2 ORDER BY slot LIMIT 65`, userID, update)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var results []string
	for rows.Next() {
		var result string
		if err := rows.Scan(&result); err != nil {
			return nil, err
		}
		results = append(results, result)
	}
	return results, rows.Err()
}
