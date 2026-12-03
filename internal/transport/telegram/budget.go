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
	cbBudgetShow = "budget_show"
	cbBudgetHide = "budget_hide"
)

func isBudgetCallback(data string) bool {
	return data == cbBudgetShow || data == cbBudgetHide
}

func (h *Handler) budgetScreen(ctx context.Context, userID int64) (string, error) {
	lang := h.language(ctx, userID)
	today := h.service.Today()
	from := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, today.Location())
	to := from.AddDate(0, 1, -1)
	summary, err := h.service.Summary(ctx, domain.SummaryFilter{UserID: &userID, From: &from, To: &to})
	if err != nil {
		return "", err
	}
	budget, err := h.investments.Budget(ctx, &userID, &from, &to, summary)
	if err != nil {
		return "", err
	}
	recent, totalEntries, err := h.recentQuote(ctx, userID, budgetRecentLimit)
	if err != nil {
		return "", err
	}
	title, lines, _ := strings.Cut(html.EscapeString(formatBudget(from, budget, lang)), "\n")
	text := "<b>" + title + "</b>\n" + lines
	if recent != "" {
		text += "\n\n" + langText(textRecentEntries, textRecentEntriesEN, lang) + "\n<blockquote expandable>" + recent + "</blockquote>"
	} else {
		text += "\n\n" + langText(textRecentEmpty, textRecentEmptyEN, lang)
	}
	digest, hasDigest, err := h.service.WeeklyDigest(ctx, userID)
	if err != nil {
		return "", err
	}
	if hasDigest {
		text += "\n\n<blockquote expandable>" + formatWeeklyDigest(digest, true, false, lang) + "</blockquote>"
	} else if totalEntries > 0 {
		text += "\n\n" + fmt.Sprintf(langText(textBudgetDigestNone, textBudgetDigestNoneEN, lang), digest.From.Format("02.01"), digest.To.Format("02.01"))
	}
	return text, nil
}

func (h *Handler) sendBudget(ctx context.Context, b *bot.Bot, chatID, userID int64) {
	text, err := h.budgetScreen(ctx, userID)
	if err != nil {
		h.logger.Error("не удалось подготовить бюджет", "error", err, "user_id", userID)
		h.sendWithMenu(ctx, b, chatID, langText(textMenuFailed, textMenuFailedEN, h.language(ctx, chatID)))
		return
	}
	h.sendKeyboardMessage(ctx, b, chatID, text, models.ParseModeHTML, menuKeyboard(h.language(ctx, userID)))
	h.syncDashboard(ctx, b, chatID, userID, true)
}

func (h *Handler) toggleBudget(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) {
	h.answer(ctx, b, q.ID, "", false)
	message := q.Message.Message
	if message == nil || h.investments == nil {
		return
	}
	requestCtx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	text, err := h.budgetScreen(requestCtx, q.From.ID)
	if err != nil {
		h.logger.Error("не удалось обновить бюджет", "error", err, "user_id", q.From.ID)
		return
	}
	params := &bot.EditMessageTextParams{
		ChatID:    message.Chat.ID,
		MessageID: message.ID,
		Text:      text,
		ParseMode: models.ParseModeHTML,
	}
	if _, err := b.EditMessageText(requestCtx, params); err != nil {
		h.logger.Warn("не удалось обновить бюджет", "error", err)
	}
}
