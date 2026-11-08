package postgres

import (
	"context"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (p *Store) PaymentDetails(ctx context.Context, userIDs []int64) (map[int64]domain.PaymentDetails, error) {
	rows, err := p.db(ctx).Query(ctx, `SELECT telegram_id, payment_bank, payment_number FROM users
		WHERE telegram_id = ANY($1) AND payment_number <> ''`, userIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	details := map[int64]domain.PaymentDetails{}
	for rows.Next() {
		var id int64
		var found domain.PaymentDetails
		if err := rows.Scan(&id, &found.Bank, &found.Number); err != nil {
			return nil, err
		}
		details[id] = found
	}
	return details, rows.Err()
}

func (p *Store) SetPaymentDetails(ctx context.Context, userID int64, details domain.PaymentDetails) error {
	_, err := p.db(ctx).Exec(ctx, `INSERT INTO users (telegram_id, payment_bank, payment_number, payment_prompted) VALUES ($1, $2, $3, true)
		ON CONFLICT (telegram_id) DO UPDATE SET payment_bank = EXCLUDED.payment_bank, payment_number = EXCLUDED.payment_number, payment_prompted = true`,
		userID, details.Bank, details.Number)
	return err
}

func (p *Store) MarkPaymentPrompted(ctx context.Context, userID int64) (bool, error) {
	tag, err := p.db(ctx).Exec(ctx, `UPDATE users SET payment_prompted = true
		WHERE telegram_id = $1 AND NOT payment_prompted AND payment_number = ''`, userID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}
