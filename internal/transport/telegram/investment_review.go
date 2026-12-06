package telegram

import (
	"context"
	"fmt"
	"strconv"

	"github.com/KostyaTarasov/task-expenses/internal/assistant"
	"github.com/KostyaTarasov/task-expenses/internal/domain"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func (h *Handler) pickInvestmentReviewAccount(ctx context.Context, b *bot.Bot, pending *pendingInvestPhoto, rawID, lang string) {
	defer func() {
		h.investPhotoMu.Lock()
		pending.processing = false
		h.investPhotoMu.Unlock()
	}()
	id, err := strconv.ParseInt(rawID, 10, 64)
	if err != nil || id < 0 || h.service == nil {
		return
	}
	currency := pending.purchase.accountCurrency()
	if pending.sale != nil {
		currency = pending.sale.accountCurrency
	}
	accounts, err := h.service.PhotoAccountCandidates(ctx, pending.userID, currency)
	if err != nil {
		h.logger.Warn("не удалось проверить счёт сделки", "error", err)
		return
	}
	var selected bool
	var rows [][]models.InlineKeyboardButton
	for _, account := range accounts {
		text := account.Name
		if account.ID == id {
			selected = true
			text = "✓ " + text
		}
		rows = append(rows, []models.InlineKeyboardButton{{Text: text, CallbackData: fmt.Sprintf("%s%s:pick:%d", investPhotoCallbackPrefix, pending.token, account.ID)}})
	}
	if !selected {
		return
	}
	rows = append(rows,
		[]models.InlineKeyboardButton{{Text: langText(buttonPhotoTradeSave, buttonPhotoTradeSaveEN, lang), CallbackData: investPhotoCallbackPrefix + pending.token + ":save"}},
		[]models.InlineKeyboardButton{{Text: langText(buttonPhotoCancel, buttonPhotoCancelEN, lang), CallbackData: investPhotoCallbackPrefix + pending.token + ":cancel"}},
	)
	if _, err := b.EditMessageReplyMarkup(ctx, &bot.EditMessageReplyMarkupParams{ChatID: pending.chatID, MessageID: pending.messageID, ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: rows}}); err != nil {
		h.logger.Warn("не удалось показать подтверждение сделки", "error", withoutURL(err))
		return
	}
	if pending.sale != nil {
		pending.sale.account = &id
	} else {
		pending.purchase.account = &id
	}
}

func (h *Handler) webInvestmentPhotoDraft(photo assistant.InvestmentPhoto) *domain.InvestmentPhotoDraft {
	if h.investments == nil {
		return nil
	}
	date := ""
	if photo.Date != "" {
		parsed, err := h.investments.ParseDate(photo.Date)
		if err != nil {
			return nil
		}
		date = parsed.Format(domain.DateLayout)
	}
	if photo.Kind == "sell" {
		if sale, ok := parseInvestmentPhotoSale(photo); ok {
			return &domain.InvestmentPhotoDraft{
				Kind: "sell", Currency: sale.currency, AccountCurrency: sale.accountCurrency,
				InvestmentPhotoFields: domain.InvestmentPhotoFields{Ticker: sale.rawTicker, Quantity: sale.quantity.String(), Amount: sale.proceeds.String(), Date: date, Comment: sale.comment},
			}
		}
	}
	if purchase, ok := parseInvestmentPhotoPurchase(photo); ok {
		return &domain.InvestmentPhotoDraft{
			Kind: "buy", Currency: purchase.costCurrency, AccountCurrency: purchase.accountCurrency(),
			InvestmentPhotoFields: domain.InvestmentPhotoFields{Ticker: purchase.rawTicker, Quantity: purchase.quantity.String(), Amount: purchase.cost.String(), Date: date, Comment: purchase.comment},
		}
	}
	return nil
}
