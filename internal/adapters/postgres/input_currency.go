package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5"
)

func (p *Store) InputCurrency(ctx context.Context, userID int64) (string, error) {
	var code string
	err := p.db(ctx).QueryRow(ctx, `SELECT input_currency FROM users WHERE telegram_id=$1`, userID).Scan(&code)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return code, err
}

func (p *Store) SetInputCurrency(ctx context.Context, userID int64, code string) error {
	tag, err := p.db(ctx).Exec(ctx, `UPDATE users SET input_currency=$2 WHERE telegram_id=$1`, userID, code)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("%w: пользователь не найден", domain.ErrValidation)
	}
	return nil
}
