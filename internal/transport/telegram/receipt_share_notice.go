package telegram

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func ReceiptShareNotifier(client *bot.Bot, username string, logger *slog.Logger) func(context.Context, domain.ReceiptShareChange) {
	return func(ctx context.Context, change domain.ReceiptShareChange) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		text := fmt.Sprintf(textReceiptShareChanged, domain.MoneyText(change.Previous, change.Currency), domain.MoneyText(change.Current, change.Currency))
		link := "https://t.me/" + username + "?start=receipt_" + change.ReceiptID
		_, err := client.SendMessage(ctx, &bot.SendMessageParams{ChatID: change.UserID, Text: text,
			ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: buttonReceiptShareChanged, URL: link}}}}})
		if err != nil {
			logger.Warn("не удалось сообщить об изменении доли по чеку", "user_id", change.UserID, "error", withoutURL(err))
		}
	}
}
