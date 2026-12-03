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
	lang := n.userLang(ctx, notice.UserID)
	title := langText(textLimitAlmostTitle, textLimitAlmostTitleEN, lang)
	if notice.Level == 100 {
		title = langText(textLimitExhaustedTitle, textLimitExhaustedTitleEN, lang)
	}
	currency := notice.Currency
	if currency == "" {
		currency = "RUB"
	}
	spent := shortMoney(notice.Spent, currency)
	if currency != "RUB" {
		spent += fmt.Sprintf(langText(textLimitSpentRUB, textLimitSpentRUBEN, lang), shortRubles(notice.SpentRUB))
	}
	text := fmt.Sprintf(langText(textLimitNotice, textLimitNoticeEN, lang), title, html.EscapeString(string(notice.Category)), notice.Month.Format("01.2006"), spent, shortMoney(notice.Limit, currency))
	left := notice.Limit - notice.Spent
	if left > 0 {
		text += langText(textLimitLeft, textLimitLeftEN, lang) + shortMoney(left, currency) + "."
	} else if left < 0 {
		text += langText(textLimitOver, textLimitOverEN, lang) + shortMoney(-left, currency) + "."
	}
	text += langText(textLimitPersonal, textLimitPersonalEN, lang)
	if _, err := n.bot.SendMessage(ctx, &bot.SendMessageParams{ChatID: notice.UserID, Text: text, ParseMode: models.ParseModeHTML}); err != nil {
		return deliveryError(err)
	}
	return nil
}
