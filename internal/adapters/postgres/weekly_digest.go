package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5"
)

func (p *Store) NotificationsEnabled(ctx context.Context, userID int64) (bool, error) {
	var enabled bool
	err := p.db(ctx).QueryRow(ctx, `SELECT weekly_digest_enabled FROM users WHERE telegram_id=$1`, userID).Scan(&enabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return enabled, nil
}

func (p *Store) NotificationZone(ctx context.Context, userID int64) (string, error) {
	var zone string
	err := p.db(ctx).QueryRow(ctx, `SELECT COALESCE(entry_reminder_zone, '') FROM users WHERE telegram_id=$1`, userID).Scan(&zone)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return zone, nil
}

func (p *Store) RememberNotificationZone(ctx context.Context, userID int64, zone string) error {
	_, err := p.db(ctx).Exec(ctx, `UPDATE users SET entry_reminder_zone=$2 WHERE telegram_id=$1 AND (entry_reminder_zone IS NULL OR entry_reminder_zone='')`, userID, zone)
	return err
}

func (p *Store) SetNotificationZone(ctx context.Context, userID int64, zone string) error {
	tag, err := p.db(ctx).Exec(ctx, `UPDATE users SET weekly_digest_enabled=($2 <> ''), entry_reminder_zone=CASE WHEN $2 <> '' THEN $2 ELSE entry_reminder_zone END WHERE telegram_id=$1`, userID, zone)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("%w: пользователь не найден", domain.ErrValidation)
	}
	return nil
}

func (p *Store) EntryReminderRecipients(ctx context.Context) ([]domain.EntryReminderRecipient, error) {
	rows, err := p.db(ctx).Query(ctx, `SELECT telegram_id, entry_reminder_zone, COALESCE(entry_reminder_sent_on, DATE '0001-01-01')
		FROM users WHERE weekly_digest_enabled AND entry_reminder_zone IS NOT NULL ORDER BY telegram_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var recipients []domain.EntryReminderRecipient
	for rows.Next() {
		var r domain.EntryReminderRecipient
		if err := rows.Scan(&r.UserID, &r.Zone, &r.SentOn); err != nil {
			return nil, err
		}
		recipients = append(recipients, r)
	}
	return recipients, rows.Err()
}

func (p *Store) ClaimEntryReminder(ctx context.Context, userID int64, zone string, day, from, to time.Time) (bool, error) {
	tag, err := p.db(ctx).Exec(ctx, `UPDATE users SET entry_reminder_sent_on=$2
		WHERE telegram_id=$1 AND weekly_digest_enabled AND entry_reminder_zone=$3
		AND (entry_reminder_sent_on IS NULL OR entry_reminder_sent_on < $2)
		AND NOT EXISTS (SELECT 1 FROM expenses WHERE user_id=$1 AND (spent_at=$2 OR created_at >= $4 AND created_at < $5))
		AND NOT EXISTS (SELECT 1 FROM incomes WHERE user_id=$1 AND (received_at=$2 OR created_at >= $4 AND created_at < $5))
		AND NOT EXISTS (SELECT 1 FROM transfers WHERE user_id=$1 AND (made_at=$2 OR created_at >= $4 AND created_at < $5))
	`, userID, day, zone, from, to)
	return tag.RowsAffected() == 1, err
}

func (p *Store) ReleaseEntryReminder(ctx context.Context, userID int64, day, previousDay time.Time) error {
	_, err := p.db(ctx).Exec(ctx, `UPDATE users SET entry_reminder_sent_on=NULLIF($3::date, DATE '0001-01-01')
		WHERE telegram_id=$1 AND entry_reminder_sent_on=$2`, userID, day, previousDay)
	return err
}

func (p *Store) WeeklyDigestRecipients(ctx context.Context, day time.Time) ([]int64, error) {
	rows, err := p.db(ctx).Query(ctx, `SELECT telegram_id FROM users WHERE weekly_digest_enabled=TRUE AND (weekly_digest_sent_on IS NULL OR weekly_digest_sent_on < $1) ORDER BY telegram_id`, day)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (p *Store) MarkWeeklyDigestSent(ctx context.Context, userID int64, day time.Time) error {
	_, err := p.db(ctx).Exec(ctx, `UPDATE users SET weekly_digest_sent_on=$2 WHERE telegram_id=$1`, userID, day)
	return err
}
