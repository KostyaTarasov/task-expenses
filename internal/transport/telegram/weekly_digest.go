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
	digestShowCallback = "digest:show"
	digestOnCallback   = "digest:on"
	digestOffCallback  = "digest:off"
)

func (n *Notifier) NotifyWeeklyDigest(ctx context.Context, digest domain.WeeklyDigest) error {
	if digest.UserID <= 0 || digest.ExpenseCount <= 0 || !digest.Spent.Valid() {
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

func formatWeeklyDigest(digest domain.WeeklyDigest, hasExpenses, includeStatus bool) string {
	statusLine := textDigestStatusOn
	if !digest.Enabled {
		statusLine = textDigestStatusOff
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
		lines = append(lines, "", "👉 "+html.EscapeString(digest.ActionText))
	}
	if includeStatus {
		lines = append(lines, "", statusLine)
	}
	return strings.Join(lines, "\n")
}

func weeklyDigestMarkup(enabled bool) models.InlineKeyboardMarkup {
	button := models.InlineKeyboardButton{Text: buttonDigestOff, CallbackData: digestOffCallback}
	if !enabled {
		button = models.InlineKeyboardButton{Text: buttonDigestOn, CallbackData: digestOnCallback}
	}
	return models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{button}}}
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
	text := formatWeeklyDigest(digest, ok, true)
	params := &bot.SendMessageParams{
		ChatID:      chatID,
		Text:        text,
		ParseMode:   models.ParseModeHTML,
		ReplyMarkup: weeklyDigestMarkup(digest.Enabled),
	}
	if _, err := b.SendMessage(ctx, params); err != nil {
		h.logger.Error("не удалось отправить итог недели", "error", err, "user_id", userID)
	}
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
	var enabled bool
	var toast string
	switch q.Data {
	case digestOnCallback:
		enabled = true
		toast = textDigestTurnedOn
	case digestOffCallback:
		enabled = false
		toast = textDigestTurnedOff
	default:
		h.answer(ctx, b, q.ID, textDigestUpdateFailed, true)
		return true
	}
	if err := h.service.SetWeeklyDigestEnabled(requestCtx, q.From.ID, enabled); err != nil {
		h.logger.Warn("не удалось переключить сводку недели", "user_id", q.From.ID, "enabled", enabled, "error", err)
		h.answer(ctx, b, q.ID, textDigestUpdateFailed, true)
		return true
	}
	h.answer(ctx, b, q.ID, toast, false)
	digest, ok, err := h.service.WeeklyDigest(requestCtx, q.From.ID)
	if err != nil {
		return true
	}
	params := &bot.EditMessageTextParams{
		ChatID:      q.From.ID,
		MessageID:   message.ID,
		Text:        formatWeeklyDigest(digest, ok, true),
		ParseMode:   models.ParseModeHTML,
		ReplyMarkup: weeklyDigestMarkup(digest.Enabled),
	}
	if _, err := b.EditMessageText(requestCtx, params); err != nil {
		h.logger.Warn("не удалось обновить карточку итога недели", "user_id", q.From.ID, "error", err)
	}
	return true
}
