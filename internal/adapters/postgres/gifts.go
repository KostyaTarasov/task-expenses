package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5"
)

func (p *Store) CreateGift(ctx context.Context, ownerID int64, messageID int, gift domain.GiftCollection) error {
	tag, err := p.db(ctx).Exec(ctx, `
		INSERT INTO gift_collections (token, owner_id, message_id, title, currency)
		VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING`, gift.Token, ownerID, messageID, gift.Title, gift.Currency)
	if err != nil {
		return fmt.Errorf("записать сбор: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrGiftActive
	}
	return nil
}

func (p *Store) GiftForOwner(ctx context.Context, ownerID int64, token string) (domain.GiftOwner, error) {
	rows, err := p.db(ctx).Query(ctx, `
		WITH ranked AS (
			SELECT c.*, row_number() OVER (PARTITION BY c.received ORDER BY
			       CASE WHEN c.received THEN -c.id ELSE c.id END) AS position,
			       COALESCE(sum(c.amount) FILTER (WHERE c.received) OVER (), 0)::bigint AS total
			FROM gift_contributions c
			WHERE c.collection_token = (
				SELECT token FROM gift_collections WHERE owner_id = $1 AND (token = $2 OR ($2 = '' AND NOT closed))
			) AND NOT c.cancelled
		)
		SELECT g.token, g.title, g.currency, g.closed,
		       COALESCE(c.total, 0),
		       COALESCE(c.id, 0), COALESCE(u.name, ''), COALESCE(c.amount, 0), COALESCE(c.received, false)
		FROM gift_collections g
		LEFT JOIN ranked c ON c.collection_token = g.token AND c.position <= 10
		LEFT JOIN users u ON u.telegram_id = c.participant_id
		WHERE g.owner_id = $1 AND (g.token = $2 OR ($2 = '' AND NOT g.closed))
		ORDER BY c.received, c.position`, ownerID, token)
	if err != nil {
		return domain.GiftOwner{}, fmt.Errorf("прочитать сбор организатора: %w", err)
	}
	defer rows.Close()
	var view domain.GiftOwner
	for rows.Next() {
		var contribution domain.GiftContribution
		if err := rows.Scan(&view.Token, &view.Title, &view.Currency, &view.Closed, &view.Total,
			&contribution.ID, &contribution.Name, &contribution.Amount, &contribution.Received); err != nil {
			return domain.GiftOwner{}, fmt.Errorf("прочитать взнос: %w", err)
		}
		if contribution.ID == 0 {
			continue
		}
		if contribution.Received {
			view.Confirmed = append(view.Confirmed, contribution)
		} else {
			view.Pending = append(view.Pending, contribution)
		}
	}
	if err := rows.Err(); err != nil {
		return domain.GiftOwner{}, fmt.Errorf("прочитать список взносов: %w", err)
	}
	if view.Token == "" {
		return domain.GiftOwner{}, domain.ErrGiftNotFound
	}
	return view, nil
}

func (p *Store) GiftForGuest(ctx context.Context, userID int64, token string) (domain.GiftGuest, error) {
	var view domain.GiftGuest
	err := p.db(ctx).QueryRow(ctx, `
		SELECT g.token, g.title, g.currency, g.closed, g.owner_id = $1, u.name,
		       COALESCE(c.id, 0), COALESCE(c.amount, 0), COALESCE(c.received, false)
		FROM gift_collections g
		JOIN users u ON u.telegram_id = g.owner_id
		LEFT JOIN gift_contributions c ON c.collection_token = g.token AND c.participant_id = $1 AND NOT c.cancelled
		WHERE g.token = $2`, userID, token).Scan(&view.Token, &view.Title, &view.Currency, &view.Closed, &view.OwnCollection, &view.OrganizerName,
		&view.Contribution.ID, &view.Contribution.Amount, &view.Contribution.Received)
	if errors.Is(err, pgx.ErrNoRows) {
		return view, domain.ErrGiftNotFound
	}
	if err != nil {
		return view, fmt.Errorf("прочитать приглашение и свой взнос: %w", err)
	}
	return view, nil
}

func (p *Store) ClaimGiftContribution(ctx context.Context, userID int64, token string, messageID int, amount domain.Money) (domain.GiftNotice, error) {
	var notice domain.GiftNotice
	err := p.db(ctx).QueryRow(ctx, `
		WITH open_gift AS (
			SELECT token, owner_id, title, currency FROM gift_collections
			WHERE token=$2 AND owner_id<>$1 AND NOT closed FOR UPDATE
		), inserted AS (
			INSERT INTO gift_contributions (collection_token, participant_id, message_id, amount)
			SELECT token, $1, $3, $4 FROM open_gift ON CONFLICT DO NOTHING
			RETURNING collection_token, amount
		)
		SELECT g.owner_id, g.title, g.currency, i.amount
		FROM inserted i JOIN open_gift g ON g.token = i.collection_token`, userID, token, messageID, amount).
		Scan(&notice.UserID, &notice.Title, &notice.Currency, &notice.Amount)
	if errors.Is(err, pgx.ErrNoRows) {
		return notice, nil
	}
	if err != nil {
		return notice, fmt.Errorf("добавить взнос: %w", err)
	}
	return notice, nil
}

func (p *Store) CancelGiftContribution(ctx context.Context, userID int64, token string, contributionID int64) error {
	_, err := p.db(ctx).Exec(ctx, `
		UPDATE gift_contributions SET cancelled = true
		WHERE participant_id = $1 AND collection_token = $2 AND id = $3 AND NOT received AND NOT cancelled`, userID, token, contributionID)
	if err != nil {
		return fmt.Errorf("отменить отметку о переводе: %w", err)
	}
	return nil
}

func (p *Store) ConfirmGiftContribution(ctx context.Context, ownerID int64, token string, contributionID int64) (domain.GiftNotice, error) {
	var notice domain.GiftNotice
	err := p.db(ctx).QueryRow(ctx, `
		UPDATE gift_contributions c SET received = true
		FROM gift_collections g
		WHERE g.owner_id = $1 AND g.token = $2 AND c.collection_token = g.token
		  AND c.id = $3 AND NOT c.received AND NOT c.cancelled
		RETURNING c.participant_id, g.title, g.currency, c.amount`, ownerID, token, contributionID).
		Scan(&notice.UserID, &notice.Title, &notice.Currency, &notice.Amount)
	if errors.Is(err, pgx.ErrNoRows) {
		return notice, nil
	}
	if err != nil {
		return notice, fmt.Errorf("отметить взнос полученным: %w", err)
	}
	return notice, nil
}

func (p *Store) CloseGift(ctx context.Context, ownerID int64, token string) error {
	tag, err := p.db(ctx).Exec(ctx, `UPDATE gift_collections SET closed = true WHERE owner_id = $1 AND token = $2`, ownerID, token)
	if err != nil {
		return fmt.Errorf("сохранить закрытие сбора: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrGiftNotFound
	}
	return nil
}
