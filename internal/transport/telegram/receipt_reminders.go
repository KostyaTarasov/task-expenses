package telegram

import (
	"context"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func (h *Handler) RunReceiptReminders(ctx context.Context, b *bot.Bot) {
	if h.receipts == nil {
		return
	}
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for ctx.Err() == nil {
		runCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		if err := h.receipts.RecordExpiredReceipts(runCtx); err != nil && ctx.Err() == nil {
			h.logger.Warn("не удалось учесть истёкшие чеки", "error", err)
		}
		if err := h.receipts.PurgeExpiredImages(runCtx); err != nil && ctx.Err() == nil {
			h.logger.Warn("не удалось удалить старые фото чеков", "error", err)
		}
		var err error
		if h.panel != "" && h.botUsername != "" {
			err = h.receipts.SendReminders(runCtx, func(ctx context.Context, view domain.ReceiptCollaborationView, person domain.ReceiptRecipient) {
				sendCtx, stop := context.WithTimeout(ctx, 5*time.Second)
				defer stop()
				if err := h.sendReceiptReminder(sendCtx, b, view, person); err != nil {
					h.logger.Warn("не удалось отправить напоминание о чеке", "user_id", person.UserID, "error", withoutURL(err))
				}
			})
		}
		cancel()
		if err != nil && ctx.Err() == nil {
			h.logger.Warn("не удалось проверить напоминания о чеках", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (h *Handler) sendReceiptReminder(ctx context.Context, b *bot.Bot, view domain.ReceiptCollaborationView, person domain.ReceiptRecipient) error {
	if !view.Owner {
		return h.sendReceiptInvitation(ctx, b, view, person, true)
	}
	button, err := h.receiptEditorButton(view.ReceiptID)
	if err != nil {
		return err
	}
	lang := h.language(ctx, person.UserID)
	button.Text = langText(buttonReceiptExpiryReminder, buttonReceiptExpiryReminderEN, lang)
	_, err = b.SendMessage(ctx, &bot.SendMessageParams{ChatID: person.UserID, Text: langText(textReceiptExpiryReminder, textReceiptExpiryReminderEN, lang),
		ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{button}}}})
	return err
}
