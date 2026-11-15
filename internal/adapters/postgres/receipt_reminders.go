package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5"
)

func (p *Store) RecordReceiptReminderInvitation(ctx context.Context, reminder domain.ReceiptReminder, at time.Time) error {
	_, err := p.db(ctx).Exec(ctx, `INSERT INTO receipt_reminder_claims (receipt_id, generation, user_id, invited_at)
		SELECT d.id, $2, $3, $4 FROM receipt_drafts d
		JOIN users u ON u.telegram_id = $3
		WHERE d.id = $1 AND d.user_id = $5 AND d.status = 'draft' AND d.collaboration->>'state' = 'collecting'
		AND COALESCE(NULLIF(d.collaboration->>'generation', '0'), d.collaboration->>'request_id')::bigint = $2
		AND d.collaboration @> jsonb_build_object('members', jsonb_build_array(jsonb_build_object('user_id', $3::bigint)))
		ON CONFLICT (receipt_id, generation, user_id) DO UPDATE
		SET invited_at = COALESCE(receipt_reminder_claims.invited_at, EXCLUDED.invited_at)`, reminder.ReceiptID, reminder.Generation, reminder.UserID, at, reminder.OwnerID)
	if err != nil {
		return fmt.Errorf("не удалось записать дату приглашения для напоминания: %w", err)
	}
	return nil
}

func (p *Store) ClaimReceiptReminder(ctx context.Context, now, invitedBefore, expiresBefore time.Time) (domain.ReceiptReminder, bool, error) {
	var reminder domain.ReceiptReminder
	err := p.db(ctx).QueryRow(ctx, `
		WITH candidate AS (
			SELECT d.id, d.user_id AS owner_id, u.telegram_id AS user_id, g.generation
			FROM receipt_drafts d
			CROSS JOIN LATERAL (SELECT COALESCE(NULLIF(d.collaboration->>'generation', '0'), d.collaboration->>'request_id')::bigint AS generation) g
			CROSS JOIN LATERAL jsonb_array_elements(d.collaboration->'members') AS member
			JOIN users u ON u.telegram_id = (member->>'user_id')::bigint
			LEFT JOIN receipt_reminder_claims claim ON claim.receipt_id = d.id AND claim.generation = g.generation AND claim.user_id = u.telegram_id
			WHERE d.status = 'draft' AND d.expires_at > $1 AND d.collaboration->>'state' = 'collecting'
			AND (
				(u.telegram_id = d.user_id AND d.expires_at <= $3)
				OR (u.telegram_id <> d.user_id AND member->>'submitted' = 'false'
					AND COALESCE(claim.invited_at, (
						SELECT e.occurred_at FROM receipt_analytics_events e
						WHERE e.receipt_id = d.id AND e.owner_id = d.user_id AND e.user_id = u.telegram_id
						AND e.kind = 'invite_sent'
						AND (d.collaboration->>'published_at' IS NULL OR e.occurred_at >= (d.collaboration->>'published_at')::timestamptz)
					)) <= $2)
			)
			AND u.weekly_digest_enabled AND NOT COALESCE(claim.attempted, FALSE)
			ORDER BY d.expires_at, d.id, u.telegram_id
			LIMIT 1 FOR UPDATE OF d SKIP LOCKED
		), claimed AS (
			INSERT INTO receipt_reminder_claims (receipt_id, generation, user_id, attempted)
			SELECT id, generation, user_id, TRUE FROM candidate
			ON CONFLICT (receipt_id, generation, user_id) DO UPDATE
			SET attempted = TRUE WHERE NOT receipt_reminder_claims.attempted
			RETURNING receipt_id, generation, user_id
		)
		SELECT c.receipt_id, x.owner_id, c.user_id, c.generation
		FROM claimed c JOIN candidate x ON x.id = c.receipt_id
	`, now, invitedBefore, expiresBefore).Scan(&reminder.ReceiptID, &reminder.OwnerID, &reminder.UserID, &reminder.Generation)
	if errors.Is(err, pgx.ErrNoRows) {
		return reminder, false, nil
	}
	if err != nil {
		return reminder, false, fmt.Errorf("не удалось получить напоминание о чеке: %w", err)
	}
	return reminder, true, nil
}
