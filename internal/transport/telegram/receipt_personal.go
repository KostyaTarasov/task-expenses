package telegram

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/app/receipt"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const receiptDebtSharePrefix = "receipt_debt:"

func receiptPersonalActionButton(view domain.ReceiptCollaborationView) models.InlineKeyboardButton {
	return models.InlineKeyboardButton{Text: buttonReceiptPersonal, CallbackData: collectionCallback(view, "personal:"+strconv.FormatInt(view.Revision, 36))}
}

func (h *Handler) receiptPersonalAction(a receiptAction) {
	view := a.view
	if view.State == domain.ReceiptStateSetup {
		if len(a.parts) != 4 || a.parts[3] != strconv.FormatInt(view.Revision, 36) || view.Mode == domain.ReceiptModeEqual {
			h.answer(a.ctx, a.b, a.q.ID, textReceiptCardChanged, true)
			return
		}
		var err error
		view, err = h.receipts.PublishCollaboration(a.request, a.id, a.q.From.ID, view.Revision)
		if err != nil {
			h.answer(a.ctx, a.b, a.q.ID, h.userError(err, a.q.From.ID), true)
			return
		}
	}
	if view.State != domain.ReceiptStateCollecting && view.State != domain.ReceiptStateCommitted {
		h.answer(a.ctx, a.b, a.q.ID, textReceiptPersonalEmpty, true)
		return
	}
	h.answer(a.ctx, a.b, a.q.ID, "", false)
	h.showReceiptPersonalList(a.request, a.b, view)
}

func (h *Handler) showReceiptPersonalList(ctx context.Context, b *bot.Bot, view domain.ReceiptCollaborationView) {
	if h.receiptPanelActive(view.OwnerID, view.ReceiptID) {
		h.forgetReceiptPick(view.OwnerID)
		h.setMainMenuButton(ctx, b, view.OwnerID)
		h.sendPickExit(ctx, b, view.OwnerID, textReceiptPersonalReady)
	}
	people, err := h.receipts.Recipients(ctx, view.ReceiptID, view.OwnerID)
	if err != nil {
		h.sendWithMenu(ctx, b, view.OwnerID, h.userError(err, view.OwnerID))
		return
	}
	if view.State == domain.ReceiptStateCommitted {
		draft, err := h.receipts.Get(ctx, view.ReceiptID, view.OwnerID)
		if err != nil {
			h.sendWithMenu(ctx, b, view.OwnerID, h.userError(err, view.OwnerID))
			return
		}
		h.showReceiptDebtShareList(ctx, b, draft, people)
		return
	}
	h.sendReceiptCollaboration(ctx, b, view.OwnerID, view.OwnerID, view)
	var pending []domain.ReceiptRecipient
	for _, person := range people {
		if person.Slot < len(view.Participants) && view.Participants[person.Slot].Status == domain.ReceiptParticipantPending {
			pending = append(pending, person)
		}
	}
	h.sendReceiptPersonalList(ctx, b, view.OwnerID, pending, func(person domain.ReceiptRecipient, label string) models.InlineKeyboardButton {
		return h.receiptPersonalButton(view.ReceiptID, person, label)
	})
}

func (h *Handler) showFailedReceiptInvitations(ctx context.Context, b *bot.Bot, view domain.ReceiptCollaborationView, failed []domain.ReceiptRecipient) {
	if len(failed) == 0 {
		return
	}
	h.sendReceiptPersonalList(ctx, b, view.OwnerID, failed, func(person domain.ReceiptRecipient, label string) models.InlineKeyboardButton {
		return h.receiptPersonalButton(view.ReceiptID, person, label)
	})
}

func (h *Handler) receiptPersonalButton(id string, person domain.ReceiptRecipient, label string) models.InlineKeyboardButton {
	if person.Username != "" && h.botUsername != "" {
		invite := url.URL{Scheme: "https", Host: "t.me", Path: "/" + h.botUsername, RawQuery: "start=" + receiptInvitePrefix + id}
		chat := url.URL{Scheme: "https", Host: "t.me", Path: "/" + person.Username, RawQuery: url.Values{"text": {textReceiptPersonalMessage + "\n" + invite.String()}}.Encode()}
		return models.InlineKeyboardButton{Text: label, URL: chat.String()}
	}
	return shareButton(label, receiptInvitePrefix+id)
}

func (h *Handler) sendReceiptPersonalList(ctx context.Context, b *bot.Bot, owner int64, people []domain.ReceiptRecipient, button func(domain.ReceiptRecipient, string) models.InlineKeyboardButton) {
	if len(people) == 0 {
		h.sendWithMenu(ctx, b, owner, textReceiptPersonalEmpty)
		return
	}
	var lines []string
	var rows [][]models.InlineKeyboardButton
	for i, person := range people {
		label := truncateRunes(person.Name, 25)
		line := person.Name
		if len(people) == 1 {
			label = textReceiptInviteShare
		} else {
			label = fmt.Sprintf("%d. %s", i+1, label)
			line = fmt.Sprintf("%d. %s", i+1, line)
		}
		lines = append(lines, line)
		rows = append(rows, []models.InlineKeyboardButton{button(person, label)})
	}
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: owner, Text: textReceiptPersonalList + strings.Join(lines, "\n"), ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: rows}}); err != nil {
		h.logger.Warn("не удалось показать личные приглашения по чеку", "error", withoutURL(err))
	}
}

func (h *Handler) showReceiptDebtShareList(ctx context.Context, b *bot.Bot, draft domain.ReceiptDraft, linked []domain.ReceiptRecipient) {
	if h.debts == nil || draft.Result == nil {
		h.sendWithMenu(ctx, b, draft.UserID, textReceiptPersonalEmpty)
		return
	}
	var people []domain.ReceiptRecipient
	queries := map[int]string{}
	for i, debt := range draft.Result.Debts {
		current, err := h.debts.DebtForInvite(ctx, debt.ID, draft.UserID)
		if err != nil || current.Status != domain.DebtPersonal && current.Status != domain.DebtPending {
			continue
		}
		if current.Amount != debt.Amount || current.Remaining != debt.Amount || current.Currency != debt.Currency {
			continue
		}
		var target int64
		for _, person := range linked {
			if person.Name == debt.Counterparty {
				target = person.UserID
				break
			}
		}
		if current.InviteeID != nil && *current.InviteeID != target {
			continue
		}
		people = append(people, domain.ReceiptRecipient{Slot: i, Name: debt.Counterparty})
		queries[i] = fmt.Sprintf("%s%s:%d:%d", receiptDebtSharePrefix, draft.ID, i, current.UpdatedAt.UnixMicro())
	}
	h.sendReceiptPersonalList(ctx, b, draft.UserID, people, func(person domain.ReceiptRecipient, label string) models.InlineKeyboardButton {
		return shareButton(label, queries[person.Slot])
	})
}

func (h *Handler) receiptDebtShareCard(ctx context.Context, b *bot.Bot, owner int64, payload string) *models.InlineQueryResultArticle {
	parts := strings.Split(payload, ":")
	if len(parts) != 3 || h.debts == nil || h.receipts == nil || h.botUsername == "" || !receipt.ValidID(parts[0]) {
		return nil
	}
	slot, slotErr := strconv.Atoi(parts[1])
	revision, revisionErr := strconv.ParseInt(parts[2], 10, 64)
	if slotErr != nil || revisionErr != nil || slot < 0 || revision <= 0 {
		return nil
	}
	draft, err := h.receipts.Get(ctx, parts[0], owner)
	if err != nil || draft.Status != domain.ReceiptStatusCommitted || draft.Result == nil || slot >= len(draft.Result.Debts) {
		return nil
	}
	expected := draft.Result.Debts[slot]
	var target *int64
	if draft.Collaboration != nil {
		for _, member := range draft.Collaboration.Members {
			if member.UserID > 0 && member.UserID != owner && member.Name == expected.Counterparty {
				target = &member.UserID
				break
			}
		}
	}
	token := debtShareToken(b.Token(), owner, expected.ID, revision)
	release := h.inviteLock(owner)
	defer release()
	d, err := h.debts.PrepareReceiptDebtInvite(ctx, owner, expected, target, revision, token)
	if err != nil {
		return nil
	}
	return debtInviteArticle(d, invitePrefix+token, h.inviteLink(token))
}
