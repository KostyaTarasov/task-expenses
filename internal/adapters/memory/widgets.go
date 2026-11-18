package memory

import (
	"context"
	"slices"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (r *Repository) GlobalWidgetMode(_ context.Context) (domain.WidgetMode, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.globalWidgetMode == "" {
		return domain.WidgetModeOff, nil
	}
	return r.globalWidgetMode, nil
}

func (r *Repository) SetGlobalWidgetMode(_ context.Context, mode domain.WidgetMode) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.globalWidgetMode = mode
	return nil
}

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
	settings.WidgetIncoming = 0
	settings.WidgetIncomingID = 0
	r.widgets[userID] = settings
	return nil
}

func (r *Repository) RecordWidgetSent(_ context.Context, userID int64, messageID int, sentAt time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	settings := r.widgetSettings(userID)
	if !settings.AwaitingWidgetSeen && !settings.UnseenFallback && messageID > max(settings.WidgetSentID, settings.WidgetSeenID) {
		settings.AwaitingWidgetSeen = true
		settings.WidgetSentID, settings.WidgetSentAt = messageID, sentAt
		settings.WidgetIncomingID, settings.WidgetIncoming = 0, 0
		r.widgets[userID] = settings
	}
	return nil
}

func (r *Repository) ConfirmWidgetSeen(_ context.Context, userID int64, messageID int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	settings := r.widgetSettings(userID)
	settings.WidgetSeenID = max(settings.WidgetSeenID, messageID)
	if messageID >= settings.WidgetSentID {
		settings.AwaitingWidgetSeen = false
		settings.UnseenFallback = false
		settings.WidgetIncomingID, settings.WidgetIncoming = 0, 0
	}
	r.widgets[userID] = settings
	return nil
}

func (r *Repository) RecordWidgetIncoming(_ context.Context, userID int64, messageID int, sentBefore time.Time) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	settings := r.widgetSettings(userID)
	if settings.Mode != domain.WidgetModeAuto || !settings.AwaitingWidgetSeen || messageID <= max(settings.WidgetSentID, settings.WidgetIncomingID) {
		return false, nil
	}
	settings.WidgetIncoming = min(settings.WidgetIncoming+1, 2)
	settings.WidgetIncomingID = messageID
	if settings.WidgetIncoming >= 2 && !settings.WidgetSentAt.After(sentBefore) {
		settings.AwaitingWidgetSeen = false
		settings.UnseenFallback = true
	}
	r.widgets[userID] = settings
	return settings.UnseenFallback, nil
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

func (r *Repository) RecordWidgetEvent(_ context.Context, event domain.WidgetEvent, _ time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.widgetEvents == nil {
		r.widgetEvents = make(map[domain.WidgetEvent]int)
	}
	r.widgetEvents[event]++
	return nil
}

func (r *Repository) WidgetEventCount(event domain.WidgetEvent) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.widgetEvents[event]
}

func (r *Repository) NotificationsEnabled(_ context.Context, userID int64) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.digestEnabled[userID], nil
}

func (r *Repository) NotificationZone(_ context.Context, userID int64) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.entryReminderZones[userID], nil
}

func (r *Repository) RememberNotificationZone(_ context.Context, userID int64, zone string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.entryReminderZones == nil {
		r.entryReminderZones = make(map[int64]string)
	}
	if r.entryReminderZones[userID] == "" {
		r.entryReminderZones[userID] = zone
	}
	return nil
}

func (r *Repository) SetNotificationZone(_ context.Context, userID int64, zone string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.digestEnabled == nil {
		r.digestEnabled = make(map[int64]bool)
	}
	if r.entryReminderZones == nil {
		r.entryReminderZones = make(map[int64]string)
	}
	r.digestEnabled[userID] = zone != ""
	if zone != "" {
		r.entryReminderZones[userID] = zone
	}
	return nil
}

func (r *Repository) EntryReminderRecipients(_ context.Context) ([]domain.EntryReminderRecipient, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var recipients []domain.EntryReminderRecipient
	for id := range r.names {
		if r.digestEnabled[id] {
			if zone := r.entryReminderZones[id]; zone != "" {
				recipients = append(recipients, domain.EntryReminderRecipient{UserID: id, Zone: zone, SentOn: r.entryReminderSentOn[id]})
			}
		}
	}
	return recipients, nil
}

func (r *Repository) ClaimEntryReminder(_ context.Context, userID int64, zone string, day, from, to time.Time) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.digestEnabled[userID] || r.entryReminderZones[userID] != zone || !r.entryReminderSentOn[userID].Before(day) {
		return false, nil
	}
	recorded := func(date, created time.Time) bool {
		return date.Format(time.DateOnly) == day.Format(time.DateOnly) || !created.Before(from) && created.Before(to)
	}
	for _, e := range r.expenses {
		if e.UserID == userID && recorded(e.SpentAt.Time, e.CreatedAt) {
			return false, nil
		}
	}
	for _, i := range r.incomes {
		if i.UserID == userID && recorded(i.ReceivedAt.Time, i.CreatedAt) {
			return false, nil
		}
	}
	if r.entryReminderSentOn == nil {
		r.entryReminderSentOn = make(map[int64]time.Time)
	}
	r.entryReminderSentOn[userID] = day
	return true, nil
}

func (r *Repository) ReleaseEntryReminder(_ context.Context, userID int64, day, previousDay time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.entryReminderSentOn[userID].Equal(day) {
		r.entryReminderSentOn[userID] = previousDay
	}
	return nil
}

func (r *Repository) WeeklyDigestRecipients(_ context.Context, day time.Time) ([]int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var ids []int64
	for id := range r.names {
		if !r.digestEnabled[id] {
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
