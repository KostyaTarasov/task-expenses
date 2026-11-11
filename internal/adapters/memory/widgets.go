package memory

import (
	"context"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (r *Repository) WidgetSettings(_ context.Context, userID int64) (domain.WidgetSettings, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.widgetSettings(userID), nil
}

func (r *Repository) SaveTelegramClient(_ context.Context, userID int64, version, platform string, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	settings := r.widgetSettings(userID)
	settings.TelegramVersion, settings.TelegramPlatform, settings.SeenAt = version, platform, at
	r.widgets[userID] = settings
	return nil
}

func (r *Repository) SetWidgetMode(_ context.Context, userID int64, mode domain.WidgetMode) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	settings := r.widgetSettings(userID)
	settings.Mode = mode
	r.widgets[userID] = settings
	return nil
}

func (r *Repository) widgetSettings(userID int64) domain.WidgetSettings {
	if r.widgets == nil {
		r.widgets = make(map[int64]domain.WidgetSettings)
	}
	settings, ok := r.widgets[userID]
	if !ok {
		settings.Mode = domain.WidgetModeAuto
	}
	return settings
}
