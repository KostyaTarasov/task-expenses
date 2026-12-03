package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5"
)

func (p *Store) Language(ctx context.Context, userID int64) (string, error) {
	var lang string
	err := p.db(ctx).QueryRow(ctx, `SELECT language FROM users WHERE telegram_id=$1`, userID).Scan(&lang)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return lang, err
}

func (p *Store) SetLanguage(ctx context.Context, userID int64, lang string) error {
	tag, err := p.db(ctx).Exec(ctx, `UPDATE users SET language=$2 WHERE telegram_id=$1`, userID, lang)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("%w: пользователь не найден", domain.ErrValidation)
	}
	return nil
}
