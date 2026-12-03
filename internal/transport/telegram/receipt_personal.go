package telegram

import (
	"context"
	"fmt"
	"html"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/receipt"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const receiptDebtSharePrefix = "receipt_debt:"

type undeliveredReceiptInvite struct {
	name     string
	username string
	start    string
	text     string
	query    string
}

func receiptInviteFor(view domain.ReceiptCollaborationView, person domain.ReceiptRecipient, lang string) undeliveredReceiptInvite {
	start := fmt.Sprintf("%s%s_%s_%s", receiptInvitePrefix, view.ReceiptID, strconv.FormatInt(view.CallbackVersion, 36), strconv.FormatInt(int64(person.Slot), 36))
	return undeliveredReceiptInvite{name: person.Name, username: person.Username, start: start, text: forwardedReceiptText(view, person.Slot, lang)}
}

func parseReceiptInviteTarget(payload string) (string, int64, int, bool) {
	parts := strings.Split(payload, "_")
	if len(parts) != 3 || !receipt.ValidID(parts[0]) {
		return "", 0, 0, false
	}
	generation, genErr := strconv.ParseInt(parts[1], 36, 64)
	slot, slotErr := strconv.ParseInt(parts[2], 36, 32)
	return parts[0], generation, int(slot), genErr == nil && slotErr == nil && slot > 0
}

func receiptDebtInviteFor(draft domain.ReceiptDraft, person domain.ReceiptRecipient, token string, debt domain.Debt, lang string) undeliveredReceiptInvite {
	return undeliveredReceiptInvite{name: person.Name, username: person.Username, start: invitePrefix + token,
		query: receiptDebtSharePrefix + token + ":" + draft.ID,
		text: receiptForwardText(draft.Collaboration.OwnerName, draft.Input.Place, draft.Input.Date,
			fmt.Sprintf(langText(textReceiptForwardShare, textReceiptForwardShareEN, lang), debtSum(debt, lang)), lang),
	}
}

func forwardedReceiptText(view domain.ReceiptCollaborationView, slot int, lang string) string {
	action := langText(textCardReceiptHint, textCardReceiptHintEN, lang)
	switch view.Mode {
	case domain.ReceiptModeEqual:
		if slot > 0 && slot < len(view.Participants) && view.Participants[slot].Amount != nil {
			action = fmt.Sprintf(langText(textReceiptForwardShare, textReceiptForwardShareEN, lang), domain.MoneyText(*view.Participants[slot].Amount, view.Input.Currency))
		}
	case domain.ReceiptModeItems:
		action = langText(textReceiptForwardItems, textReceiptForwardItemsEN, lang)
	case domain.ReceiptModeAmounts:
		action = langText(textReceiptForwardAmounts, textReceiptForwardAmountsEN, lang)
	}
	return receiptForwardText(view.PayerName, view.Input.Place, view.Input.Date, action, lang)
}

func receiptForwardText(payer, place string, date domain.Date, action, lang string) string {
	title := fmt.Sprintf(langText(textReceiptForwardDate, textReceiptForwardDateEN, lang), date.Format(langText(textReceiptDateLayout, textReceiptDateLayoutEN, lang)))
	if place != "" {
		title = fmt.Sprintf(textReceiptForwardPlace, title, place)
	}
	if payer != "" {
		title += fmt.Sprintf(langText(textReceiptForwardPayer, textReceiptForwardPayerEN, lang), payer)
	}
	return title + "\n\n" + action
}

func receiptDebtNeedsForwarding(person domain.ReceiptRecipient, debt domain.Debt) bool {
	return debt.Status == domain.DebtPending && debt.InviteeID != nil && *debt.InviteeID == person.UserID &&
		debt.InviteUntil != nil && person.UndeliveredUntil == debt.InviteUntil.UnixMicro()
}

func (h *Handler) rememberUndeliveredReceiptDebt(ctx context.Context, draft domain.ReceiptDraft, person domain.ReceiptRecipient, debt domain.Debt) {
	if draft.Collaboration.Mode != domain.ReceiptModeManual || debt.InviteUntil == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := h.receipts.RecordUndeliveredDebtInvite(ctx, draft.ID, draft.UserID, person.UserID, *debt.InviteUntil); err != nil {
		h.logger.Warn("не удалось сохранить недоставленное приглашение по чеку", "error", withoutURL(err))
	}
}

func (h *Handler) receiptPersonalButton(invite undeliveredReceiptInvite, label string) models.InlineKeyboardButton {
	query := invite.query
	if query == "" {
		query = invite.start
	}
	if app := h.panelApp(); app != "" && h.auth != nil {
		return models.InlineKeyboardButton{Text: label, WebApp: &models.WebAppInfo{URL: app + "#" + url.Values{"receipt_invite": {query}}.Encode()}}
	}
	if invite.username != "" && h.botUsername != "" {
		link := url.URL{Scheme: "https", Host: "t.me", Path: "/" + h.botUsername, RawQuery: url.Values{"start": {invite.start}}.Encode()}
		chat := url.URL{Scheme: "https", Host: "t.me", Path: "/" + invite.username, RawQuery: url.Values{"text": {invite.text + "\n\n" + link.String()}}.Encode()}
		return models.InlineKeyboardButton{Text: label, URL: chat.String()}
	}
	return receiptInlineForwardButton(query, label)
}

func receiptInlineForwardButton(query, label string) models.InlineKeyboardButton {
	return models.InlineKeyboardButton{Text: label, SwitchInlineQueryChosenChat: &models.SwitchInlineQueryChosenChat{Query: query, AllowUserChats: true}}
}

func (h *Handler) ReceiptInvitationPreparer(b *bot.Bot) func(context.Context, int64, string, bool) (string, error) {
	return func(ctx context.Context, owner int64, query string, legacy bool) (string, error) {
		lang := h.language(ctx, owner)
		var card *models.InlineQueryResultArticle
		start := query
		if payload, ok := strings.CutPrefix(query, receiptDebtSharePrefix); ok {
			token, id, found := strings.Cut(payload, ":")
			if found && receipt.ValidID(id) {
				card = h.receiptDebtShareCard(ctx, owner, payload)
				start = invitePrefix + token
			}
		} else if payload, ok := strings.CutPrefix(query, receiptInvitePrefix); ok {
			if _, _, _, valid := parseReceiptInviteTarget(payload); valid {
				card = h.inviteCard(ctx, owner, query)
			}
		}
		if card == nil {
			return "", domain.ErrReceiptNotFound
		}
		if legacy {
			button := receiptInlineForwardButton(query, langText(textReceiptInviteShare, textReceiptInviteShareEN, lang))
			link := url.URL{Scheme: "https", Host: "t.me", Path: "/" + h.botUsername, RawQuery: url.Values{"start": {start}}.Encode()}
			text := fmt.Sprintf(langText(textReceiptForwardLegacyLink, textReceiptForwardLegacyLinkEN, lang), link.String())
			if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: owner, Text: text, ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{button}}}}); err != nil {
				return "", fmt.Errorf("не удалось показать кнопку пересылки: %w", withoutURL(err))
			}
			return "", nil
		}
		prepared, err := b.SavePreparedInlineMessage(ctx, &bot.SavePreparedInlineMessageParams{
			UserID: owner, Result: card, AllowUserChats: true,
		})
		if err != nil {
			return "", fmt.Errorf("не удалось подготовить приглашение в Telegram: %w", withoutURL(err))
		}
		if prepared == nil || prepared.ID == "" {
			return "", fmt.Errorf("нет идентификатора подготовленного приглашения")
		}
		return prepared.ID, nil
	}
}

func (h *Handler) showFailedReceiptInvitations(ctx context.Context, b *bot.Bot, owner int64, failed []undeliveredReceiptInvite) bool {
	if len(failed) == 0 {
		return false
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	lang := h.language(ctx, owner)
	var lines []string
	var rows [][]models.InlineKeyboardButton
	needsCardTap := false
	for i, invite := range failed {
		label := langText(textReceiptInviteShare, textReceiptInviteShareEN, lang)
		line := invite.name
		if len(failed) > 1 {
			label = fmt.Sprintf("%d. %s", i+1, truncateRunes(invite.name, 25))
			line = fmt.Sprintf("%d. %s", i+1, line)
		}
		lines = append(lines, line)
		button := h.receiptPersonalButton(invite, label)
		needsCardTap = needsCardTap || button.SwitchInlineQueryChosenChat != nil
		rows = append(rows, []models.InlineKeyboardButton{button})
	}
	text := langText(textReceiptPersonalList, textReceiptPersonalListEN, lang) + strings.Join(lines, "\n")
	if needsCardTap {
		text += langText(textReceiptForwardTap, textReceiptForwardTapEN, lang)
	}
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: owner, Text: text, ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: rows}}); err != nil {
		h.logger.Warn("не удалось показать недоставленные приглашения по чеку", "error", withoutURL(err))
		return false
	}
	return true
}

func (h *Handler) receiptDebtShareCard(ctx context.Context, owner int64, payload string) *models.InlineQueryResultArticle {
	if h.debts == nil || h.botUsername == "" {
		return nil
	}
	lang := h.language(ctx, owner)
	token, receiptID, _ := strings.Cut(payload, ":")
	d, err := h.debts.OwnInvite(ctx, token, owner)
	if err != nil || d.InviteeID == nil {
		return nil
	}
	text := receiptForwardText(d.CreatorName, "", d.LentAt, fmt.Sprintf(langText(textReceiptForwardShare, textReceiptForwardShareEN, lang), debtSum(d, lang)), lang)
	if h.receipts != nil && receipt.ValidID(receiptID) {
		draft, err := h.receipts.Get(ctx, receiptID, owner)
		if err != nil || draft.Result == nil || draft.Collaboration == nil || !slices.ContainsFunc(draft.Result.Debts, func(saved domain.Debt) bool { return saved.ID == d.ID }) {
			return nil
		}
		text = receiptForwardText(draft.Collaboration.OwnerName, draft.Input.Place, draft.Input.Date, fmt.Sprintf(langText(textReceiptForwardShare, textReceiptForwardShareEN, lang), debtSum(d, lang)), lang)
	}
	return inviteArticle(receiptDebtSharePrefix+token, langText(textCardReceiptTitle, textCardReceiptTitleEN, lang), langText(textCardReceiptSend, textCardReceiptSendEN, lang), html.EscapeString(text), h.inviteLink(token), lang)
}
