package telegram

import (
	"context"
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

// budgetScreen — бюджет месяца и последние записи: итоги сверху, под ними итог дня, а таблица записей
// раскрывается кнопкой. rows пусты, если записей нет.
func (h *Handler) budgetScreen(ctx context.Context, userID int64, expanded bool) (string, [][]models.InlineKeyboardButton, error) {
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
	recent, err := h.recentText(ctx, userID, expanded)
	if err != nil {
		return "", nil, err
	}
	// Сначала итог дня, потом бюджет месяца, ниже — раскрытая таблица записей.
	// Заголовок месяца жирный, как «Сегодня:» над ним.
	title, lines, _ := strings.Cut(html.EscapeString(formatBudget(from, budget)), "\n")
	month := "<b>" + title + "</b>\n" + lines
	if recent == textRecentEmpty {
		return month + "\n\n" + recent, nil, nil
	}
	day, entries, _ := strings.Cut(recent, "\n<pre>")
	text := day + "\n\n" + month
	if entries != "" {
		text += "\n\n<pre>" + entries
	}
	button := models.InlineKeyboardButton{Text: buttonShowRecent, CallbackData: cbBudgetShow}
	if expanded {
		button = models.InlineKeyboardButton{Text: buttonHideRecent, CallbackData: cbBudgetHide}
	}
	return text, [][]models.InlineKeyboardButton{{button}}, nil
}

func (h *Handler) sendBudget(ctx context.Context, b *bot.Bot, chatID, userID int64) {
	text, rows, err := h.budgetScreen(ctx, userID, false)
	if err != nil {
		h.logger.Error("не удалось подготовить бюджет", "error", err, "user_id", userID)
		h.sendWithMenu(ctx, b, chatID, textMenuFailed)
		return
	}
	if len(rows) == 0 {
		if !h.sendRichReport(ctx, b, chatID, text, h.menuKeyboard(ctx, chatID)) {
			h.sendKeyboardMessage(ctx, b, chatID, text, models.ParseModeHTML, h.menuKeyboard(ctx, chatID))
		}
		return
	}
	markup := models.InlineKeyboardMarkup{InlineKeyboard: rows}
	if h.sendRichReport(ctx, b, chatID, text, markup) {
		return
	}
	params := &bot.SendMessageParams{ChatID: chatID, Text: text, ParseMode: models.ParseModeHTML, ReplyMarkup: markup}
	if _, err := b.SendMessage(ctx, params); err != nil {
		h.logger.Error("не удалось отправить сообщение в Telegram", "error", err)
	}
}

// toggleBudget раскрывает или сворачивает записи в уже отправленном бюджете, пересчитав его заново.
func (h *Handler) toggleBudget(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) {
	h.answer(ctx, b, q.ID, "", false)
	message := q.Message.Message
	if message == nil || h.investments == nil {
		return
	}
	requestCtx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	text, rows, err := h.budgetScreen(requestCtx, q.From.ID, q.Data == cbBudgetShow)
	if err != nil {
		h.logger.Error("не удалось обновить бюджет", "error", err, "user_id", q.From.ID)
		return
	}
	params := &bot.EditMessageTextParams{ChatID: message.Chat.ID, MessageID: message.ID, RichMessage: &models.InputRichMessage{HTML: richReport(text)}}
	if len(rows) > 0 {
		params.ReplyMarkup = models.InlineKeyboardMarkup{InlineKeyboard: rows}
	}
	if _, err := b.EditMessageText(requestCtx, params); err == nil {
		return
	}
	params.RichMessage, params.Text, params.ParseMode = nil, text, models.ParseModeHTML
	if _, err := b.EditMessageText(requestCtx, params); err != nil {
		h.logger.Warn("не удалось обновить бюджет", "error", err)
	}
}
