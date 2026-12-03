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
	notificationOffCallback = digestPrefix + "off-notification"
)

func (n *Notifier) NotifyWeeklyDigest(ctx context.Context, digest domain.WeeklyDigest) error {
	if digest.UserID <= 0 || digest.ExpenseCount <= 0 || digest.Spent < 0 {
		return nil
	}
	text := formatWeeklyDigest(digest, true, false, domain.DefaultLanguage())
	markup := weeklyDigestMarkup(true, domain.DefaultLanguage())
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
		ChatID: userID, Text: langText(textEntryReminder, textEntryReminderEN, domain.DefaultLanguage()), ReplyMarkup: notificationOffMarkup(domain.DefaultLanguage()),
	}); err != nil {
		return deliveryError(err)
	}
	return nil
}

func formatWeeklyDigest(digest domain.WeeklyDigest, hasExpenses, includeStatus bool, lang string) string {
	statusLine := langText(textDigestStatusOff, textDigestStatusOffEN, lang)
	if digest.Enabled {
		statusLine = langText(textDigestStatusOn, textDigestStatusOnEN, lang)
	}
	if !hasExpenses {
		return langText(textDigestEmpty, textDigestEmptyEN, lang) + "\n\n" + statusLine
	}
	money := func(amount domain.Money) string {
		return debtAmount(amount, digest.Currency)
	}
	forms := textExpenseForms
	if lang == domain.LanguageEnglish {
		forms = textExpenseFormsEN
	}
	lines := []string{
		fmt.Sprintf(langText(textDigestTitle, textDigestTitleEN, lang), digest.From.Format("02.01"), digest.To.Format("02.01")),
		fmt.Sprintf(langText(textDigestSpent, textDigestSpentEN, lang), money(digest.Spent), plural(digest.ExpenseCount, forms)),
	}
	if len(digest.Categories) > 0 {
		for _, item := range digest.Categories {
			lines = append(lines, fmt.Sprintf(langText(textDigestCategoryLine, textDigestCategoryLineEN, lang), html.EscapeString(item.Category), money(item.Amount)))
		}
	} else if digest.TopCategory.Valid() && digest.TopAmount.Valid() {
		lines = append(lines, fmt.Sprintf(langText(textDigestTopCategory, textDigestTopCategoryEN, lang), html.EscapeString(string(digest.TopCategory)), money(digest.TopAmount)))
	}
	if digest.DailyAverage.Valid() {
		lines = append(lines, fmt.Sprintf(langText(textDigestDailyAverage, textDigestDailyAverageEN, lang), money(digest.DailyAverage)))
	}
	if digest.PrevWeekSpent.Valid() {
		lines = append(lines, fmt.Sprintf(langText(textDigestPrevWeek, textDigestPrevWeekEN, lang), money(digest.PrevWeekSpent)))
	}
	if digest.SubscriptionsCount > 0 && digest.SubscriptionsSpent.Valid() {
		lines = append(lines, fmt.Sprintf(langText(textDigestSubscriptionsMonth, textDigestSubscriptionsMonthEN, lang), money(digest.SubscriptionsSpent), plural(digest.SubscriptionsCount, forms)))
	}
	if strings.TrimSpace(digest.ActionText) != "" {
		lines = append(lines, "", langText(textDigestActionPrefix, textDigestActionPrefixEN, lang)+html.EscapeString(digest.ActionText))
	}
	if includeStatus {
		lines = append(lines, "", statusLine)
	}
	return strings.Join(lines, "\n")
}

func formatNotificationsScreen(enabled bool, lang string) string {
	if !enabled {
		return strings.Join([]string{langText(textNotificationsTitle, textNotificationsTitleEN, lang), "", langText(textNotificationsOff, textNotificationsOffEN, lang), langText(textNotificationsDisabledList, textNotificationsDisabledListEN, lang)}, "\n")
	}
	return strings.Join([]string{langText(textNotificationsTitle, textNotificationsTitleEN, lang), "", langText(textNotificationsOn, textNotificationsOnEN, lang), langText(textNotificationsEnabledList, textNotificationsEnabledListEN, lang)}, "\n")
}

func weeklyDigestMarkup(enabled bool, lang string) models.InlineKeyboardMarkup {
	return notificationMarkup(digestPrefix, enabled, lang)
}

func notificationMarkup(prefix string, enabled bool, lang string) models.InlineKeyboardMarkup {
	if !enabled {
		return models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{
			Text:         langText(buttonDigestOn, buttonDigestOnEN, lang),
			CallbackData: prefix + "on",
		}}}}
	}
	return models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{
		Text:         langText(buttonDigestOff, buttonDigestOffEN, lang),
		CallbackData: prefix + "off",
	}}}}
}

func notificationOffMarkup(lang string) models.InlineKeyboardMarkup {
	return models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{
		Text:         langText(buttonDigestOff, buttonDigestOffEN, lang),
		CallbackData: notificationOffCallback,
	}}}}
}

func (h *Handler) notificationScreen(ctx context.Context, userID int64, prefix string) (string, models.InlineKeyboardMarkup, error) {
	lang := h.language(ctx, userID)
	digest, ok, err := h.service.WeeklyDigest(ctx, userID)
	if err != nil {
		return "", models.InlineKeyboardMarkup{}, err
	}
	text := formatWeeklyDigest(digest, ok, true, lang)
	if prefix == notifPrefix {
		text = formatNotificationsScreen(digest.Enabled, lang)
	}
	return text, notificationMarkup(prefix, digest.Enabled, lang), nil
}

func (h *Handler) sendWeeklyDigest(ctx context.Context, b *bot.Bot, chatID, userID int64) {
	h.sendNotificationView(ctx, b, chatID, userID, digestPrefix)
}

func (h *Handler) sendNotificationView(ctx context.Context, b *bot.Bot, chatID, userID int64, prefix string) {
	if h.service == nil {
		h.sendWithMenu(ctx, b, chatID, langText(textMenuFailed, textMenuFailedEN, h.language(ctx, chatID)))
		return
	}
	text, markup, err := h.notificationScreen(ctx, userID, prefix)
	if err != nil {
		h.logger.Error("не удалось подготовить экран уведомлений", "error", err, "user_id", userID)
		h.sendWithMenu(ctx, b, chatID, langText(textMenuFailed, textMenuFailedEN, h.language(ctx, chatID)))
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
	lang := h.language(ctx, q.From.ID)
	if err := h.service.UpsertUser(ctx, q.From.ID, fullName(q.From.FirstName, q.From.LastName)); err != nil {
		h.logger.Warn("не удалось сохранить пользователя для уведомлений", "user_id", q.From.ID, "error", err)
		h.answer(ctx, b, q.ID, langText(textDigestUpdateFailed, textDigestUpdateFailedEN, lang), true)
		return
	}
	if err := h.service.SetNotificationZone(ctx, q.From.ID, zone); err != nil {
		h.logger.Warn("не удалось включить уведомления", "user_id", q.From.ID, "error", err)
		h.answer(ctx, b, q.ID, langText(textDigestUpdateFailed, textDigestUpdateFailedEN, lang), true)
		return
	}
	h.answer(ctx, b, q.ID, langText(textDigestTurnedOn, textDigestTurnedOnEN, lang), false)
	if prefix == notifPrefix {
		h.sendHelpNotifications(ctx, b, q.From.ID, lang)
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
		lang := h.language(ctx, q.From.ID)
		h.answer(ctx, b, q.ID, langText(textDigestPrivateOnly, textDigestPrivateOnlyEN, lang), true)
		return true
	}
	lang := h.language(ctx, q.From.ID)
	requestCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	action := strings.TrimPrefix(q.Data, prefix)
	switch action {
	case "show":
		h.answer(ctx, b, q.ID, "", false)
		if prefix == notifPrefix {
			h.sendHelpNotifications(requestCtx, b, q.From.ID, lang)
			return true
		}
		h.sendNotificationView(requestCtx, b, q.From.ID, q.From.ID, prefix)
		return true
	case "on":
		zone, err := h.service.EffectiveNotificationZone(requestCtx, q.From.ID)
		if err != nil {
			h.logger.Warn("не удалось прочитать часовой пояс уведомлений", "user_id", q.From.ID, "error", err)
			h.answer(ctx, b, q.ID, langText(textDigestUpdateFailed, textDigestUpdateFailedEN, lang), true)
			return true
		}
		h.enableNotificationsWithZone(requestCtx, b, q, message.ID, prefix, zone)
		return true
	case "off", "off-notification":
	default:
		h.answer(ctx, b, q.ID, langText(textDigestUpdateFailed, textDigestUpdateFailedEN, lang), true)
		return true
	}
	if err := h.service.SetNotificationZone(requestCtx, q.From.ID, ""); err != nil {
		h.logger.Warn("не удалось отключить уведомления", "user_id", q.From.ID, "error", err)
		h.answer(ctx, b, q.ID, langText(textDigestUpdateFailed, textDigestUpdateFailedEN, lang), true)
		return true
	}
	h.answer(requestCtx, b, q.ID, langText(textDigestTurnedOff, textDigestTurnedOffEN, lang), false)
	if q.Data == notificationOffCallback {
		if _, err := b.EditMessageReplyMarkup(requestCtx, &bot.EditMessageReplyMarkupParams{
			ChatID:      q.From.ID,
			MessageID:   message.ID,
			ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{}},
		}); err != nil {
			h.logger.Warn("не удалось убрать кнопку отключения уведомлений", "user_id", q.From.ID, "error", err)
		}
		return true
	}
	if prefix == notifPrefix {
		h.sendHelpNotifications(requestCtx, b, q.From.ID, lang)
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
