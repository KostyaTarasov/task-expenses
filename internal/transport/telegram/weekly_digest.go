package telegram

import (
	"cmp"
	"context"
	"fmt"
	"html"
	"slices"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const (
	digestShowCallback      = "digest:show"
	digestOnCallback        = "digest:on"
	digestOffCallback       = "digest:off"
	digestZoneCallback      = "digest:zone"
	digestZoneMoreCallback  = "digest:tz-more"
	digestBackCallback      = "digest:back"
	digestZoneSelectPrefix  = "digest:tz:"
	notificationOffCallback = "digest:off-notification"
)

var notificationPresetZones = []struct {
	zone   string
	cities string
}{
	{zone: "Europe/Moscow", cities: textZonePresetMoscow},
	{zone: "Asia/Tbilisi", cities: textZonePresetTbilisi},
	{zone: "Asia/Tashkent", cities: textZonePresetTashkent},
	{zone: "Asia/Novosibirsk", cities: textZonePresetNovosibirsk},
	{zone: "Europe/Kaliningrad", cities: textZonePresetKaliningrad},
	{zone: "Europe/Berlin", cities: textZonePresetBerlin},
}

func (n *Notifier) NotifyWeeklyDigest(ctx context.Context, digest domain.WeeklyDigest) error {
	if digest.UserID <= 0 || digest.ExpenseCount <= 0 || !digest.Spent.Valid() {
		return nil
	}
	text := formatWeeklyDigest(digest, true, false, time.Now())
	markup := weeklyDigestMarkup(true, false)
	if _, err := n.bot.SendMessage(ctx, &bot.SendMessageParams{
		ChatID:      digest.UserID,
		Text:        text,
		ParseMode:   models.ParseModeHTML,
		ReplyMarkup: markup,
	}); err != nil {
		return deliveryError(err)
	}
	return nil
}

func (n *Notifier) NotifyEntryReminder(ctx context.Context, userID int64) error {
	if _, err := n.bot.SendMessage(ctx, &bot.SendMessageParams{
		ChatID: userID, Text: textEntryReminder, ReplyMarkup: notificationOffMarkup(),
	}); err != nil {
		return deliveryError(err)
	}
	return nil
}

func formatWeeklyDigest(digest domain.WeeklyDigest, hasExpenses, includeStatus bool, now time.Time) string {
	statusLine := textDigestStatusOff
	if digest.Enabled {
		statusLine = textDigestStatusOn
		if digest.Zone != "" {
			statusLine += "\n" + fmt.Sprintf(textDigestZoneStatus, zoneLabel(digest.Zone, now))
		}
	}
	if !hasExpenses {
		return textDigestEmpty + "\n\n" + statusLine
	}
	lines := []string{
		fmt.Sprintf(textDigestTitle, digest.From.Format("02.01"), digest.To.Format("02.01")),
		"",
		fmt.Sprintf(textDigestSpent, rubles(digest.Spent), plural(digest.ExpenseCount, textExpenseForms)),
	}
	if digest.TopCategory.Valid() && digest.TopAmount.Valid() {
		lines = append(lines, fmt.Sprintf(textDigestTopCategory, html.EscapeString(string(digest.TopCategory)), rubles(digest.TopAmount)))
	}
	if digest.PrevWeekSpent.Valid() {
		lines = append(lines, fmt.Sprintf(textDigestPrevWeek, rubles(digest.PrevWeekSpent)))
	}
	if digest.SubscriptionsCount > 0 && digest.SubscriptionsSpent.Valid() {
		lines = append(lines, fmt.Sprintf(textDigestSubscriptionsMonth, rubles(digest.SubscriptionsSpent), plural(digest.SubscriptionsCount, textExpenseForms)))
	}
	if strings.TrimSpace(digest.ActionText) != "" {
		lines = append(lines, "", textDigestActionPrefix+html.EscapeString(digest.ActionText))
	}
	if includeStatus {
		lines = append(lines, "", statusLine)
	}
	return strings.Join(lines, "\n")
}

func weeklyDigestMarkup(enabled, withZoneChoice bool) models.InlineKeyboardMarkup {
	if !enabled {
		return models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{
			Text: buttonDigestOn, CallbackData: digestOnCallback,
		}}}}
	}
	rows := [][]models.InlineKeyboardButton{{{
		Text: buttonDigestOff, CallbackData: digestOffCallback,
	}}}
	if withZoneChoice {
		rows = append(rows, []models.InlineKeyboardButton{{
			Text: buttonDigestZone, CallbackData: digestZoneCallback,
		}})
	}
	return models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func notificationOffMarkup() models.InlineKeyboardMarkup {
	return models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{
		Text: buttonDigestOff, CallbackData: notificationOffCallback,
	}}}}
}

func notificationZonePresetMarkup(now time.Time) models.InlineKeyboardMarkup {
	rows := make([][]models.InlineKeyboardButton, 0, len(notificationPresetZones)+1)
	for _, preset := range notificationPresetZones {
		loc, err := domain.LoadTimeZone(preset.zone)
		if err != nil {
			continue
		}
		rows = append(rows, []models.InlineKeyboardButton{{
			Text:         fmt.Sprintf(buttonNotificationZonePreset, now.In(loc).Format("15:04"), preset.cities),
			CallbackData: digestZoneSelectPrefix + preset.zone,
		}})
	}
	rows = append(rows, []models.InlineKeyboardButton{
		{Text: buttonNotificationZoneMore, CallbackData: digestZoneMoreCallback},
		{Text: buttonNotificationZoneBack, CallbackData: digestBackCallback},
	})
	return models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func notificationZoneHoursMarkup(now time.Time) models.InlineKeyboardMarkup {
	type hourChoice struct {
		hour  int
		label string
		zone  string
	}
	utc := now.UTC()
	choices := make([]hourChoice, 0, 24)
	for offset := -11; offset <= 12; offset++ {
		local := utc.Add(time.Duration(offset) * time.Hour)
		choices = append(choices, hourChoice{
			hour:  local.Hour(),
			label: local.Format("15:04"),
			zone:  domain.OffsetZoneName(offset),
		})
	}
	slices.SortFunc(choices, func(a, b hourChoice) int { return cmp.Compare(a.hour, b.hour) })
	rows := make([][]models.InlineKeyboardButton, 0, 7)
	for row := range slices.Chunk(choices, 4) {
		buttons := make([]models.InlineKeyboardButton, 0, len(row))
		for _, item := range row {
			buttons = append(buttons, models.InlineKeyboardButton{
				Text:         item.label,
				CallbackData: digestZoneSelectPrefix + item.zone,
			})
		}
		rows = append(rows, buttons)
	}
	rows = append(rows, []models.InlineKeyboardButton{{
		Text: buttonNotificationZoneBack, CallbackData: digestZoneCallback,
	}})
	return models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func (h *Handler) sendWeeklyDigest(ctx context.Context, b *bot.Bot, chatID, userID int64) {
	if h.service == nil {
		h.sendWithMenu(ctx, b, chatID, textMenuFailed)
		return
	}
	digest, ok, err := h.service.WeeklyDigest(ctx, userID)
	if err != nil {
		h.logger.Error("не удалось подготовить итог недели", "error", err, "user_id", userID)
		h.sendWithMenu(ctx, b, chatID, textMenuFailed)
		return
	}
	text := formatWeeklyDigest(digest, ok, true, h.service.Now())
	params := &bot.SendMessageParams{
		ChatID:      chatID,
		Text:        text,
		ParseMode:   models.ParseModeHTML,
		ReplyMarkup: weeklyDigestMarkup(digest.Enabled, true),
	}
	if _, err := b.SendMessage(ctx, params); err != nil {
		h.logger.Error("не удалось отправить итог недели", "error", err, "user_id", userID)
	}
}

func (h *Handler) editWeeklyDigestMessage(ctx context.Context, b *bot.Bot, userID int64, messageID int) {
	digest, ok, err := h.service.WeeklyDigest(ctx, userID)
	if err != nil {
		return
	}
	params := &bot.EditMessageTextParams{
		ChatID:      userID,
		MessageID:   messageID,
		Text:        formatWeeklyDigest(digest, ok, true, h.service.Now()),
		ParseMode:   models.ParseModeHTML,
		ReplyMarkup: weeklyDigestMarkup(digest.Enabled, true),
	}
	if _, err := b.EditMessageText(ctx, params); err != nil {
		h.logger.Warn("не удалось обновить карточку итога недели", "user_id", userID, "error", err)
	}
}

func (h *Handler) editDigestPicker(ctx context.Context, b *bot.Bot, userID int64, messageID int, text string, markup models.InlineKeyboardMarkup) {
	if _, err := b.EditMessageText(ctx, &bot.EditMessageTextParams{
		ChatID:      userID,
		MessageID:   messageID,
		Text:        text,
		ParseMode:   models.ParseModeHTML,
		ReplyMarkup: markup,
	}); err != nil {
		h.logger.Warn("не удалось показать выбор часового пояса", "user_id", userID, "error", err)
	}
}

func (h *Handler) enableNotificationsWithZone(ctx context.Context, b *bot.Bot, q *models.CallbackQuery, messageID int, zone string) {
	if err := h.service.UpsertUser(ctx, q.From.ID, fullName(q.From.FirstName, q.From.LastName)); err != nil {
		h.logger.Warn("не удалось сохранить пользователя для уведомлений", "user_id", q.From.ID, "error", err)
		h.answer(ctx, b, q.ID, textDigestUpdateFailed, true)
		return
	}
	if err := h.service.SetNotificationZone(ctx, q.From.ID, zone); err != nil {
		h.logger.Warn("не удалось включить уведомления", "user_id", q.From.ID, "error", err)
		h.answer(ctx, b, q.ID, textDigestUpdateFailed, true)
		return
	}
	h.answer(ctx, b, q.ID, fmt.Sprintf(textDigestTurnedOn, zoneLabel(zone, h.service.Now())), false)
	h.editWeeklyDigestMessage(ctx, b, q.From.ID, messageID)
}

func (h *Handler) handleDigestCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) bool {
	if !strings.HasPrefix(q.Data, "digest:") {
		return false
	}
	message := q.Message.Message
	if h.service == nil || message == nil || message.Chat.Type != models.ChatTypePrivate || message.Chat.ID != q.From.ID {
		h.answer(ctx, b, q.ID, textDigestPrivateOnly, true)
		return true
	}
	requestCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if q.Data == digestShowCallback {
		h.answer(ctx, b, q.ID, "", false)
		h.sendWeeklyDigest(requestCtx, b, q.From.ID, q.From.ID)
		return true
	}
	if zone, ok := strings.CutPrefix(q.Data, digestZoneSelectPrefix); ok {
		h.enableNotificationsWithZone(requestCtx, b, q, message.ID, zone)
		return true
	}
	switch q.Data {
	case digestOnCallback:
		zone, err := h.service.NotificationZone(requestCtx, q.From.ID)
		if err != nil {
			h.logger.Warn("не удалось прочитать часовой пояс уведомлений", "user_id", q.From.ID, "error", err)
			h.answer(ctx, b, q.ID, textDigestUpdateFailed, true)
			return true
		}
		if zone != "" {
			h.enableNotificationsWithZone(requestCtx, b, q, message.ID, zone)
			return true
		}
		h.answer(requestCtx, b, q.ID, "", false)
		h.editDigestPicker(requestCtx, b, q.From.ID, message.ID, textNotificationZonePick, notificationZonePresetMarkup(h.service.Now()))
		return true
	case digestZoneCallback:
		h.answer(requestCtx, b, q.ID, "", false)
		h.editDigestPicker(requestCtx, b, q.From.ID, message.ID, textNotificationZonePick, notificationZonePresetMarkup(h.service.Now()))
		return true
	case digestZoneMoreCallback:
		h.answer(requestCtx, b, q.ID, "", false)
		h.editDigestPicker(requestCtx, b, q.From.ID, message.ID, textNotificationZoneHours, notificationZoneHoursMarkup(h.service.Now()))
		return true
	case digestBackCallback:
		h.answer(requestCtx, b, q.ID, "", false)
		h.editWeeklyDigestMessage(requestCtx, b, q.From.ID, message.ID)
		return true
	case digestOffCallback, notificationOffCallback:
	default:
		h.answer(ctx, b, q.ID, textDigestUpdateFailed, true)
		return true
	}
	if err := h.service.SetNotificationZone(requestCtx, q.From.ID, ""); err != nil {
		h.logger.Warn("не удалось отключить уведомления", "user_id", q.From.ID, "error", err)
		h.answer(ctx, b, q.ID, textDigestUpdateFailed, true)
		return true
	}
	h.answer(requestCtx, b, q.ID, textDigestTurnedOff, false)
	if q.Data == notificationOffCallback {
		if _, err := b.EditMessageReplyMarkup(requestCtx, &bot.EditMessageReplyMarkupParams{
			ChatID: q.From.ID, MessageID: message.ID, ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{}},
		}); err != nil {
			h.logger.Warn("не удалось убрать кнопку отключения уведомлений", "user_id", q.From.ID, "error", err)
		}
		return true
	}
	h.editWeeklyDigestMessage(requestCtx, b, q.From.ID, message.ID)
	return true
}

func formatUTCOffset(t time.Time) string {
	_, sec := t.Zone()
	if sec == 0 {
		return "UTC"
	}
	sign := "+"
	if sec < 0 {
		sign = "-"
		sec = -sec
	}
	minutes := sec / 60
	if minutes%60 == 0 {
		return fmt.Sprintf("UTC%s%d", sign, minutes/60)
	}
	return fmt.Sprintf("UTC%s%d:%02d", sign, minutes/60, minutes%60)
}

func zoneLabel(zone string, now time.Time) string {
	canonical, loc, err := domain.ParseTimeZone(zone)
	if err != nil {
		return "UTC"
	}
	offset := formatUTCOffset(now.In(loc))
	if city, ok := zoneCityLabels[canonical]; ok {
		return city + ", " + offset
	}
	return offset
}
