package storage

import (
	"context"
	"errors"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5"
)

func (p *Postgres) SaveToken(ctx context.Context, hash string, userID int64, kind string, expires time.Time) error {
	if _, err := p.pool.Exec(ctx, `DELETE FROM auth_tokens WHERE expires_at < now()`); err != nil {
		return err
	}
	_, err := p.pool.Exec(ctx, `INSERT INTO auth_tokens (token_hash, user_id, kind, expires_at) VALUES ($1,$2,$3,$4)`, hash, userID, kind, expires)
	return err
}

func (p *Postgres) ConsumeToken(ctx context.Context, hash, kind string) (int64, error) {
	var userID int64
	err := p.pool.QueryRow(ctx, `DELETE FROM auth_tokens WHERE token_hash=$1 AND kind=$2 AND expires_at > now() RETURNING user_id`, hash, kind).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, domain.ErrUnauthorized
	}
	return userID, err
}

func (p *Postgres) TokenUser(ctx context.Context, hash, kind string) (int64, error) {
	var userID int64
	err := p.pool.QueryRow(ctx, `SELECT user_id FROM auth_tokens WHERE token_hash=$1 AND kind=$2 AND expires_at > now()`, hash, kind).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, domain.ErrUnauthorized
	}
	return userID, err
}

func (p *Postgres) DeleteToken(ctx context.Context, hash string) error {
	_, err := p.pool.Exec(ctx, `DELETE FROM auth_tokens WHERE token_hash=$1`, hash)
	return err
}
