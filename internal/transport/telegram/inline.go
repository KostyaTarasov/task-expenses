package telegram

import (
	"context"
	"html"
	"strings"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const receiptInvitePrefix = "receipt_"

func shareButton(text, query string) models.InlineKeyboardButton {
	return models.InlineKeyboardButton{Text: text, SwitchInlineQueryChosenChat: &models.SwitchInlineQueryChosenChat{Query: query, AllowUserChats: true, AllowGroupChats: true}}
}

func (h *Handler) handleInlineQuery(ctx context.Context, b *bot.Bot, q *models.InlineQuery) {
	results := []models.InlineQueryResult{}
	if card := h.inviteCard(ctx, q.From.ID, strings.TrimSpace(q.Query)); card != nil {
		results = append(results, card)
	}
	if _, err := b.AnswerInlineQuery(ctx, &bot.AnswerInlineQueryParams{InlineQueryID: q.ID, Results: results, CacheTime: 1, IsPersonal: true}); err != nil {
		h.logger.Warn("не удалось ответить на inline-запрос", "error", err)
	}
}

func (h *Handler) inviteCard(ctx context.Context, userID int64, query string) *models.InlineQueryResultArticle {
	if h.botUsername == "" {
		return nil
	}
	link := "https://t.me/" + h.botUsername + "?start=" + query
	switch {
	case strings.HasPrefix(query, invitePrefix) && h.debts != nil:
		d, err := h.debts.OwnInvite(ctx, strings.TrimPrefix(query, invitePrefix), userID)
		if err != nil {
			return nil
		}
		text := shareText(d)
		return inviteArticle(query, textCardDebtTitle, text, textCardDebt+html.EscapeString(text), link)
	case strings.HasPrefix(query, receiptInvitePrefix) && h.receipts != nil:
		view, err := h.receipts.Collaboration(ctx, strings.TrimPrefix(query, receiptInvitePrefix), userID)
		if err != nil || !view.Owner {
			return nil
		}
		return inviteArticle(query, textCardReceiptTitle, textCardReceiptHint, textCardReceipt, link)
	}
	return nil
}

func inviteArticle(id, title, description, text, link string) *models.InlineQueryResultArticle {
	return &models.InlineQueryResultArticle{
		ID: id, Title: title, Description: description,
		InputMessageContent: &models.InputTextMessageContent{MessageText: text, ParseMode: models.ParseModeHTML},
		ReplyMarkup:         models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: textCardOpen, URL: link}}}},
	}
}
