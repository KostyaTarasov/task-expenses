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
	cbBudgetShow   = "budget_show"
	cbBudgetHide   = "budget_hide"
	cbBudgetPrefix = "budget:"
)

func isBudgetCallback(data string) bool {
	return data == cbBudgetShow || data == cbBudgetHide || strings.HasPrefix(data, cbBudgetPrefix)
}

func (h *Handler) budgetScreen(ctx context.Context, userID int64) (string, error) {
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
	recent, totalEntries, err := h.recentScreen(ctx, userID, budgetRecentLimit, false, true)
	if err != nil {
		return "", err
	}
	title, lines, _ := strings.Cut(html.EscapeString(formatBudget(from, budget)), "\n")
	text := "<b>" + title + "</b>\n" + lines
	if _, entries, ok := strings.Cut(recent, "\n<pre>"); ok {
		text += "\n\n" + textRecentEntries + "\n<blockquote expandable><pre>" + entries + "</blockquote>"
	} else {
		text += "\n\n" + recent
	}
	digest, hasDigest, err := h.service.WeeklyDigest(ctx, userID)
	if err != nil {
		return "", err
	}
	if hasDigest {
		text += "\n\n<blockquote expandable>" + formatWeeklyDigest(digest, true, false) + "</blockquote>"
	} else if totalEntries > 0 {
		text += "\n\n" + fmt.Sprintf(textBudgetDigestNone, digest.From.Format("02.01"), digest.To.Format("02.01"))
	}
	return text, nil
}

func (h *Handler) sendBudget(ctx context.Context, b *bot.Bot, chatID, userID int64) {
	text, err := h.budgetScreen(ctx, userID)
	if err != nil {
		h.logger.Error("не удалось подготовить бюджет", "error", err, "user_id", userID)
		h.sendWithMenu(ctx, b, chatID, textMenuFailed)
		return
	}
	h.sendKeyboardMessage(ctx, b, chatID, text, models.ParseModeHTML, menuKeyboard())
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
