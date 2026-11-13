package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/jackc/pgx/v5"
)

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
	tag, err := p.db(ctx).Exec(ctx, `UPDATE users SET widget_mode=$2, widget_unseen=FALSE, widget_awaiting_seen=FALSE WHERE telegram_id=$1`, userID, string(mode))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("%w: пользователь не найден", domain.ErrValidation)
	}
	return nil
}

func (p *Store) RecordWidgetSent(ctx context.Context, userID int64) error {
	_, err := p.db(ctx).Exec(ctx, `UPDATE users SET widget_awaiting_seen=TRUE WHERE telegram_id=$1`, userID)
	return err
}

func (p *Store) ConfirmWidgetSeen(ctx context.Context, userID int64) error {
	_, err := p.db(ctx).Exec(ctx, `UPDATE users SET widget_awaiting_seen=FALSE, widget_unseen=FALSE WHERE telegram_id=$1`, userID)
	return err
}

func (p *Store) DisableUnseenWidgets(ctx context.Context, userID int64) (bool, error) {
	tag, err := p.db(ctx).Exec(ctx, `UPDATE users SET widget_awaiting_seen=FALSE, widget_unseen=TRUE WHERE telegram_id=$1 AND widget_mode='auto' AND widget_awaiting_seen`, userID)
	if err != nil {
		return false, fmt.Errorf("отключить виджеты без подтверждения: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

func (p *Store) SaveDashboardMessage(ctx context.Context, userID int64, messageID int, isWidget bool) error {
	_, err := p.db(ctx).Exec(ctx, `UPDATE users SET dashboard_message_id=$2, dashboard_is_widget=$3 WHERE telegram_id=$1`, userID, int64(messageID), isWidget)
	return err
}
