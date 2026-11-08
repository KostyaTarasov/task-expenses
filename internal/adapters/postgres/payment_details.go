package postgres

import (
	"context"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (p *Store) PaymentDetails(ctx context.Context, userIDs []int64) (map[int64][]domain.PaymentDetails, error) {
	rows, err := p.db(ctx).Query(ctx, `SELECT id, user_id, bank, number FROM payment_details
		WHERE user_id = ANY($1) ORDER BY id`, userIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	details := map[int64][]domain.PaymentDetails{}
	for rows.Next() {
		var userID int64
		var found domain.PaymentDetails
		if err := rows.Scan(&found.ID, &userID, &found.Bank, &found.Number); err != nil {
			return nil, err
		}
		details[userID] = append(details[userID], found)
	}
	return details, rows.Err()
}

func (p *Store) AddPaymentDetails(ctx context.Context, userID int64, details []domain.PaymentDetails) error {
	return p.Atomic(ctx, func(ctx context.Context) error {
		for _, d := range details {
			if _, err := p.db(ctx).Exec(ctx, `INSERT INTO payment_details (user_id, bank, number) VALUES ($1, $2, $3)
				ON CONFLICT (user_id, number) DO UPDATE SET bank = EXCLUDED.bank`, userID, d.Bank, d.Number); err != nil {
				return err
			}
		}
		_, err := p.db(ctx).Exec(ctx, `UPDATE users SET payment_prompted = true WHERE telegram_id = $1`, userID)
		return err
	})
}

func (p *Store) DeletePaymentDetails(ctx context.Context, userID, id int64) error {
	_, err := p.db(ctx).Exec(ctx, `DELETE FROM payment_details WHERE id = $1 AND user_id = $2`, id, userID)
	return err
}

func (p *Store) MarkPaymentPrompted(ctx context.Context, userID int64) (bool, error) {
	tag, err := p.db(ctx).Exec(ctx, `UPDATE users SET payment_prompted = true
		WHERE telegram_id = $1 AND NOT payment_prompted
		AND NOT EXISTS (SELECT 1 FROM payment_details WHERE user_id = $1)`, userID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}
