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
	title := textLimitAlmostTitle
	if notice.Level == 100 {
		title = textLimitExhaustedTitle
	}
	currency := notice.Currency
	if currency == "" {
		currency = "RUB"
	}
	spent := shortMoney(notice.Spent, currency)
	if currency != "RUB" {
		spent += fmt.Sprintf(textLimitSpentRUB, shortRubles(notice.SpentRUB))
	}
	text := fmt.Sprintf(textLimitNotice, title, html.EscapeString(string(notice.Category)), notice.Month.Format("01.2006"), spent, shortMoney(notice.Limit, currency))
	left := notice.Limit - notice.Spent
	if left > 0 {
		text += textLimitLeft + shortMoney(left, currency) + "."
	} else if left < 0 {
		text += textLimitOver + shortMoney(-left, currency) + "."
	}
	text += textLimitPersonal
	if _, err := n.bot.SendMessage(ctx, &bot.SendMessageParams{ChatID: notice.UserID, Text: text, ParseMode: models.ParseModeHTML}); err != nil {
		return deliveryError(err)
	}
	return nil
}
