package telegram

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const receiptDebtSharePrefix = "receipt_debt:"

type undeliveredReceiptInvite struct {
	name     string
	username string
	start    string
}

func receiptInviteFor(person domain.ReceiptRecipient, start string) undeliveredReceiptInvite {
	return undeliveredReceiptInvite{name: person.Name, username: person.Username, start: start}
}

func (h *Handler) receiptPersonalButton(invite undeliveredReceiptInvite, label string) models.InlineKeyboardButton {
	if invite.username != "" && h.botUsername != "" {
		link := url.URL{Scheme: "https", Host: "t.me", Path: "/" + h.botUsername, RawQuery: url.Values{"start": {invite.start}}.Encode()}
		chat := url.URL{Scheme: "https", Host: "t.me", Path: "/" + invite.username, RawQuery: url.Values{"text": {textReceiptPersonalMessage + "\n" + link.String()}}.Encode()}
		return models.InlineKeyboardButton{Text: label, URL: chat.String()}
	}
	query := invite.start
	if token, ok := strings.CutPrefix(query, invitePrefix); ok {
		query = receiptDebtSharePrefix + token
	}
	return models.InlineKeyboardButton{Text: label, SwitchInlineQueryChosenChat: &models.SwitchInlineQueryChosenChat{Query: query, AllowUserChats: true}}
}

func (h *Handler) showFailedReceiptInvitations(ctx context.Context, b *bot.Bot, owner int64, failed []undeliveredReceiptInvite) {
	if len(failed) == 0 {
		return
	}
	var lines []string
	var rows [][]models.InlineKeyboardButton
	for i, invite := range failed {
		label := textReceiptInviteShare
		line := invite.name
		if len(failed) > 1 {
			label = fmt.Sprintf("%d. %s", i+1, truncateRunes(invite.name, 25))
			line = fmt.Sprintf("%d. %s", i+1, line)
		}
		lines = append(lines, line)
		rows = append(rows, []models.InlineKeyboardButton{h.receiptPersonalButton(invite, label)})
	}
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: owner, Text: textReceiptPersonalList + strings.Join(lines, "\n"), ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: rows}}); err != nil {
		h.logger.Warn("не удалось показать недоставленные приглашения по чеку", "error", withoutURL(err))
	}
}

func (h *Handler) receiptDebtShareCard(ctx context.Context, owner int64, token string) *models.InlineQueryResultArticle {
	if h.debts == nil || h.botUsername == "" {
		return nil
	}
	d, err := h.debts.OwnInvite(ctx, token, owner)
	if err != nil || d.InviteeID == nil {
		return nil
	}
	return inviteArticle(receiptDebtSharePrefix+token, textCardReceiptTitle, textCardReceiptDebtHint, textCardReceiptDebt, h.inviteLink(token))
}
