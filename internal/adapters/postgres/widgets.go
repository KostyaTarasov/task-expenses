package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5"
)

func (p *Store) GlobalWidgetMode(ctx context.Context) (domain.WidgetMode, error) {
	var mode string
	err := p.db(ctx).QueryRow(ctx, `SELECT global_mode FROM bot_widget_settings WHERE id=TRUE`).Scan(&mode)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.WidgetModeOff, nil
	}
	if err != nil {
		return "", err
	}
	return domain.WidgetMode(mode), nil
}

func (p *Store) SetGlobalWidgetMode(ctx context.Context, mode domain.WidgetMode) error {
	_, err := p.db(ctx).Exec(ctx, `INSERT INTO bot_widget_settings (id, global_mode) VALUES (TRUE, $1)
		ON CONFLICT (id) DO UPDATE SET global_mode=$1`, string(mode))
	return err
}

func (p *Store) WidgetSettings(ctx context.Context, userID int64) (domain.WidgetSettings, error) {
	var mode string
	var seen *time.Time
	var dashboardID int64
	settings := domain.WidgetSettings{Mode: domain.WidgetModeAuto}
	err := p.db(ctx).QueryRow(ctx, `SELECT widget_mode, telegram_version, telegram_platform, telegram_seen_at, widget_awaiting_seen, widget_unseen, dashboard_message_id, dashboard_is_widget FROM users WHERE telegram_id=$1`, userID).
		Scan(&mode, &settings.TelegramVersion, &settings.TelegramPlatform, &seen, &settings.AwaitingWidgetSeen, &settings.UnseenFallback, &dashboardID, &settings.DashboardIsWidget)
	if errors.Is(err, pgx.ErrNoRows) {
		return settings, nil
	}
	if err != nil {
		return domain.WidgetSettings{}, err
	}
	settings.Mode = domain.WidgetMode(mode)
	settings.DashboardMessageID = int(dashboardID)
	if seen != nil {
		settings.SeenAt = *seen
	}
	return settings, nil
}

func (p *Store) SaveTelegramClient(ctx context.Context, userID int64, version, platform string, at time.Time) error {
	_, err := p.db(ctx).Exec(ctx, `UPDATE users SET telegram_version=$2, telegram_platform=$3, telegram_seen_at=$4, widget_unseen=FALSE WHERE telegram_id=$1`, userID, version, platform, at)
	return err
}

func (p *Store) SetWidgetMode(ctx context.Context, userID int64, mode domain.WidgetMode) error {
	tag, err := p.db(ctx).Exec(ctx, `UPDATE users SET widget_mode=$2, widget_unseen=FALSE, widget_awaiting_seen=FALSE, widget_incoming_id=0, widget_incoming=0 WHERE telegram_id=$1`, userID, string(mode))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("%w: пользователь не найден", domain.ErrValidation)
	}
	return nil
}

func (p *Store) RecordWidgetSent(ctx context.Context, userID int64, messageID int, sentAt time.Time) error {
	_, err := p.db(ctx).Exec(ctx, `UPDATE users SET widget_awaiting_seen=TRUE, widget_sent_id=$2, widget_sent_at=$3, widget_incoming_id=0, widget_incoming=0
		WHERE telegram_id=$1 AND NOT widget_awaiting_seen AND NOT widget_unseen AND $2 > GREATEST(widget_sent_id, widget_seen_id)`, userID, messageID, sentAt)
	return err
}

func (p *Store) ConfirmWidgetSeen(ctx context.Context, userID int64, messageID int) error {
	_, err := p.db(ctx).Exec(ctx, `UPDATE users SET widget_seen_id=$2,
		widget_awaiting_seen=widget_awaiting_seen AND $2 < widget_sent_id,
		widget_unseen=widget_unseen AND $2 < widget_sent_id,
		widget_incoming_id=CASE WHEN $2 >= widget_sent_id THEN 0 ELSE widget_incoming_id END,
		widget_incoming=CASE WHEN $2 >= widget_sent_id THEN 0 ELSE widget_incoming END
		WHERE telegram_id=$1 AND $2 > widget_seen_id`, userID, messageID)
	return err
}

func (p *Store) RecordWidgetIncoming(ctx context.Context, userID int64, messageID int, sentBefore time.Time) (bool, error) {
	var disabled bool
	err := p.db(ctx).QueryRow(ctx, `UPDATE users SET
		widget_incoming_id=$2, widget_incoming=LEAST(widget_incoming+1, 2),
		widget_awaiting_seen=NOT (widget_incoming >= 1 AND widget_sent_at <= $3),
		widget_unseen=(widget_incoming >= 1 AND widget_sent_at <= $3)
		WHERE telegram_id=$1 AND widget_mode='auto' AND widget_awaiting_seen AND widget_sent_at IS NOT NULL
			AND $2 > GREATEST(widget_sent_id, widget_incoming_id)
		RETURNING widget_unseen`, userID, messageID, sentBefore).Scan(&disabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("отключить виджеты без подтверждения: %w", err)
	}
	return disabled, nil
}

func (p *Store) SaveDashboardMessage(ctx context.Context, userID int64, messageID int, isWidget bool) error {
	_, err := p.db(ctx).Exec(ctx, `UPDATE users SET dashboard_message_id=$2, dashboard_is_widget=$3 WHERE telegram_id=$1`, userID, int64(messageID), isWidget)
	return err
}

func (p *Store) RecordWidgetEvent(ctx context.Context, event domain.WidgetEvent, at time.Time) error {
	if _, err := p.db(ctx).Exec(ctx, `INSERT INTO widget_daily_counts (day, kind, count) VALUES ($1, $2, 1)
		ON CONFLICT (day, kind) DO UPDATE SET count=widget_daily_counts.count+1`, at.Format(time.DateOnly), string(event)); err != nil {
		return fmt.Errorf("записать событие виджета: %w", err)
	}
	return nil
}
