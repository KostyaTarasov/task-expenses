package telegram

import (
	"context"
	"fmt"
	"html"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func (h *Handler) creditsScreen(ctx context.Context, userID int64) (string, [][]models.InlineKeyboardButton, error) {
	credits, err := h.credits.List(ctx, userID, true)
	if err != nil {
		return "", nil, fmt.Errorf("загрузить графики кредитов: %w", err)
	}
	payments, err := h.credits.PaymentsToConfirm(ctx, userID)
	if err != nil {
		return "", nil, err
	}
	var rows [][]models.InlineKeyboardButton
	for _, payment := range payments {
		label := fitName(payment.CreditName, func(name string) string {
			return fmt.Sprintf(buttonCreditPayFromList, payment.DueAt.Format("02.01"), rubles(payment.Amount), name)
		})
		rows = append(rows, []models.InlineKeyboardButton{{
			Text:         label,
			CallbackData: callback(cbCreditPaid, payment.ID, true),
		}})
	}
	return formatCredits(credits, h.service.Today(), h.language(ctx, userID)), rows, nil
}

func (h *Handler) sendCredits(ctx context.Context, b *bot.Bot, chatID, userID int64) {
	if h.credits == nil {
		h.send(ctx, b, chatID, textSectionUnavailable)
		return
	}
	text, rows, err := h.creditsScreen(ctx, userID)
	if err != nil {
		h.logger.Error("не удалось загрузить раздел кредитов", "error", err, "user_id", userID)
		h.sendWithMenu(ctx, b, chatID, textMenuFailed)
		return
	}
	if len(rows) == 0 {
		h.sendKeyboardMessage(ctx, b, chatID, text, models.ParseModeHTML, wealthKeyboard(h.language(ctx, userID)))
		return
	}
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{
		ChatID: chatID, Text: text, ParseMode: models.ParseModeHTML,
		ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: rows},
	}); err != nil {
		h.logger.Warn("не удалось показать платежи по кредитам", "error", withoutURL(err), "user_id", userID)
	}
}

func (h *Handler) confirmCreditPayment(ctx context.Context, b *bot.Bot, q *models.CallbackQuery, paymentID int64, fromList bool) {
	confirm := h.credits.ConfirmPayment
	if fromList {
		confirm = h.credits.ConfirmListedPayment
	}
	payment, expense, err := confirm(ctx, paymentID, q.From.ID)
	message := q.Message.Message
	if err != nil {
		h.answer(ctx, b, q.ID, h.creditUserError(err), true)
		if !fromList && message != nil {
			h.dropButtons(ctx, b, message)
		}
		return
	}
	h.answer(ctx, b, q.ID, textCreditPaymentSaved, false)
	if message == nil {
		return
	}
	receipt := fmt.Sprintf(textCreditPaymentSavedCard, html.EscapeString(payment.CreditName), rubles(expense.Amount), expense.SpentAt.Format("02.01.2006"))
	if fromList {
		text, rows, err := h.creditsScreen(ctx, q.From.ID)
		if err == nil {
			h.editMarkup(ctx, b, message, receipt+"\n\n"+text, rows)
			return
		}
		h.logger.Warn("не удалось обновить раздел кредитов", "error", err, "user_id", q.From.ID)
	}
	h.editCard(ctx, b, message, receipt)
}
