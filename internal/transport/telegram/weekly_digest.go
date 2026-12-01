package telegram

import (
	"context"
	"fmt"
	"html"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const (
	digestPrefix            = "digest:"
	notifPrefix             = "notif:"
	digestOnCallback        = digestPrefix + "on"
	digestOffCallback       = digestPrefix + "off"
	notifShowCallback       = notifPrefix + "show"
	notifOnCallback         = notifPrefix + "on"
	notifOffCallback        = notifPrefix + "off"
	notifToggleCallback     = notifPrefix + "toggle"
	notificationOffCallback = digestPrefix + "off-notification"
)

func (n *Notifier) NotifyWeeklyDigest(ctx context.Context, digest domain.WeeklyDigest) error {
	if digest.UserID <= 0 || digest.ExpenseCount <= 0 || digest.Spent < 0 {
		return nil
	}
	text := formatWeeklyDigest(digest, true, false)
	markup := weeklyDigestMarkup(true)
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

func formatWeeklyDigest(digest domain.WeeklyDigest, hasExpenses, includeStatus bool) string {
	statusLine := textDigestStatusOff
	if digest.Enabled {
		statusLine = textDigestStatusOn
	}
	if !hasExpenses {
		return textDigestEmpty + "\n\n" + statusLine
	}
	money := func(amount domain.Money) string {
		return debtAmount(amount, digest.Currency)
	}
	lines := []string{
		fmt.Sprintf(textDigestTitle, digest.From.Format("02.01"), digest.To.Format("02.01")),
		fmt.Sprintf(textDigestSpent, money(digest.Spent), plural(digest.ExpenseCount, textExpenseForms)),
	}
	if len(digest.Categories) > 0 {
		for _, item := range digest.Categories {
			lines = append(lines, fmt.Sprintf(textDigestCategoryLine, html.EscapeString(item.Category), money(item.Amount)))
		}
	} else if digest.TopCategory.Valid() && digest.TopAmount.Valid() {
		lines = append(lines, fmt.Sprintf(textDigestTopCategory, html.EscapeString(string(digest.TopCategory)), money(digest.TopAmount)))
	}
	if digest.DailyAverage.Valid() {
		lines = append(lines, fmt.Sprintf(textDigestDailyAverage, money(digest.DailyAverage)))
	}
	if digest.PrevWeekSpent.Valid() {
		lines = append(lines, fmt.Sprintf(textDigestPrevWeek, money(digest.PrevWeekSpent)))
	}
	if digest.SubscriptionsCount > 0 && digest.SubscriptionsSpent.Valid() {
		lines = append(lines, fmt.Sprintf(textDigestSubscriptionsMonth, money(digest.SubscriptionsSpent), plural(digest.SubscriptionsCount, textExpenseForms)))
	}
	if strings.TrimSpace(digest.ActionText) != "" {
		lines = append(lines, "", textDigestActionPrefix+html.EscapeString(digest.ActionText))
	}
	if includeStatus {
		lines = append(lines, "", statusLine)
	}
	return strings.Join(lines, "\n")
}

func formatNotificationsScreen(enabled bool) string {
	if !enabled {
		return strings.Join([]string{textNotificationsTitle, "", textNotificationsOff, textNotificationsDisabledList}, "\n")
	}
	return strings.Join([]string{textNotificationsTitle, "", textNotificationsOn, textNotificationsEnabledList}, "\n")
}

func weeklyDigestMarkup(enabled bool) models.InlineKeyboardMarkup {
	return notificationMarkup(digestPrefix, enabled)
}

func notificationMarkup(prefix string, enabled bool) models.InlineKeyboardMarkup {
	if !enabled {
		return models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{
			Text: buttonDigestOn, CallbackData: prefix + "on",
		}}}}
	}
	return models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{
		Text: buttonDigestOff, CallbackData: prefix + "off",
	}}}}
}

func notificationsToggleMarkup(enabled bool) models.InlineKeyboardMarkup {
	text := buttonNotificationsOff
	if enabled {
		text = buttonHelpNotifications
	}
	return models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{
		Text: text, CallbackData: notifToggleCallback,
	}}}}
}

func notificationOffMarkup() models.InlineKeyboardMarkup {
	return models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{
		Text: buttonDigestOff, CallbackData: notificationOffCallback,
	}}}}
}

func (h *Handler) notificationScreen(ctx context.Context, userID int64, prefix string) (string, models.InlineKeyboardMarkup, error) {
	digest, ok, err := h.service.WeeklyDigest(ctx, userID)
	if err != nil {
		return "", models.InlineKeyboardMarkup{}, err
	}
	text := formatWeeklyDigest(digest, ok, true)
	if prefix == notifPrefix {
		text = formatNotificationsScreen(digest.Enabled)
	}
	return text, notificationMarkup(prefix, digest.Enabled), nil
}

func (h *Handler) sendWeeklyDigest(ctx context.Context, b *bot.Bot, chatID, userID int64) {
	h.sendNotificationView(ctx, b, chatID, userID, digestPrefix)
}

func (h *Handler) sendNotificationView(ctx context.Context, b *bot.Bot, chatID, userID int64, prefix string) {
	if h.service == nil {
		h.sendWithMenu(ctx, b, chatID, textMenuFailed)
		return
	}
	text, markup, err := h.notificationScreen(ctx, userID, prefix)
	if err != nil {
		h.logger.Error("не удалось подготовить экран уведомлений", "error", err, "user_id", userID)
		h.sendWithMenu(ctx, b, chatID, textMenuFailed)
		return
	}
	params := &bot.SendMessageParams{
		ChatID:      chatID,
		Text:        text,
		ParseMode:   models.ParseModeHTML,
		ReplyMarkup: markup,
	}
	if _, err := b.SendMessage(ctx, params); err != nil {
		h.logger.Error("не удалось отправить экран уведомлений", "error", err, "user_id", userID)
	}
}

func (h *Handler) editNotificationView(ctx context.Context, b *bot.Bot, userID int64, messageID int, prefix string) {
	text, markup, err := h.notificationScreen(ctx, userID, prefix)
	if err != nil {
		return
	}
	params := &bot.EditMessageTextParams{
		ChatID:      userID,
		MessageID:   messageID,
		Text:        text,
		ParseMode:   models.ParseModeHTML,
		ReplyMarkup: markup,
	}
	if _, err := b.EditMessageText(ctx, params); err != nil {
		h.logger.Warn("не удалось обновить экран уведомлений", "user_id", userID, "error", err)
	}
}

func (h *Handler) enableNotificationsWithZone(ctx context.Context, b *bot.Bot, q *models.CallbackQuery, messageID int, prefix, zone string) {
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
	h.answer(ctx, b, q.ID, textDigestTurnedOn, false)
	if prefix == notifPrefix {
		h.sendHelpNotifications(ctx, b, q.From.ID)
		return
	}
	h.editNotificationView(ctx, b, q.From.ID, messageID, prefix)
}

func notificationCallbackPrefix(data string) (string, bool) {
	if strings.HasPrefix(data, digestPrefix) {
		return digestPrefix, true
	}
	if strings.HasPrefix(data, notifPrefix) {
		return notifPrefix, true
	}
	return "", false
}

func (h *Handler) handleDigestCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) bool {
	prefix, ok := notificationCallbackPrefix(q.Data)
	if !ok {
		return false
	}
	message := q.Message.Message
	if h.service == nil || message == nil || message.Chat.Type != models.ChatTypePrivate || message.Chat.ID != q.From.ID {
		h.answer(ctx, b, q.ID, textDigestPrivateOnly, true)
		return true
	}
	requestCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	action := strings.TrimPrefix(q.Data, prefix)
	switch action {
	case "show":
		h.answer(ctx, b, q.ID, "", false)
		if prefix == notifPrefix {
			h.sendHelpNotifications(requestCtx, b, q.From.ID)
			return true
		}
		h.sendNotificationView(requestCtx, b, q.From.ID, q.From.ID, prefix)
		return true
	case "on":
		zone, err := h.service.EffectiveNotificationZone(requestCtx, q.From.ID)
		if err != nil {
			h.logger.Warn("не удалось прочитать часовой пояс уведомлений", "user_id", q.From.ID, "error", err)
			h.answer(ctx, b, q.ID, textDigestUpdateFailed, true)
			return true
		}
		h.enableNotificationsWithZone(requestCtx, b, q, message.ID, prefix, zone)
		return true
	case "toggle":
		enabled, err := h.toggleNotifications(requestCtx, q.From.ID, fullName(q.From.FirstName, q.From.LastName))
		if err != nil {
			h.logger.Warn("не удалось переключить уведомления", "user_id", q.From.ID, "error", err)
			h.answer(ctx, b, q.ID, textDigestUpdateFailed, true)
			return true
		}
		if _, err := b.EditMessageReplyMarkup(requestCtx, &bot.EditMessageReplyMarkupParams{
			ChatID: q.From.ID, MessageID: message.ID, ReplyMarkup: notificationsToggleMarkup(enabled),
		}); err != nil {
			h.logger.Warn("не удалось обновить кнопку уведомлений", "user_id", q.From.ID, "error", err)
		}
		h.answer(requestCtx, b, q.ID, "", false)
		return true
	case "off", "off-notification":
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
	if prefix == notifPrefix {
		h.sendHelpNotifications(requestCtx, b, q.From.ID)
		return true
	}
	h.editNotificationView(requestCtx, b, q.From.ID, message.ID, prefix)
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
