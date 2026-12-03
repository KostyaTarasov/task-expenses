package telegram

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"strconv"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/app/receipt"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const (
	receiptInvitePrefix = "receipt_"
	debtSharePrefix     = "share_debt:"
)

func shareButton(text, query string) models.InlineKeyboardButton {
	return models.InlineKeyboardButton{Text: text, SwitchInlineQueryChosenChat: &models.SwitchInlineQueryChosenChat{Query: query, AllowUserChats: true, AllowGroupChats: true}}
}

func (h *Handler) handleInlineQuery(ctx context.Context, b *bot.Bot, q *models.InlineQuery) {
	ctx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	results := []models.InlineQueryResult{}
	query := strings.TrimSpace(q.Query)
	var card *models.InlineQueryResultArticle
	if payload, ok := strings.CutPrefix(query, debtSharePrefix); ok {
		card = h.debtShareCard(ctx, b, q.From.ID, payload)
	} else if payload, ok := strings.CutPrefix(query, receiptDebtSharePrefix); ok {
		card = h.receiptDebtShareCard(ctx, q.From.ID, payload)
	} else {
		card = h.inviteCard(ctx, q.From.ID, query)
	}
	if card != nil {
		results = append(results, card)
	}
	if _, err := b.AnswerInlineQuery(ctx, &bot.AnswerInlineQueryParams{InlineQueryID: q.ID, Results: results, CacheTime: 1, IsPersonal: true}); err != nil {
		h.logger.Warn("не удалось ответить на inline-запрос", "error", err)
	}
}

func debtShareQuery(d domain.Debt) string {
	return fmt.Sprintf("%s%d:%d", debtSharePrefix, d.ID, d.UpdatedAt.UnixMicro())
}

func debtShareToken(botToken string, userID, id, revision int64) string {
	mac := hmac.New(sha256.New, []byte(botToken))
	_, _ = fmt.Fprintf(mac, "debt-share:v1:%d:%d:%d", userID, id, revision)
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (h *Handler) debtShareCard(ctx context.Context, b *bot.Bot, userID int64, payload string) *models.InlineQueryResultArticle {
	if h.debts == nil || h.botUsername == "" {
		return nil
	}
	idText, revisionText, _ := strings.Cut(payload, ":")
	id, idErr := strconv.ParseInt(idText, 10, 64)
	revision, revisionErr := strconv.ParseInt(revisionText, 10, 64)
	if idErr != nil || revisionErr != nil || id <= 0 {
		return nil
	}
	token := debtShareToken(b.Token(), userID, id, revision)
	d, err := h.debts.ShareUnaddressedInvite(ctx, id, userID, revision, token)
	if err != nil {
		if !errors.Is(err, domain.ErrDebtNotFound) && !errors.Is(err, domain.ErrInviteNotFound) && !errors.Is(err, domain.ErrDebtChanged) && !errors.Is(err, domain.ErrValidation) {
			h.logger.Warn("не удалось подготовить приглашение к долгу", "error", err)
		}
		return nil
	}
	return debtInviteArticle(d, invitePrefix+token, h.inviteLink(token), h.language(ctx, userID))
}

func (h *Handler) inviteCard(ctx context.Context, userID int64, query string) *models.InlineQueryResultArticle {
	if h.botUsername == "" {
		return nil
	}
	link := "https://t.me/" + h.botUsername + "?start=" + query
	lang := h.language(ctx, userID)
	switch {
	case strings.HasPrefix(query, invitePrefix) && h.debts != nil:
		d, err := h.debts.OwnInvite(ctx, strings.TrimPrefix(query, invitePrefix), userID)
		if err != nil {
			return nil
		}
		return debtInviteArticle(d, query, link, lang)
	case strings.HasPrefix(query, receiptInvitePrefix) && h.receipts != nil:
		id := strings.TrimPrefix(query, receiptInvitePrefix)
		target, generation, slot, personalized := parseReceiptInviteTarget(id)
		if personalized {
			id = target
			ctx = receipt.WithCollaborationGeneration(ctx, generation)
		}
		view, err := h.receipts.Collaboration(ctx, id, userID)
		if err != nil || !view.Owner {
			return nil
		}
		if personalized && (view.State != domain.ReceiptStateCollecting || slot >= len(view.Participants) || view.Participants[slot].Status != domain.ReceiptParticipantPending) {
			return nil
		}
		return inviteArticle(query, langText(textCardReceiptTitle, textCardReceiptTitleEN, lang), langText(textCardReceiptSend, textCardReceiptSendEN, lang), html.EscapeString(forwardedReceiptText(view, slot, lang)), link, lang)
	}
	return nil
}

func debtInviteArticle(d domain.Debt, id, link, lang string) *models.InlineQueryResultArticle {
	text := shareText(d, lang)
	return inviteArticle(id, langText(textCardDebtTitle, textCardDebtTitleEN, lang), text, langText(textCardDebt, textCardDebtEN, lang)+html.EscapeString(text), link, lang)
}

func inviteArticle(id, title, description, text, link, lang string) *models.InlineQueryResultArticle {
	return &models.InlineQueryResultArticle{
		ID: id, Title: title, Description: description,
		InputMessageContent: &models.InputTextMessageContent{MessageText: text, ParseMode: models.ParseModeHTML},
		ReplyMarkup:         models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: langText(textCardOpen, textCardOpenEN, lang), URL: link}}}},
	}
}
