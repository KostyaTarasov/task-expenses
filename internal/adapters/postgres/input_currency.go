package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5"
)

func (p *Store) InputCurrency(ctx context.Context, userID int64, lock bool) (domain.InputCurrency, error) {
	var setting domain.InputCurrency
	query := `SELECT u.input_currency, a.id, u.input_currency_pending
		FROM users u LEFT JOIN accounts a ON a.id=u.input_currency_account_id AND a.user_id=u.telegram_id AND NOT a.archived
		WHERE u.telegram_id=$1`
	if lock {
		query += " FOR UPDATE OF u"
	}
	err := p.db(ctx).QueryRow(ctx, query, userID).Scan(&setting.Code, &setting.AccountID, &setting.Pending)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.InputCurrency{}, nil
	}
	return setting, err
}

func (p *Store) SetInputCurrency(ctx context.Context, userID int64, setting domain.InputCurrency) error {
	tag, err := p.db(ctx).Exec(ctx, `UPDATE users SET input_currency=$2, input_currency_account_id=$3, input_currency_pending=FALSE WHERE telegram_id=$1`, userID, setting.Code, setting.AccountID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("%w: пользователь не найден", domain.ErrValidation)
	}
	return nil
}
