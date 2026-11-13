package telegram

import (
	"context"
	"fmt"
	"html"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func (n *Notifier) NotifyCategoryLimit(ctx context.Context, notice domain.CategoryLimitNotification) error {
	if notice.UserID <= 0 || notice.Limit <= 0 || !notice.Category.Valid() || notice.Level != 80 && notice.Level != 100 {
		return domain.ErrValidation
	}
	title := "⚠️ Лимит категории почти исчерпан"
	if notice.Level == 100 {
		title = "🚨 Лимит категории исчерпан"
	}
	text := fmt.Sprintf("%s\n\n<b>%s</b> · %s\nПотрачено: %s из %s.", title, html.EscapeString(string(notice.Category)), notice.Month.Format("01.2006"), rubles(notice.Spent), rubles(notice.Limit))
	left := notice.Limit - notice.Spent
	if left > 0 {
		text += "\nОсталось: " + rubles(left) + "."
	} else if left < 0 {
		text += "\nПревышение: " + rubles(-left) + "."
	}
	text += "\nЭто твой личный лимит на месяц."
	if _, err := n.bot.SendMessage(ctx, &bot.SendMessageParams{ChatID: notice.UserID, Text: text, ParseMode: models.ParseModeHTML}); err != nil {
		return deliveryError(err)
	}
	return nil
}
