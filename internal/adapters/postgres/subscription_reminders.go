package postgres

import (
	"context"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5"
)

const subscriptionReminderColumns = `id, user_id, version, name, due_on, zone, notify_at, notify_until,
		last_attempt_on IS NOT DISTINCT FROM due_on`

func scanSubscriptionReminder(row pgx.Row) (domain.SubscriptionReminder, error) {
	var r domain.SubscriptionReminder
	err := row.Scan(&r.ID, &r.UserID, &r.Version, &r.Name, &r.DueOn, &r.Zone, &r.NotifyAt, &r.NotifyUntil, &r.Sent)
	return r, err
}

func (p *Store) SaveSubscriptionReminder(ctx context.Context, nameKey string, r domain.SubscriptionReminder) (domain.SubscriptionReminder, error) {
	return scanSubscriptionReminder(p.db(ctx).QueryRow(ctx, `
		INSERT INTO subscription_reminders (user_id, name, name_key, due_on, zone, notify_at, notify_until)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (user_id, name_key) DO UPDATE SET
			name=EXCLUDED.name, due_on=EXCLUDED.due_on, zone=EXCLUDED.zone,
			notify_at=EXCLUDED.notify_at, notify_until=EXCLUDED.notify_until,
			lease_until=CASE WHEN subscription_reminders.due_on=EXCLUDED.due_on THEN subscription_reminders.lease_until END,
			version=subscription_reminders.version +
				((subscription_reminders.name, subscription_reminders.due_on, subscription_reminders.zone)
				 IS DISTINCT FROM (EXCLUDED.name, EXCLUDED.due_on, EXCLUDED.zone))::int
		RETURNING `+subscriptionReminderColumns, r.UserID, r.Name, nameKey, r.DueOn, r.Zone, r.NotifyAt, r.NotifyUntil))
}

func (p *Store) ListSubscriptionReminders(ctx context.Context, userID int64) ([]domain.SubscriptionReminder, error) {
	rows, err := p.db(ctx).Query(ctx, `SELECT `+subscriptionReminderColumns+`
		FROM subscription_reminders WHERE user_id=$1 ORDER BY due_on, id`, userID)
	if err != nil {
		return nil, err
	}
	return collectSubscriptionReminders(rows)
}

func (p *Store) DeleteSubscriptionReminder(ctx context.Context, userID, id, version int64) (bool, error) {
	tag, err := p.db(ctx).Exec(ctx, `DELETE FROM subscription_reminders WHERE user_id=$1 AND id=$2 AND version=$3`, userID, id, version)
	return tag.RowsAffected() == 1, err
}

func (p *Store) DueSubscriptionReminders(ctx context.Context, now time.Time) ([]domain.SubscriptionReminder, error) {
	rows, err := p.db(ctx).Query(ctx, `SELECT `+subscriptionReminderColumns+` FROM subscription_reminders
		WHERE EXISTS (SELECT FROM users WHERE telegram_id=subscription_reminders.user_id AND weekly_digest_enabled)
		AND last_attempt_on IS DISTINCT FROM due_on AND notify_at<=$1 AND notify_until>$1
		AND (lease_until IS NULL OR lease_until<=$1) ORDER BY notify_at, id`, now)
	if err != nil {
		return nil, err
	}
	return collectSubscriptionReminders(rows)
}

func collectSubscriptionReminders(rows pgx.Rows) ([]domain.SubscriptionReminder, error) {
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.SubscriptionReminder, error) {
		return scanSubscriptionReminder(row)
	})
}

func (p *Store) FinishSubscriptionReminder(ctx context.Context, userID, id int64, leaseUntil time.Time, done bool) error {
	_, err := p.db(ctx).Exec(ctx, `UPDATE subscription_reminders SET lease_until=NULL,
		last_attempt_on=CASE WHEN $4 THEN due_on ELSE last_attempt_on END
		WHERE user_id=$1 AND id=$2 AND lease_until=$3`, userID, id, leaseUntil, done)
	return err
}

func (p *Store) ClaimSubscriptionReminder(ctx context.Context, userID, id, version int64, now, leaseUntil time.Time) (bool, error) {
	tag, err := p.db(ctx).Exec(ctx, `UPDATE subscription_reminders SET lease_until=$5
		WHERE user_id=$1 AND id=$2 AND version=$3 AND last_attempt_on IS DISTINCT FROM due_on
		AND EXISTS (SELECT FROM users WHERE telegram_id=$1 AND weekly_digest_enabled)
		AND notify_at<=$4 AND notify_until>$4 AND (lease_until IS NULL OR lease_until<=$4)`, userID, id, version, now, leaseUntil)
	return tag.RowsAffected() == 1, err
}
