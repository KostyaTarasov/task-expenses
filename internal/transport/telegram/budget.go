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

type budgetViewState struct {
	expandRecent bool
	expandDigest bool
}

func budgetViewCallback(expandRecent, expandDigest bool) string {
	recentFlag, digestFlag := "0", "0"
	if expandRecent {
		recentFlag = "1"
	}
	if expandDigest {
		digestFlag = "1"
	}
	return cbBudgetPrefix + recentFlag + ":" + digestFlag
}

func parseBudgetCallback(data string) (budgetViewState, bool) {
	if data == cbBudgetShow || data == cbBudgetHide {
		return budgetViewState{}, true
	}
	rest, ok := strings.CutPrefix(data, cbBudgetPrefix)
	if !ok {
		return budgetViewState{}, false
	}
	if len(rest) != 3 || rest[1] != ':' || (rest[0] != '0' && rest[0] != '1') || (rest[2] != '0' && rest[2] != '1') {
		return budgetViewState{}, false
	}
	return budgetViewState{expandRecent: rest[0] == '1', expandDigest: rest[2] == '1'}, true
}

func (h *Handler) budgetScreen(ctx context.Context, userID int64, state budgetViewState) (string, [][]models.InlineKeyboardButton, error) {
	today := h.service.Today()
	from := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, today.Location())
	to := from.AddDate(0, 1, -1)
	summary, err := h.service.Summary(ctx, domain.SummaryFilter{UserID: &userID, From: &from, To: &to})
	if err != nil {
		return "", nil, err
	}
	budget, err := h.investments.Budget(ctx, &userID, &from, &to, summary)
	if err != nil {
		return "", nil, err
	}
	limit := budgetRecentShort
	if state.expandRecent {
		limit = budgetRecentFull
	}
	recent, totalEntries, err := h.recentScreen(ctx, userID, limit, false, true)
	if err != nil {
		return "", nil, err
	}
	title, lines, _ := strings.Cut(html.EscapeString(formatBudget(from, budget)), "\n")
	text := "<b>" + title + "</b>\n" + lines
	if _, entries, ok := strings.Cut(recent, "\n<pre>"); ok {
		text += "\n\n" + textRecentEntries + "\n<pre>" + entries
	} else {
		text += "\n\n" + recent
	}
	var rows [][]models.InlineKeyboardButton
	if totalEntries > budgetRecentShort {
		if state.expandRecent {
			rows = append(rows, []models.InlineKeyboardButton{{
				Text:         buttonBudgetRecentHide,
				CallbackData: budgetViewCallback(false, state.expandDigest),
			}})
		} else {
			target := min(totalEntries, budgetRecentFull)
			rows = append(rows, []models.InlineKeyboardButton{{
				Text:         fmt.Sprintf(buttonBudgetRecentShow, plural(target, textExpenseForms)),
				CallbackData: budgetViewCallback(true, state.expandDigest),
			}})
		}
	}
	digest, hasDigest, err := h.service.WeeklyDigest(ctx, userID)
	if err != nil {
		return "", nil, err
	}
	if hasDigest {
		if state.expandDigest {
			text += "\n\n" + formatWeeklyDigest(digest, true, false, h.service.Now())
			rows = append(rows, []models.InlineKeyboardButton{{
				Text:         buttonBudgetDigestHide,
				CallbackData: budgetViewCallback(state.expandRecent, false),
			}})
		} else {
			text += "\n\n" + fmt.Sprintf(
				textBudgetDigestSummary,
				digest.From.Format("02.01"),
				digest.To.Format("02.01"),
				rubles(digest.Spent),
				plural(digest.ExpenseCount, textExpenseForms),
			)
			rows = append(rows, []models.InlineKeyboardButton{{
				Text:         buttonBudgetDigestShow,
				CallbackData: budgetViewCallback(state.expandRecent, true),
			}})
		}
	} else if totalEntries > 0 {
		text += "\n\n" + fmt.Sprintf(textBudgetDigestNone, digest.From.Format("02.01"), digest.To.Format("02.01"))
	}
	return text, rows, nil
}

func (h *Handler) sendBudget(ctx context.Context, b *bot.Bot, chatID, userID int64) {
	text, rows, err := h.budgetScreen(ctx, userID, budgetViewState{})
	if err != nil {
		h.logger.Error("не удалось подготовить бюджет", "error", err, "user_id", userID)
		h.sendWithMenu(ctx, b, chatID, textMenuFailed)
		return
	}
	if len(rows) == 0 {
		h.sendKeyboardMessage(ctx, b, chatID, text, models.ParseModeHTML, menuKeyboard())
		h.syncDashboard(ctx, b, chatID, userID, true)
		return
	}
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{
		ChatID:      chatID,
		Text:        text,
		ParseMode:   models.ParseModeHTML,
		ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: rows},
	}); err != nil {
		h.logger.Error("не удалось отправить историю", "error", err, "user_id", userID)
	}
	h.syncDashboard(ctx, b, chatID, userID, true)
}

func (h *Handler) toggleBudget(ctx context.Context, b *bot.Bot, q *models.CallbackQuery, state budgetViewState) {
	h.answer(ctx, b, q.ID, "", false)
	message := q.Message.Message
	if message == nil || h.investments == nil {
		return
	}
	requestCtx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	text, rows, err := h.budgetScreen(requestCtx, q.From.ID, state)
	if err != nil {
		h.logger.Error("не удалось обновить бюджет", "error", err, "user_id", q.From.ID)
		return
	}
	params := &bot.EditMessageTextParams{
		ChatID:      message.Chat.ID,
		MessageID:   message.ID,
		Text:        text,
		ParseMode:   models.ParseModeHTML,
		ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: rows},
	}
	if _, err := b.EditMessageText(requestCtx, params); err != nil {
		h.logger.Warn("не удалось обновить бюджет", "error", err)
	}
}
