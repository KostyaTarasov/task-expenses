package postgres

import (
	"context"
	"errors"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5"
)

func (p *Store) withReconcileTransaction(ctx context.Context, lock func(pgx.Tx) error, run func(context.Context) error) (err error) {
	tx, err := p.db(ctx).Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if rollbackErr := tx.Rollback(ctx); rollbackErr != nil && !errors.Is(rollbackErr, pgx.ErrTxClosed) {
			err = errors.Join(err, rollbackErr)
		}
	}()
	if err := lock(tx); err != nil {
		return err
	}
	if err := run(context.WithValue(ctx, transactionKey{}, &serialTransaction{tx: tx})); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (p *Store) WithDepositLock(ctx context.Context, userID, depositID int64, run func(context.Context) error) error {
	return p.withReconcileTransaction(ctx, func(tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `SELECT id FROM deposits WHERE id=$1 AND user_id=$2 FOR UPDATE`, depositID, userID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrDepositNotFound
		}
		return err
	}, run)
}

func (p *Store) WithAccountLock(ctx context.Context, userID, accountID int64, run func(context.Context) error) error {
	return p.withReconcileTransaction(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('account-reconcile:' || $1::bigint::text || ':' || $2::bigint::text, 0))`, userID, accountID)
		return err
	}, run)
}
