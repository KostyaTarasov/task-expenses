package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5"
)

func (p *Store) SaveToken(ctx context.Context, hash string, userID int64, kind string, expires time.Time) error {
	if _, err := p.db(ctx).Exec(ctx, `DELETE FROM auth_tokens WHERE expires_at < now()`); err != nil {
		return err
	}
	_, err := p.db(ctx).Exec(ctx, `INSERT INTO auth_tokens (token_hash, user_id, kind, expires_at) VALUES ($1,$2,$3,$4)`, hash, userID, kind, expires)
	return err
}

func (p *Store) ConsumeToken(ctx context.Context, hash, kind string) (int64, error) {
	var userID int64
	err := p.db(ctx).QueryRow(ctx, `DELETE FROM auth_tokens WHERE token_hash=$1 AND kind=$2 AND expires_at > now() RETURNING user_id`, hash, kind).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, domain.ErrUnauthorized
	}
	return userID, err
}

func (p *Store) TokenUser(ctx context.Context, hash, kind string) (int64, time.Time, error) {
	var userID int64
	var expires time.Time
	err := p.db(ctx).QueryRow(ctx, `SELECT user_id, expires_at FROM auth_tokens WHERE token_hash=$1 AND kind=$2 AND expires_at > now()`, hash, kind).Scan(&userID, &expires)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, time.Time{}, domain.ErrUnauthorized
	}
	return userID, expires, err
}

func (p *Store) ExtendToken(ctx context.Context, hash string, expires time.Time) error {
	_, err := p.db(ctx).Exec(ctx, `UPDATE auth_tokens SET expires_at=$2 WHERE token_hash=$1 AND kind='session'`, hash, expires)
	return err
}

func (p *Store) DeleteToken(ctx context.Context, hash string) error {
	_, err := p.db(ctx).Exec(ctx, `DELETE FROM auth_tokens WHERE token_hash=$1`, hash)
	return err
}
