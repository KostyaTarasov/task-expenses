package memory

import (
	"context"
	"slices"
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
	settings.UnseenFallback = false
	r.widgets[userID] = settings
	return nil
}

func (r *Repository) SetWidgetMode(_ context.Context, userID int64, mode domain.WidgetMode) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	settings := r.widgetSettings(userID)
	settings.Mode = mode
	settings.UnseenFallback = false
	settings.AwaitingWidgetSeen = false
	r.widgets[userID] = settings
	return nil
}

func (r *Repository) RecordWidgetSent(_ context.Context, userID int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	settings := r.widgetSettings(userID)
	settings.AwaitingWidgetSeen = true
	r.widgets[userID] = settings
	return nil
}

func (r *Repository) ConfirmWidgetSeen(_ context.Context, userID int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	settings := r.widgetSettings(userID)
	settings.AwaitingWidgetSeen = false
	settings.UnseenFallback = false
	r.widgets[userID] = settings
	return nil
}

func (r *Repository) DisableUnseenWidgets(_ context.Context, userID int64) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	settings := r.widgetSettings(userID)
	if settings.Mode != domain.WidgetModeAuto || !settings.AwaitingWidgetSeen {
		return false, nil
	}
	settings.AwaitingWidgetSeen = false
	settings.UnseenFallback = true
	r.widgets[userID] = settings
	return true, nil
}

func (r *Repository) SaveDashboardMessage(_ context.Context, userID int64, messageID int, isWidget bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	settings := r.widgetSettings(userID)
	settings.DashboardMessageID = messageID
	settings.DashboardIsWidget = isWidget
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

func (r *Repository) WeeklyDigestEnabled(_ context.Context, userID int64) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return !r.digestDisabled[userID], nil
}

func (r *Repository) SetWeeklyDigestEnabled(_ context.Context, userID int64, enabled bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.digestDisabled == nil {
		r.digestDisabled = make(map[int64]bool)
	}
	r.digestDisabled[userID] = !enabled
	return nil
}

func (r *Repository) WeeklyDigestRecipients(_ context.Context, day time.Time) ([]int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var ids []int64
	for id := range r.names {
		if r.digestDisabled[id] {
			continue
		}
		if sent, ok := r.digestSentOn[id]; ok && !sent.Before(day) {
			continue
		}
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids, nil
}

func (r *Repository) MarkWeeklyDigestSent(_ context.Context, userID int64, day time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.digestSentOn == nil {
		r.digestSentOn = make(map[int64]time.Time)
	}
	r.digestSentOn[userID] = day
	return nil
}

func (r *Repository) RecordAIUsage(_ context.Context, event domain.AIUsageEvent) error {
	if event.UserID <= 0 || event.Kind == "" {
		return domain.ErrValidation
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if event.At.IsZero() {
		event.At = time.Now().UTC()
	}
	r.aiUsage = append(r.aiUsage, event)
	return nil
}

func (r *Repository) AIUsageEvents() []domain.AIUsageEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]domain.AIUsageEvent(nil), r.aiUsage...)
}
