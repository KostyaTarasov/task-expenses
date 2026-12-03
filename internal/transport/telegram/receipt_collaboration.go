package telegram

import (
	"context"
	"errors"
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

const receiptCollaborationPrefix = "rc:"
const receiptBoundPrefix = "r:"
const receiptNewCallback = "receipt:new"
const receiptListCallback = "receipt:list"
const receiptContactsStep debtStep = "receipt_contacts"

const receiptPickTTL = 30 * time.Minute

type pendingReceiptPick struct {
	view      domain.ReceiptCollaborationView
	partners  []domain.DebtPartner
	labels    []string
	requestID int32
	listing   bool
	card      bool
	until     time.Time
}

func (h *Handler) receiptListCommand(ctx context.Context, b *bot.Bot, m *models.Message) bool {
	if text := strings.TrimSpace(m.Text); text != buttonReceipts && strings.SplitN(strings.ToLower(text), "@", 2)[0] != "/receipts" {
		return false
	}
	h.clearPending(m.From.ID)
	h.sendReceiptList(ctx, b, m.Chat.ID, m.From.ID)
	return true
}

func (h *Handler) handleReceiptListCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) bool {
	if q.Data != receiptListCallback {
		return false
	}
	h.answer(ctx, b, q.ID, "", false)
	if q.Message.Message == nil || q.Message.Message.Chat.Type != models.ChatTypePrivate {
		return true
	}
	h.clearPending(q.From.ID)
	h.sendReceiptList(ctx, b, q.From.ID, q.From.ID)
	return true
}

func (h *Handler) sendReceiptList(ctx context.Context, b *bot.Bot, chatID, userID int64) {
	if h.receipts == nil {
		h.sendWithMenu(ctx, b, chatID, textReceiptListUnavailable)
		return
	}
	requestCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	views, err := h.receipts.ListCollaborations(requestCtx, userID)
	if err != nil {
		h.sendWithMenu(ctx, b, chatID, textReceiptListFailed)
		return
	}
	text := textReceiptListEmpty
	if len(views) > 0 {
		text = textReceiptListOpen
	}
	rows := make([][]models.InlineKeyboardButton, 0, len(views)+1)
	for _, view := range views {
		open := receiptOpenButton(view)
		if view.Owner && view.State == domain.ReceiptStateSetup {
			if editor, err := h.receiptEditorButton(view.ReceiptID); err == nil {
				editor.Text = open.Text
				open = editor
			}
		}
		rows = append(rows, []models.InlineKeyboardButton{open})
	}
	newReceipt, err := h.receiptEditorButton("new")
	if err != nil {
		newReceipt.CallbackData = receiptNewCallback
	}
	newReceipt.Text = buttonReceiptListNew
	rows = append(rows, []models.InlineKeyboardButton{newReceipt})
	if _, err := b.SendMessage(requestCtx, &bot.SendMessageParams{ChatID: chatID, Text: text, ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: rows}}); err != nil {
		h.logger.Warn("не удалось показать совместные чеки", "error", err)
	}
}

func receiptOpenButton(view domain.ReceiptCollaborationView) models.InlineKeyboardButton {
	title := receiptCardTitle(view)
	if view.PayerName != "" {
		title += " · " + view.PayerName
	}
	return models.InlineKeyboardButton{Text: title, CallbackData: collectionCallback(view, "open")}
}

func (h *Handler) showPendingReceiptsOnStart(ctx context.Context, b *bot.Bot, chatID, userID int64) {
	if h.receipts == nil || h.auth == nil || h.panelApp() == "" || chatID != userID {
		return
	}
	views, err := h.receipts.ListCollaborations(ctx, userID)
	if err != nil {
		h.logger.Warn("не удалось проверить чеки после запуска бота", "error", err, "user_id", userID)
		return
	}
	pending := views[:0]
	for _, view := range views {
		if view.Owner || view.State != domain.ReceiptStateCollecting || view.SelfSlot <= 0 || view.SelfSlot >= len(view.Participants) {
			continue
		}
		person := view.Participants[view.SelfSlot]
		if person.Notified && person.Status == domain.ReceiptParticipantPending {
			pending = append(pending, view)
		}
	}
	if len(pending) == 0 {
		return
	}
	if len(pending) == 1 {
		h.sendReceiptCollaboration(ctx, b, chatID, userID, pending[0])
		return
	}
	rows := make([][]models.InlineKeyboardButton, 0, len(pending))
	for _, view := range pending {
		rows = append(rows, []models.InlineKeyboardButton{receiptOpenButton(view)})
	}
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: textReceiptPendingOnStart, ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: rows}}); err != nil {
		h.logger.Warn("не удалось показать приглашения в чеки", "error", withoutURL(err))
	}
}

func (h *Handler) handleNewReceiptCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) bool {
	if q.Data != receiptNewCallback {
		return false
	}
	h.answer(ctx, b, q.ID, "", false)
	if q.Message.Message == nil || q.Message.Message.Chat.Type != models.ChatTypePrivate {
		return true
	}
	h.createReceiptDraft(ctx, b, &models.Message{From: &q.From, Chat: q.Message.Message.Chat}, nil, 0, false)
	return true
}

func receiptCallback(id, action string) string { return receiptCollaborationPrefix + id + ":" + action }

func collectionCallback(view domain.ReceiptCollaborationView, action string) string {
	if action == "send" {
		action = "s:" + strconv.FormatInt(view.Revision, 36)
	}
	if strings.HasPrefix(action, "add:") {
		id, err := strconv.ParseInt(strings.TrimPrefix(action, "add:"), 10, 64)
		if err != nil {
			return ""
		}
		action = "a:" + strconv.FormatInt(id, 36)
	}
	return receiptBoundPrefix + view.ReceiptID + ":" + strconv.FormatInt(view.CallbackVersion, 36) + ":" + action
}

func (h *Handler) receiptApp(id string) string {
	app := h.panelApp()
	if app == "" {
		return ""
	}
	return app + "?" + url.Values{"receipt": {id}}.Encode()
}

func (h *Handler) receiptEditorButton(id string) (models.InlineKeyboardButton, error) {
	if app := h.receiptApp(id); app != "" && h.auth != nil {
		return models.InlineKeyboardButton{WebApp: &models.WebAppInfo{URL: app}}, nil
	}
	return models.InlineKeyboardButton{}, fmt.Errorf("редактор чеков пока недоступен")
}

func (h *Handler) sendReceiptModes(ctx context.Context, b *bot.Bot, m *models.Message, draft domain.ReceiptDraft, promptID int, text string) {
	editor, err := h.receiptEditorButton(draft.ID)
	if err != nil {
		h.sendReceiptDraftMessage(ctx, b, m.Chat.ID, promptID, textReceiptDraftEditorFailed, nil)
		return
	}
	editor.Text = buttonReceiptManual
	revision := strconv.FormatInt(draft.Revision, 36)
	rows := [][]models.InlineKeyboardButton{
		{{Text: buttonReceiptModeEqual, CallbackData: receiptCallback(draft.ID, "mode:equal:"+revision)}},
		{{Text: buttonReceiptModeAmounts, CallbackData: receiptCallback(draft.ID, "mode:amounts:"+revision)}},
		{{Text: buttonReceiptModeItems, CallbackData: receiptCallback(draft.ID, "mode:items:"+revision)}},
		{editor},
	}
	h.sendReceiptDraftMessage(ctx, b, m.Chat.ID, promptID, text+textReceiptDraftModes, rows)
}

func (h *Handler) sendReceiptModeKeyboard(ctx context.Context, b *bot.Bot, userID int64, draft domain.ReceiptDraft, text string, fromPhoto bool) {
	manual := models.KeyboardButton{Text: buttonReceiptManual}
	if app := h.receiptAppToken(userID, draft.ID); app != "" {
		manual.WebApp = &models.WebAppInfo{URL: app}
	}
	keyboard := models.ReplyKeyboardMarkup{
		Keyboard: [][]models.KeyboardButton{
			{{Text: buttonReceiptModeEqual}},
			{{Text: buttonReceiptModeAmounts}},
			{{Text: buttonReceiptModeItems}},
			{manual},
			{{Text: buttonBack}},
		},
		ResizeKeyboard: true,
		IsPersistent:   true,
	}
	h.setReceiptModeStep(userID, draft, fromPhoto)
	h.sendDebtKeyboard(ctx, b, userID, text, keyboard)
}

func (h *Handler) receiptAppToken(userID int64, id string) string {
	app := h.receiptApp(id)
	if app == "" || h.auth == nil {
		return app
	}
	if token := h.auth.PanelToken(userID); token != "" {
		app += "&t=" + url.QueryEscape(token)
	}
	return app
}

func (h *Handler) receiptModesInput(ctx context.Context, b *bot.Bot, m *models.Message) bool {
	if h.receipts == nil || m.Chat.Type != models.ChatTypePrivate || h.peekDebtStep(m.From.ID) != debtStepReceiptModes {
		return false
	}
	lang := h.language(ctx, m.From.ID)
	text := strings.TrimSpace(m.Text)
	var mode string
	switch text {
	case buttonReceiptModeEqual:
		mode = domain.ReceiptModeEqual
	case buttonReceiptModeAmounts:
		mode = domain.ReceiptModeAmounts
	case buttonReceiptModeItems:
		mode = domain.ReceiptModeItems
	case buttonBack, buttonReceiptManual:
	default:
		return false
	}
	pending := h.takeDebtPending(m.From.ID)
	if pending.step != debtStepReceiptModes {
		h.sendWithMenu(ctx, b, m.Chat.ID, textReceiptModesExpired)
		return true
	}
	if text == buttonBack {
		if pending.fromPhoto {
			h.sendWithMenu(ctx, b, m.Chat.ID, textBack)
		} else {
			h.sendDebtKeyboard(ctx, b, m.Chat.ID, buttonDebts, h.debtsMenuKeyboard(m.From.ID, lang))
		}
		return true
	}
	if text == buttonReceiptManual {
		h.sendWithMenu(ctx, b, m.Chat.ID, textReceiptDraftReady)
		h.sendReceiptEditor(ctx, b, m, pending.receiptID, textReceiptManualOpen)
		return true
	}
	requestCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	view, err := h.receipts.StartCollaboration(requestCtx, pending.receiptID, m.From.ID, pending.revision, mode)
	if err != nil {
		h.sendWithMenu(ctx, b, m.Chat.ID, h.userError(err, m.From.ID, lang))
		return true
	}
	h.showReceiptCollaboration(requestCtx, b, m.Chat.ID, m.From.ID, view)
	return true
}

func (h *Handler) showReceiptCollaboration(ctx context.Context, b *bot.Bot, chatID, userID int64, view domain.ReceiptCollaborationView) {
	pick, ok := h.prepareReceiptCardPanel(ctx, b, userID, view)
	if ok {
		h.sendReceiptCardPanel(ctx, b, chatID, pick)
	}
	if view.Owner && chatID == userID {
		h.updateReceiptOwnerCard(ctx, b, view.ReceiptID, userID, true)
	} else {
		h.sendReceiptCollaboration(ctx, b, chatID, userID, view)
	}
}

func (h *Handler) startEqualReceipt(ctx context.Context, b *bot.Bot, m *models.Message) {
	if h.receipts == nil || h.auth == nil || h.panelApp() == "" {
		h.sendWithMenu(ctx, b, m.Chat.ID, textReceiptDraftUnavailable)
		return
	}
	requestCtx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	lang := h.language(ctx, m.From.ID)
	if err := h.service.UpsertUser(requestCtx, m.From.ID, fullName(m.From.FirstName, m.From.LastName)); err != nil {
		h.sendWithMenu(ctx, b, m.Chat.ID, textUnavailable)
		return
	}
	draft, err := h.receipts.Create(requestCtx, m.From.ID, h.emptyReceiptInput())
	if err != nil {
		h.sendWithMenu(ctx, b, m.Chat.ID, h.userError(err, m.From.ID, lang))
		return
	}
	view, err := h.receipts.StartCollaboration(requestCtx, draft.ID, m.From.ID, draft.Revision, domain.ReceiptModeEqual)
	if err != nil {
		h.sendWithMenu(ctx, b, m.Chat.ID, h.userError(err, m.From.ID, lang))
		return
	}
	h.showReceiptCollaboration(requestCtx, b, m.Chat.ID, m.From.ID, view)
}

func (h *Handler) sendReceiptDraftMessage(ctx context.Context, b *bot.Bot, chatID int64, promptID int, text string, rows [][]models.InlineKeyboardButton) {
	if promptID > 0 {
		buttons := rows
		if buttons == nil {
			buttons = [][]models.InlineKeyboardButton{}
		}
		_, err := b.EditMessageText(ctx, &bot.EditMessageTextParams{ChatID: chatID, MessageID: promptID, Text: text, ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: buttons}})
		if err == nil {
			return
		}
		h.logger.Warn("не удалось обновить сообщение о черновике чека", "error", err)
	}
	if rows == nil {
		h.sendWithMenu(ctx, b, chatID, text)
		return
	}
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: text, ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: rows}}); err != nil {
		h.logger.Warn("не удалось предложить способ разделения чека", "error", err)
	}
}

func (h *Handler) receiptCollaborationResult(ctx context.Context, b *bot.Bot, m *models.Message, id string, slot int) bool {
	view, err := h.receipts.Collaboration(ctx, id, m.From.ID)
	if err != nil || slot != 0 && view.SelfSlot != slot {
		return false
	}
	if err := h.service.UpsertUser(ctx, m.From.ID, fullName(m.From.FirstName, m.From.LastName)); err != nil {
		h.sendWithMenu(ctx, b, m.Chat.ID, textUnavailable)
		return true
	}
	if err := h.receipts.RecordParticipantOpen(ctx, id, m.From.ID); err != nil {
		h.logger.Warn("не удалось учесть открытие совместного чека", "error", err)
	}
	h.showReceiptCollaboration(ctx, b, m.Chat.ID, m.From.ID, view)
	return true
}

func (h *Handler) sendReceiptCollaboration(ctx context.Context, b *bot.Bot, chatID, userID int64, view domain.ReceiptCollaborationView) {
	if view.Owner && chatID == userID {
		h.updateReceiptOwnerCard(ctx, b, view.ReceiptID, userID, false)
		return
	}
	if _, err := h.renderReceiptCard(ctx, b, chatID, userID, view, 0); err != nil {
		h.logger.Warn("не удалось открыть совместный чек", "error", withoutURL(err))
	}
}

func (h *Handler) updateReceiptOwnerCard(ctx context.Context, b *bot.Bot, id string, owner int64, fresh bool) bool {
	cardCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	shown := false
	if err := h.receipts.UpdateOwnerMessage(cardCtx, id, owner, func(ctx context.Context, messageID int) (int, error) {
		view, err := h.receipts.Collaboration(ctx, id, owner)
		if errors.Is(err, domain.ErrReceiptNotFound) && messageID > 0 {
			draft, getErr := h.receipts.Get(ctx, id, owner)
			if getErr == nil && draft.Collaboration == nil {
				editor, buttonErr := h.receiptEditorButton(id)
				if buttonErr != nil {
					return messageID, buttonErr
				}
				return updateReceiptMessage(ctx, b, owner, messageID, textReceiptOwnerCancelled, "", [][]models.InlineKeyboardButton{{editor}})
			}
		}
		if err != nil {
			return messageID, err
		}
		if !view.Owner {
			return messageID, domain.ErrReceiptNotFound
		}
		if fresh {
			messageID = 0
		}
		renderedID, err := h.renderReceiptCard(ctx, b, owner, owner, view, messageID)
		shown = err == nil
		return renderedID, err
	}); err != nil {
		h.logger.Warn("не удалось обновить карточку плательщика", "error", withoutURL(err))
	}
	return shown
}

func (h *Handler) ReceiptOwnerUpdater(b *bot.Bot) func(context.Context, int64, string) {
	return func(ctx context.Context, owner int64, id string) { h.updateReceiptOwnerCard(ctx, b, id, owner, false) }
}

func (h *Handler) ReceiptDeletedNotifier(b *bot.Bot) func(context.Context, int64) {
	return func(ctx context.Context, owner int64) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		h.sendPickExit(ctx, b, owner, textReceiptDeleted)
	}
}

func (h *Handler) renderReceiptCard(ctx context.Context, b *bot.Bot, chatID, userID int64, view domain.ReceiptCollaborationView, messageID int) (int, error) {
	if view.Owner && view.State == domain.ReceiptStateCommitted {
		draft, err := h.receipts.Get(ctx, view.ReceiptID, userID)
		if err != nil {
			return messageID, err
		}
		return h.renderSharedReceiptDebts(ctx, b, chatID, userID, draft, messageID)
	}
	editor, err := h.receiptEditorButton(view.ReceiptID)
	if err != nil {
		return messageID, err
	}
	text := html.EscapeString(receiptCardTitle(view))
	if view.Owner && view.Mode == domain.ReceiptModeManual && view.State == domain.ReceiptStateSetup {
		preview, previewErr := h.receipts.Preview(ctx, view.ReceiptID, userID, view.Revision)
		editor.Text = buttonReceiptCardEdit
		editor.Style = "primary"
		text += "\n" + buttonReceiptManual
		if previewErr == nil {
			for i, share := range preview.Shares {
				name := share.Name
				if i == 0 {
					name = textReceiptCardMyShare
				}
				text += "\n• " + html.EscapeString(name) + " — " + html.EscapeString(domain.MoneyText(share.Amount, view.Input.Currency))
			}
			text += textReceiptManualReview
			return updateReceiptMessage(ctx, b, chatID, messageID, text, models.ParseModeHTML, [][]models.InlineKeyboardButton{{editor}})
		}
		for _, name := range view.Input.Participants[1:] {
			text += "\n• " + html.EscapeString(name)
		}
		return updateReceiptMessage(ctx, b, chatID, messageID, text+textReceiptManualPeople, models.ParseModeHTML, [][]models.InlineKeyboardButton{{editor}})
	}
	if !view.Owner && view.PayerName != "" {
		text += textReceiptCardPayer + html.EscapeString(view.PayerName)
	}
	var rows [][]models.InlineKeyboardButton
	if !view.Owner {
		editor.Text = buttonReceiptCardChoose
		if view.Mode == domain.ReceiptModeEqual && view.State == domain.ReceiptStateCollecting {
			participant := view.Participants[view.SelfSlot]
			switch participant.Status {
			case domain.ReceiptParticipantPending:
				if participant.Amount != nil {
					text += "\n" + fmt.Sprintf(textReceiptInviteEqual, html.EscapeString(domain.MoneyText(*participant.Amount, view.Input.Currency)))
				}
				text += textReceiptEqualParticipantPending
				rows = append(rows,
					[]models.InlineKeyboardButton{{Style: "success", Text: buttonReceiptEqualAccept, CallbackData: collectionCallback(view, "eqyes")}},
					[]models.InlineKeyboardButton{{Style: "danger", Text: buttonReceiptEqualDecline, CallbackData: collectionCallback(view, "eqno")}},
				)
			case domain.ReceiptParticipantDeclined:
				text += textReceiptEqualParticipantDeclined
			default:
				text += textReceiptEqualParticipantAccepted
			}
			editor.Text = buttonReceiptCardView
		} else if view.Mode != domain.ReceiptModeEqual && view.State == domain.ReceiptStateCollecting {
			editor.Style = "primary"
			text += textReceiptCardGuestDebt
		}
		if view.State == domain.ReceiptStateCommitted {
			switch view.Participants[view.SelfSlot].Status {
			case domain.ReceiptParticipantPending:
				text += textReceiptFinalNoAnswer
			case domain.ReceiptParticipantDeclined:
				text += textReceiptEqualFinalDeclined
			default:
				text += textReceiptCardGuestDone
			}
			editor.Text = buttonReceiptCardViewOwn
		}
		rows = append(rows, []models.InlineKeyboardButton{editor})
	} else {
		switch view.Mode {
		case domain.ReceiptModeEqual:
			text += "\n" + buttonReceiptModeEqual
		case domain.ReceiptModeItems:
			text += "\n" + buttonReceiptModeItems
		case domain.ReceiptModeAmounts:
			text += "\n" + buttonReceiptModeAmounts
		}
		people, peopleErr := h.receipts.Recipients(ctx, view.ReceiptID, userID)
		if peopleErr != nil {
			return messageID, peopleErr
		}
		bySlot := map[int]domain.ReceiptRecipient{}
		unsent, waiting := view.PendingInvites, 0
		var forwardingRows [][]models.InlineKeyboardButton
		needsCardTap := false
		for _, person := range people {
			bySlot[person.Slot] = person
		}
		for _, participant := range view.Participants {
			status := textReceiptCardNotSent
			switch participant.InvitationDelivery {
			case domain.ReceiptInvitationSent:
				status = textReceiptCardNoAnswer
				if view.State == domain.ReceiptStateCollecting {
					status = textReceiptCardWaiting
				}
			case domain.ReceiptInvitationFailed:
				status = textReceiptCardNotDelivered
			default:
				if participant.Notified {
					status = textReceiptCardDeliveryUnknown
				}
			}
			switch participant.Status {
			case domain.ReceiptParticipantSubmitted:
				status = textReceiptCardAnswered
				if view.Mode == domain.ReceiptModeEqual {
					status = textReceiptEqualOwnerConfirmed
				}
			case domain.ReceiptParticipantDeclined:
				status = textReceiptEqualOwnerDeclinedStatus
			}
			name := html.EscapeString(participant.Name)
			if participant.Slot == view.SelfSlot {
				name, status = textReceiptCardYou, textReceiptCardYouPaid
			} else if person, ok := bySlot[participant.Slot]; ok {
				name = fmt.Sprintf(`<a href="tg://user?id=%d">%s</a>`, person.UserID, name)
				if view.State == domain.ReceiptStateCollecting && participant.Status == domain.ReceiptParticipantPending {
					switch participant.InvitationDelivery {
					case domain.ReceiptInvitationSent:
						waiting++
					case domain.ReceiptInvitationFailed:
						label := fmt.Sprintf(buttonReceiptRestoreInvite, truncateRunes(person.Name, 18))
						button := h.receiptPersonalButton(receiptInviteFor(view, person), label)
						needsCardTap = needsCardTap || button.SwitchInlineQueryChosenChat != nil
						forwardingRows = append(forwardingRows, []models.InlineKeyboardButton{button})
					}
				}
			}
			if participant.Amount != nil && (view.State != domain.ReceiptStateSetup || view.Mode == domain.ReceiptModeEqual && view.Total > 0 && len(view.Participants) > 1) {
				name += " · " + html.EscapeString(domain.MoneyText(*participant.Amount, view.Input.Currency))
			}
			text += "\n• " + name + " — " + status
		}
		switch view.State {
		case domain.ReceiptStateSetup:
			switch {
			case view.SetupIssue != "":
				text += fmt.Sprintf(textReceiptCardNeedsEdit, html.EscapeString(view.SetupIssue))
				editor.Text, editor.Style = buttonReceiptCardEdit, "primary"
				rows = append(rows, []models.InlineKeyboardButton{editor})
			case unsent == 0:
				text += textReceiptCardNeedsPeople
			default:
				text += textReceiptCardSetup
				switch view.Mode {
				case domain.ReceiptModeEqual:
					text += textReceiptEqualSendHint
				case domain.ReceiptModeItems:
					text += textReceiptItemsSendHint
				case domain.ReceiptModeAmounts:
					text += textReceiptAmountsSendHint
				}
				rows = append(rows, []models.InlineKeyboardButton{{Style: "success", Text: buttonReceiptSend, CallbackData: collectionCallback(view, "send")}})
			}
		case domain.ReceiptStateCollecting:
			if view.Mode == domain.ReceiptModeEqual {
				answered := 0
				for _, participant := range view.Participants {
					if participant.Slot > 0 && participant.Status != domain.ReceiptParticipantPending {
						answered++
					}
				}
				text += fmt.Sprintf(textReceiptEqualProgress, answered, len(view.Participants)-1)
			} else {
				text += textReceiptCardOwnerDebts
			}
			editor.Text = buttonReceiptCardAnswers
			rows = append(rows, []models.InlineKeyboardButton{editor})
			if unsent > 0 {
				rows = append(rows, []models.InlineKeyboardButton{{Text: fmt.Sprintf(buttonReceiptCardInviteMore, unsent), CallbackData: collectionCallback(view, "send")}})
			}
			if waiting > 0 {
				rows = append(rows, []models.InlineKeyboardButton{{Text: buttonReceiptCardRemind, CallbackData: collectionCallback(view, "resends")}})
			}
			rows = append(rows, forwardingRows...)
			if needsCardTap {
				text += textReceiptForwardTap
			}
		case domain.ReceiptStateExpired:
			text += textReceiptCardExpired
			editor.Text = buttonReceiptExpiryReminder
			rows = append(rows, []models.InlineKeyboardButton{editor})
		default:
			text += textReceiptCardAutomatic
			editor.Text = buttonReceiptCardOpen
			rows = append(rows, []models.InlineKeyboardButton{editor})
		}
	}
	return updateReceiptMessage(ctx, b, chatID, messageID, text, models.ParseModeHTML, rows)
}

func receiptCardTitle(view domain.ReceiptCollaborationView) string {
	title := fmt.Sprintf(textReceiptTitle, domain.MoneyText(view.Total, view.Input.Currency), view.Input.Date.Format("02.01.2006"))
	if view.Input.Place != "" {
		return fmt.Sprintf(textReceiptTitlePlace, title, view.Input.Place)
	}
	return title
}

func updateReceiptMessage(ctx context.Context, b *bot.Bot, chatID int64, messageID int, text string, mode models.ParseMode, rows [][]models.InlineKeyboardButton) (int, error) {
	if rows == nil {
		rows = [][]models.InlineKeyboardButton{}
	}
	markup := models.InlineKeyboardMarkup{InlineKeyboard: rows}
	if messageID > 0 {
		_, err := b.EditMessageText(ctx, &bot.EditMessageTextParams{ChatID: chatID, MessageID: messageID, Text: text, ParseMode: mode, ReplyMarkup: markup})
		if err == nil || isNotModifiedError(err) {
			return messageID, nil
		}
		if !strings.Contains(err.Error(), "message to edit not found") && !strings.Contains(err.Error(), "message can't be edited") {
			return messageID, err
		}
	}
	sent, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: text, ParseMode: mode, ReplyMarkup: markup})
	if err != nil {
		return messageID, err
	}
	return sent.ID, nil
}

func (h *Handler) handleReceiptCollaborationCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) bool {
	bound := strings.HasPrefix(q.Data, receiptBoundPrefix)
	if !bound && !strings.HasPrefix(q.Data, receiptCollaborationPrefix) {
		return false
	}
	lang := h.language(ctx, q.From.ID)
	parts := strings.Split(q.Data, ":")
	var generation int64
	if bound {
		var problem string
		if parts, generation, problem = boundReceiptParts(parts); problem != "" {
			h.answer(ctx, b, q.ID, problem, true)
			return true
		}
	}
	if h.receipts == nil || len(parts) < 3 || !receipt.ValidID(parts[1]) || q.Message.Message == nil || q.Message.Message.Chat.Type != models.ChatTypePrivate || q.Message.Message.Chat.ID != q.From.ID {
		h.answer(ctx, b, q.ID, textReceiptCallbackPrivate, true)
		return true
	}
	requestCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	id, action := parts[1], parts[2]
	var view domain.ReceiptCollaborationView
	var err error
	if action == "mode" && len(parts) == 5 {
		revision, parseErr := strconv.ParseInt(parts[4], 36, 64)
		if parseErr != nil {
			h.answer(ctx, b, q.ID, textReceiptModeStale, true)
			return true
		}
		view, err = h.receipts.StartCollaboration(requestCtx, id, q.From.ID, revision, parts[3])
	} else {
		view, err = h.receipts.Collaboration(requestCtx, id, q.From.ID)
	}
	if err != nil {
		h.answer(ctx, b, q.ID, h.userError(err, q.From.ID, lang), true)
		return true
	}
	if bound && generation != view.CallbackVersion || !bound && action != "mode" && action != "open" {
		h.answer(ctx, b, q.ID, textReceiptCallbackStale, true)
		return true
	}
	requestCtx = receipt.WithCollaborationGeneration(requestCtx, view.CallbackVersion)
	if action != "open" && action != "eqyes" && action != "eqno" && !view.Owner {
		h.answer(ctx, b, q.ID, textReceiptCallbackOwner, true)
		return true
	}
	switch action {
	case "mode":
		h.answer(ctx, b, q.ID, "", false)
		h.showReceiptCollaboration(requestCtx, b, q.From.ID, q.From.ID, view)
	case "open":
		h.answer(ctx, b, q.ID, "", false)
		h.showReceiptCollaboration(requestCtx, b, q.From.ID, q.From.ID, view)
	case "debt", "forward":
		h.receiptDebtAction(receiptAction{ctx: ctx, request: requestCtx, b: b, q: q, id: id, action: action, parts: parts, view: view, lang: lang})
	case "eq":
		h.answer(ctx, b, q.ID, "", false)
		h.showReceiptCollaboration(requestCtx, b, q.From.ID, q.From.ID, view)
	case "eqyes", "eqno":
		h.receiptEqualResponseAction(receiptAction{ctx: ctx, request: requestCtx, b: b, q: q, id: id, action: action, view: view, lang: lang})
	case "debtall":
		if view.State != domain.ReceiptStateCommitted {
			h.answer(ctx, b, q.ID, textReceiptSharePending, true)
			return true
		}
		h.answer(ctx, b, q.ID, "", false)
		h.sendAllSharedReceiptDebts(requestCtx, b, q.From.ID, id)
	case "recent":
		h.answer(ctx, b, q.ID, "", false)
		h.receiptRecentPartners(requestCtx, b, q.From.ID, view, h.receiptPanelActive(q.From.ID, id))
	case "contacts":
		h.receiptContactsAction(receiptAction{ctx: ctx, request: requestCtx, b: b, q: q, id: id, action: action, parts: parts, view: view, lang: lang})
	case "add":
		h.receiptAddAction(receiptAction{ctx: ctx, request: requestCtx, b: b, q: q, id: id, action: action, parts: parts, view: view, lang: lang})
	case "send", "eqok":
		h.receiptSendAction(receiptAction{ctx: ctx, request: requestCtx, b: b, q: q, id: id, action: action, parts: parts, view: view, lang: lang})
	case "resend":
		h.receiptResendAction(receiptAction{ctx: ctx, request: requestCtx, b: b, q: q, id: id, action: action, parts: parts, view: view, lang: lang})
	case "resends":
		h.receiptResendsAction(receiptAction{ctx: ctx, request: requestCtx, b: b, q: q, id: id, action: action, parts: parts, view: view, lang: lang})
	default:
		h.answer(ctx, b, q.ID, textReceiptOpenCurrent, true)
	}
	return true
}

type receiptAction struct {
	ctx     context.Context
	request context.Context
	b       *bot.Bot
	q       *models.CallbackQuery
	id      string
	action  string
	parts   []string
	view    domain.ReceiptCollaborationView
	lang    string
}

func boundReceiptParts(parts []string) ([]string, int64, string) {
	if len(parts) < 4 {
		return nil, 0, "Кнопка устарела. Открой /receipts."
	}
	generation, err := strconv.ParseInt(parts[2], 36, 64)
	if err != nil {
		return nil, 0, "Кнопка устарела. Открой /receipts."
	}
	parts = append(parts[:2], parts[3:]...)
	if parts[2] == "s" {
		parts[2] = "send"
	}
	if parts[2] == "mode" {
		return nil, 0, "Кнопка устарела."
	}
	if parts[2] == "a" && len(parts) == 4 {
		id, err := strconv.ParseInt(parts[3], 36, 64)
		if err != nil {
			return nil, 0, "Кнопка устарела."
		}
		parts[2], parts[3] = "add", strconv.FormatInt(id, 10)
	}
	return parts, generation, ""
}

func (h *Handler) receiptDebtAction(a receiptAction) {
	ctx, requestCtx, b, q, id, parts, view := a.ctx, a.request, a.b, a.q, a.id, a.parts, a.view
	if len(parts) != 4 || view.State != domain.ReceiptStateCommitted {
		h.answer(ctx, b, q.ID, textReceiptDebtNotFinished, true)
		return
	}
	slot, parseErr := strconv.Atoi(parts[3])
	if parseErr != nil || slot <= 0 {
		h.answer(ctx, b, q.ID, textReceiptParticipantUnavailable, true)
		return
	}
	h.answer(ctx, b, q.ID, "", false)
	h.sendSharedReceiptDebt(requestCtx, b, q.From.ID, id, slot, a.action == "forward")
}

func (h *Handler) receiptEqualResponseAction(a receiptAction) {
	ctx, requestCtx, b, q, id, action, view, lang := a.ctx, a.request, a.b, a.q, a.id, a.action, a.view, a.lang
	if view.Mode != domain.ReceiptModeEqual || view.State != domain.ReceiptStateCollecting || view.Owner {
		h.answer(ctx, b, q.ID, textReceiptEqualUnauthorized, true)
		return
	}
	accepted := action == "eqyes"
	updated, err := h.receipts.RespondEqualCollaboration(requestCtx, id, q.From.ID, view.SelfVersion, accepted)
	if err != nil {
		h.answer(ctx, b, q.ID, h.userError(err, q.From.ID, lang), true)
		return
	}
	participant := updated.Participants[updated.SelfSlot]
	amount := domain.Money(0)
	if participant.Amount != nil {
		amount = *participant.Amount
	}
	title := receiptCardTitle(updated)
	ownerNotificationFailed := false
	notice := fmt.Sprintf(textReceiptEqualOwnerDeclined, title, participant.Name)
	if accepted {
		notice = fmt.Sprintf(textReceiptEqualOwnerAccepted, title, participant.Name, domain.MoneyText(amount, updated.Input.Currency))
		h.answer(ctx, b, q.ID, textReceiptEqualAcceptedAlert, false)
	} else {
		h.answer(ctx, b, q.ID, textReceiptEqualDeclinedAlert, false)
	}
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: updated.OwnerID, Text: notice}); err != nil {
		h.logger.Warn("не удалось уведомить плательщика об ответе на долю чека", "error", err)
		ownerNotificationFailed = true
	}
	h.updateReceiptOwnerCard(requestCtx, b, id, updated.OwnerID, false)
	if accepted {
		text := fmt.Sprintf(textReceiptEqualAccepted, title, domain.MoneyText(amount, updated.Input.Currency))
		if ownerNotificationFailed {
			text += textReceiptEqualAcceptedUndelivered
		}
		h.sendWithMenu(ctx, b, q.From.ID, text+textReceiptTrackOwnExpenses)
	} else {
		text := textReceiptEqualDeclined
		if ownerNotificationFailed {
			text = textReceiptEqualDeclinedUndelivered
		}
		h.sendWithMenu(ctx, b, q.From.ID, fmt.Sprintf(text, title))
	}
}

func (h *Handler) receiptAddAction(a receiptAction) {
	ctx, requestCtx, b, q, id, parts, view, lang := a.ctx, a.request, a.b, a.q, a.id, a.parts, a.view, a.lang
	var err error
	if len(parts) != 4 {
		h.answer(ctx, b, q.ID, "Выбор устарел.", true)
		return
	}
	partnerID, parseErr := strconv.ParseInt(parts[3], 10, 64)
	if parseErr != nil || h.debts == nil {
		h.answer(ctx, b, q.ID, "Выбери человека из контактов.", true)
		return
	}
	partners, listErr := h.debts.RecentPartners(requestCtx, q.From.ID)
	if listErr != nil {
		h.answer(ctx, b, q.ID, textReceiptRecentLoadFailed, true)
		return
	}
	found := false
	for _, partner := range partners {
		if partner.UserID != partnerID {
			continue
		}
		found = true
		name := partner.Name
		if name == "" {
			name = partner.Label
		}
		view, err = h.receipts.AddCollaborationParticipant(requestCtx, id, q.From.ID, view.Revision, partnerID, name)
		break
	}
	if !found {
		h.answer(ctx, b, q.ID, "Этого человека больше нет среди недавних. Выбери его из контактов.", true)
		return
	}
	if err != nil {
		h.answer(ctx, b, q.ID, h.userError(err, q.From.ID, lang), true)
		return
	}
	h.answer(ctx, b, q.ID, textReceiptParticipantAdded, false)
	h.showReceiptCollaboration(requestCtx, b, q.From.ID, q.From.ID, view)
}

func (h *Handler) receiptSendAction(a receiptAction) {
	ctx, requestCtx, b, q, id, parts, view, lang := a.ctx, a.request, a.b, a.q, a.id, a.parts, a.view, a.lang
	if a.action == "eqok" && (view.Mode != domain.ReceiptModeEqual || view.State != domain.ReceiptStateSetup) {
		h.answer(requestCtx, b, q.ID, textReceiptCardChanged, false)
		h.showReceiptCollaboration(requestCtx, b, q.From.ID, q.From.ID, view)
		return
	}
	if view.State == domain.ReceiptStateCommitted {
		h.answer(ctx, b, q.ID, textReceiptDebtsRecorded, false)
		h.sendReceiptCollaboration(requestCtx, b, q.From.ID, q.From.ID, view)
		return
	}
	expected, parseErr := strconv.ParseInt(strings.Join(parts[3:], ":"), 36, 64)
	if parseErr != nil || expected != view.Revision {
		h.answer(requestCtx, b, q.ID, textReceiptCardChanged, false)
		h.showReceiptCollaboration(requestCtx, b, q.From.ID, q.From.ID, view)
		return
	}
	updated, delivery, err := h.sendPendingReceiptInvitations(requestCtx, b, id, q.From.ID, view.Revision)
	if err != nil {
		h.answer(ctx, b, q.ID, h.userError(err, q.From.ID, lang), true)
		if len(delivery.failed) > 0 {
			h.showReceiptDeliveryCard(requestCtx, b, id, q.From.ID, delivery)
		} else if errors.Is(err, domain.ErrReceiptStale) {
			h.showReceiptCollaboration(requestCtx, b, q.From.ID, q.From.ID, view)
		}
		return
	}
	if h.receiptPanelActive(q.From.ID, id) {
		h.forgetReceiptPick(q.From.ID)
	}
	h.answer(ctx, b, q.ID, "", false)
	h.setMainMenuButton(requestCtx, b, q.From.ID)
	if view.Mode == domain.ReceiptModeEqual && view.State == domain.ReceiptStateSetup {
		h.askPaymentDetailsForUser(requestCtx, b, q.From.ID, lang)
	}
	h.showReceiptInvitationSummary(requestCtx, b, updated, delivery)
}

func (h *Handler) receiptResendAction(a receiptAction) {
	ctx, requestCtx, b, q, id, parts, view, lang := a.ctx, a.request, a.b, a.q, a.id, a.parts, a.view, a.lang
	if len(parts) != 4 || view.State != domain.ReceiptStateCollecting {
		h.answer(ctx, b, q.ID, "Сбор ответов уже завершён.", true)
		return
	}
	slot, parseErr := strconv.Atoi(parts[3])
	if parseErr != nil || slot <= 0 || slot >= len(view.Participants) || !view.Participants[slot].Notified ||
		view.Participants[slot].Status != domain.ReceiptParticipantPending {
		h.answer(ctx, b, q.ID, textReceiptOpenCurrent, true)
		return
	}
	recipients, listErr := h.receipts.Recipients(requestCtx, id, q.From.ID)
	if listErr != nil {
		h.answer(ctx, b, q.ID, h.userError(listErr, q.From.ID, lang), true)
		return
	}
	for _, person := range recipients {
		if person.Slot != slot {
			continue
		}
		if sent, _ := h.deliverReceiptInvitation(requestCtx, b, q.From.ID, view, person, true); !sent {
			h.answer(ctx, b, q.ID, "Не удалось доставить — ниже ссылка, чтобы передать её вручную.", false)
			return
		}
		h.answer(ctx, b, q.ID, "🔔 Напоминание отправлено: "+person.Name, false)
		if message := q.Message.Message; message != nil {
			h.editCard(requestCtx, b, message, html.EscapeString(receiptCardTitle(view))+"\n"+fmt.Sprintf(textReceiptReminded, html.EscapeString(person.Name)))
		}
		h.updateReceiptOwnerCard(requestCtx, b, id, q.From.ID, false)
		return
	}
	h.answer(ctx, b, q.ID, "Участник недоступен.", true)
}

func (h *Handler) receiptResendsAction(a receiptAction) {
	ctx, requestCtx, b, q, view := a.ctx, a.request, a.b, a.q, a.view
	if view.State != domain.ReceiptStateCollecting {
		h.answer(ctx, b, q.ID, "Сбор ответов уже завершён.", true)
		return
	}
	var rows [][]models.InlineKeyboardButton
	for _, person := range view.Participants {
		if person.Slot != view.SelfSlot && person.Status == domain.ReceiptParticipantPending && person.InvitationDelivery == domain.ReceiptInvitationSent {
			rows = append(rows, []models.InlineKeyboardButton{{Text: "🔔 " + person.Name, CallbackData: collectionCallback(view, "resend:"+strconv.Itoa(person.Slot))}})
		}
	}
	if len(rows) == 0 {
		h.answer(ctx, b, q.ID, textReceiptNoReminders, true)
		return
	}
	h.answer(ctx, b, q.ID, "", false)
	if _, err := b.SendMessage(requestCtx, &bot.SendMessageParams{ChatID: q.From.ID, Text: fmt.Sprintf(textReceiptRemindChoose, receiptCardTitle(view)), ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: rows}}); err != nil {
		h.logger.Warn("не удалось предложить повторное приглашение", "error", err)
	}
}

func (h *Handler) receiptContactsAction(a receiptAction) {
	ctx, requestCtx, b, q, id, view, lang := a.ctx, a.request, a.b, a.q, a.id, a.view, a.lang
	requestID, requestErr := h.receipts.ContactRequest(requestCtx, id, q.From.ID)
	if requestErr != nil {
		h.answer(ctx, b, q.ID, h.userError(requestErr, q.From.ID, lang), true)
		return
	}
	h.answer(ctx, b, q.ID, "", false)
	keyboard := models.ReplyKeyboardMarkup{Keyboard: [][]models.KeyboardButton{{receiptContactButton(buttonReceiptChooseContacts, view, requestID)}, {{Text: buttonBack}}}, ResizeKeyboard: true, IsPersistent: true}
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: q.From.ID, Text: fmt.Sprintf(textReceiptContactsPrompt, receiptCardTitle(view)), ReplyMarkup: keyboard}); err != nil {
		h.logger.Warn("не удалось предложить контакты чека", "error", err)
		return
	}
	h.setDebtStep(q.From.ID, receiptContactsStep)
}

func sharedReceiptDebt(draft domain.ReceiptDraft, person domain.ReceiptRecipient) (domain.Debt, bool) {
	if draft.Result == nil {
		return domain.Debt{}, false
	}
	var matched domain.Debt
	count := 0
	for _, debt := range draft.Result.Debts {
		if debt.Counterparty == person.Name && debt.Amount > 0 {
			matched = debt
			count++
		}
	}
	return matched, count == 1
}

func (h *Handler) renderSharedReceiptDebts(ctx context.Context, b *bot.Bot, chatID, owner int64, draft domain.ReceiptDraft, messageID int) (int, error) {
	lang := h.language(ctx, owner)
	view, err := h.receipts.Collaboration(ctx, draft.ID, owner)
	if err != nil {
		return messageID, err
	}
	people, err := h.receipts.Recipients(ctx, draft.ID, owner)
	if err != nil {
		return messageID, err
	}
	text := textReceiptDebtsReady
	if view.Mode == domain.ReceiptModeManual {
		text = textReceiptManualDraft
	}
	var rows [][]models.InlineKeyboardButton
	var recorded []string
	matched := make(map[int64]bool, len(people))
	unsent := 0
	waiting := false
	for _, person := range people {
		debt, ok := sharedReceiptDebt(draft, person)
		if !ok {
			continue
		}
		matched[debt.ID] = true
		if h.debts != nil {
			if current, err := h.debts.Get(ctx, debt.ID, owner); err == nil && current.Status == domain.DebtPersonal {
				unsent++
			} else if err == nil && current.Status == domain.DebtConfirmed {
				recorded = append(recorded, person.Name+" — "+debtSum(current, lang))
				continue
			} else if err == nil && current.Status == domain.DebtPending {
				waiting = true
				if view.Mode == domain.ReceiptModeManual && receiptDebtNeedsForwarding(person, current) {
					rows = append(rows, []models.InlineKeyboardButton{{Text: fmt.Sprintf(buttonReceiptRestoreInvite, truncateRunes(person.Name, 18)), CallbackData: collectionCallback(view, "forward:"+strconv.Itoa(person.Slot))}})
				}
			}
		}
		if view.Mode == domain.ReceiptModeManual {
			text += "\n• " + person.Name + " — " + debtSum(debt, lang)
		} else {
			rows = append(rows, []models.InlineKeyboardButton{{Text: "Отправить долг: " + person.Name + " · " + debtSum(debt, lang), CallbackData: collectionCallback(view, "debt:"+strconv.Itoa(person.Slot))}, {Text: "Профиль", URL: "tg://user?id=" + strconv.FormatInt(person.UserID, 10)}})
		}
	}
	if view.Mode == domain.ReceiptModeManual {
		for _, debt := range draft.Result.Debts {
			if matched[debt.ID] || h.debts == nil {
				continue
			}
			current, err := h.debts.Get(ctx, debt.ID, owner)
			if err != nil {
				continue
			}
			if current.Status == domain.DebtConfirmed {
				recorded = append(recorded, debt.Counterparty+" — "+debtSum(current, lang))
				continue
			}
			text += "\n• " + debt.Counterparty + " — " + debtSum(debt, lang)
			if current.Status == domain.DebtPending {
				waiting = true
			} else {
				rows = append(rows, []models.InlineKeyboardButton{{Text: fmt.Sprintf(buttonReceiptChooseDebtRecipient, truncateRunes(debt.Counterparty, 18)), CallbackData: callback(cbDebtLink, debt.ID, false)}})
			}
		}
	}
	if len(rows) == 0 && unsent == 0 {
		text = textReceiptSavedNoDebts
		if waiting && view.Mode == domain.ReceiptModeManual {
			text = textReceiptManualWaiting
		} else if len(recorded) > 0 {
			text = textReceiptSavedDebts + strings.Join(recorded, "\n• ")
		}
	}
	if view.Mode == domain.ReceiptModeManual && unsent > 0 {
		label := buttonReceiptSend
		if len(rows) > 0 {
			label = buttonReceiptSendSelected
		}
		rows = append([][]models.InlineKeyboardButton{{{Style: "success", Text: label, CallbackData: collectionCallback(view, "debtall")}}}, rows...)
	} else if unsent > 1 {
		rows = append([][]models.InlineKeyboardButton{{{Style: "success", Text: fmt.Sprintf(buttonReceiptDebtAll, unsent), CallbackData: collectionCallback(view, "debtall")}}}, rows...)
	}
	return updateReceiptMessage(ctx, b, chatID, messageID, receiptCardTitle(view)+"\n\n"+text, "", rows)
}

type receiptDebtDelivery struct {
	sent, skipped []string
	failed        []undeliveredReceiptInvite
	err           error
}

func (h *Handler) deliverReceiptDebts(ctx context.Context, owner int64, draft domain.ReceiptDraft, people []domain.ReceiptRecipient) receiptDebtDelivery {
	var delivery receiptDebtDelivery
	lang := h.language(ctx, owner)
	if h.debts == nil {
		delivery.err = domain.ErrNotFound
		return delivery
	}
	for _, person := range people {
		current, problem := h.unsentReceiptDebt(ctx, owner, draft, person)
		if problem != "" {
			continue
		}
		if current.Status != domain.DebtPersonal {
			delivery.skipped = append(delivery.skipped, person.Name)
			continue
		}
		token, updated, delivered, err := h.debts.InviteReceiptDebt(ctx, current, owner, person.UserID)
		if err != nil {
			delivery.err = errors.Join(delivery.err, err)
			continue
		}
		if delivered {
			delivery.sent = append(delivery.sent, person.Name+" · "+debtSum(updated, lang))
		} else if token != "" {
			h.rememberUndeliveredReceiptDebt(ctx, draft, person, updated)
			delivery.failed = append(delivery.failed, receiptDebtInviteFor(draft, person, token, updated))
		}
	}
	return delivery
}

func (h *Handler) sendAllSharedReceiptDebts(ctx context.Context, b *bot.Bot, owner int64, receiptID string) {
	lang := h.language(ctx, owner)
	release := h.inviteLock(owner)
	defer release()
	draft, people, problem := h.committedReceipt(ctx, owner, receiptID)
	if problem != "" {
		h.sendWithMenu(ctx, b, owner, problem)
		return
	}
	delivery := h.deliverReceiptDebts(ctx, owner, draft, people)
	if delivery.err != nil {
		h.sendWithMenu(ctx, b, owner, h.userError(delivery.err, owner, lang))
	}
	text := textReceiptNoNewDebts
	if len(delivery.sent) > 0 {
		text = fmt.Sprintf(textReceiptDebtsSent, strings.Join(delivery.sent, "\n• "))
	} else if len(delivery.failed) > 0 {
		text = textReceiptDebtsForForwarding
	}
	if len(delivery.skipped) > 0 {
		text += fmt.Sprintf(textReceiptDebtsAlreadySent, strings.Join(delivery.skipped, ", "))
	}
	h.sendWithMenu(ctx, b, owner, text)
	if len(delivery.sent) > 0 {
		h.askPaymentDetailsForUser(ctx, b, owner, lang)
	}
	if draft.Collaboration.Mode == domain.ReceiptModeManual {
		h.updateReceiptOwnerCard(ctx, b, receiptID, owner, false)
	}
	h.showFailedReceiptInvitations(ctx, b, owner, delivery.failed)
}

func (h *Handler) committedReceipt(ctx context.Context, owner int64, receiptID string) (domain.ReceiptDraft, []domain.ReceiptRecipient, string) {
	lang := h.language(ctx, owner)
	draft, err := h.receipts.Get(ctx, receiptID, owner)
	if err != nil || draft.Status != domain.ReceiptStatusCommitted || draft.Collaboration == nil {
		return domain.ReceiptDraft{}, nil, textReceiptCommittedUnavailable
	}
	people, err := h.receipts.Recipients(ctx, receiptID, owner)
	if err != nil {
		return domain.ReceiptDraft{}, nil, h.userError(err, owner, lang)
	}
	return draft, people, ""
}

func (h *Handler) unsentReceiptDebt(ctx context.Context, owner int64, draft domain.ReceiptDraft, person domain.ReceiptRecipient) (domain.Debt, string) {
	lang := h.language(ctx, owner)
	debt, matched := sharedReceiptDebt(draft, person)
	if !matched {
		return domain.Debt{}, textReceiptDebtMissing
	}
	current, err := h.debts.Get(ctx, debt.ID, owner)
	if err != nil {
		return domain.Debt{}, h.userError(err, owner, lang)
	}
	if current.Status == domain.DebtConfirmed || current.Status == domain.DebtDeclined {
		return domain.Debt{}, textReceiptDebtAnswered
	}
	if current.Status == domain.DebtPending {
		if current.InviteeID == nil || *current.InviteeID != person.UserID {
			return domain.Debt{}, textReceiptDebtRecipientChanged
		}
		return current, ""
	}
	if current.Status != domain.DebtPersonal {
		return domain.Debt{}, textReceiptDebtProcessed
	}
	if current.CreatedBy != owner || current.Direction != domain.OwedToMe || current.Counterparty != debt.Counterparty || current.Amount != debt.Amount || current.Currency != debt.Currency || current.Remaining != debt.Amount {
		return domain.Debt{}, textReceiptDebtChanged
	}
	return current, ""
}

func (h *Handler) sendSharedReceiptDebt(ctx context.Context, b *bot.Bot, owner int64, receiptID string, slot int, forward bool) {
	lang := h.language(ctx, owner)
	if h.debts == nil {
		h.sendWithMenu(ctx, b, owner, textSectionUnavailable)
		return
	}
	release := h.inviteLock(owner)
	defer release()
	draft, people, problem := h.committedReceipt(ctx, owner, receiptID)
	if problem != "" {
		h.sendWithMenu(ctx, b, owner, problem)
		return
	}
	var person domain.ReceiptRecipient
	found := false
	for _, candidate := range people {
		if candidate.Slot == slot {
			person, found = candidate, true
			break
		}
	}
	if !found {
		h.sendWithMenu(ctx, b, owner, textReceiptDebtMissing)
		return
	}
	current, problem := h.unsentReceiptDebt(ctx, owner, draft, person)
	if problem != "" {
		h.sendWithMenu(ctx, b, owner, problem)
		return
	}
	if forward {
		if draft.Collaboration.Mode != domain.ReceiptModeManual || !receiptDebtNeedsForwarding(person, current) {
			h.sendWithMenu(ctx, b, owner, textReceiptForwardUnavailable)
			return
		}
		token, updated, err := h.debts.RenewReceiptDebtInvite(ctx, current, owner, person.UserID)
		if err != nil {
			h.sendWithMenu(ctx, b, owner, h.userError(err, owner, lang))
			return
		}
		h.rememberUndeliveredReceiptDebt(ctx, draft, person, updated)
		h.showFailedReceiptInvitations(ctx, b, owner, []undeliveredReceiptInvite{receiptDebtInviteFor(draft, person, token, updated)})
		return
	}
	if current.Status == domain.DebtPending {
		token, waiting, err := h.debts.CreateInvite(ctx, current.ID, owner)
		if err != nil {
			h.sendWithMenu(ctx, b, owner, h.userError(err, owner, lang))
			return
		}
		h.sendWithMenu(ctx, b, owner, textReceiptDebtAlreadyInvited)
		if waiting.InviteeID != nil && *waiting.InviteeID == person.UserID && token != "" {
			h.showFailedReceiptInvitations(ctx, b, owner, []undeliveredReceiptInvite{receiptDebtInviteFor(draft, person, token, waiting)})
			h.askPaymentDetails(ctx, b, owner, waiting)
			return
		}
		h.reportInvite(ctx, b, owner, token, waiting, false)
		return
	}
	token, updated, delivered, err := h.debts.InviteReceiptDebt(ctx, current, owner, person.UserID)
	if err != nil {
		h.sendWithMenu(ctx, b, owner, h.userError(err, owner, lang))
		return
	}
	if !delivered {
		h.rememberUndeliveredReceiptDebt(ctx, draft, person, updated)
		if token != "" {
			h.showFailedReceiptInvitations(ctx, b, owner, []undeliveredReceiptInvite{receiptDebtInviteFor(draft, person, token, updated)})
			h.askPaymentDetails(ctx, b, owner, updated)
			return
		}
	}
	h.reportInvite(ctx, b, owner, token, updated, delivered)
}

func (h *Handler) receiptRecentPartners(ctx context.Context, b *bot.Bot, userID int64, view domain.ReceiptCollaborationView, card bool) {
	lang := h.language(ctx, userID)
	if h.debts == nil || h.receipts == nil {
		h.send(ctx, b, userID, textReceiptRecentUnavailable)
		return
	}
	if card {
		fresh, err := h.receipts.Collaboration(ctx, view.ReceiptID, userID)
		if err != nil || !fresh.Owner || fresh.State != domain.ReceiptStateSetup {
			h.forgetReceiptPick(userID)
			h.sendPickExit(ctx, b, userID, textReceiptCardPanelExpired)
			return
		}
		view = fresh
	}
	partners, err := h.debts.RecentPartners(ctx, userID)
	if err != nil {
		h.send(ctx, b, userID, textReceiptRecentLoadFailed)
		return
	}
	if recipients, err := h.receipts.Recipients(ctx, view.ReceiptID, userID); err == nil {
		partners = slices.DeleteFunc(partners, func(partner domain.DebtPartner) bool {
			return slices.ContainsFunc(recipients, func(person domain.ReceiptRecipient) bool { return person.UserID == partner.UserID })
		})
	}
	requestID, err := h.receipts.ContactRequest(ctx, view.ReceiptID, userID)
	if err != nil {
		h.send(ctx, b, userID, h.userError(err, userID, lang))
		return
	}
	pick := pendingReceiptPick{view: view, partners: partners, labels: partnerTitles(partners), requestID: requestID, listing: true, card: card}
	h.rememberReceiptPick(userID, pick)
	h.sendReceiptPick(ctx, b, userID, pick)
}

func (h *Handler) rememberReceiptPick(userID int64, pick pendingReceiptPick) {
	h.receiptPicksMu.Lock()
	defer h.receiptPicksMu.Unlock()
	pick.until = time.Now().Add(receiptPickTTL)
	if h.receiptPicks == nil {
		h.receiptPicks = map[int64]pendingReceiptPick{}
	}
	h.receiptPicks[userID] = pick
}

func (h *Handler) pendingReceiptPick(userID int64) (pendingReceiptPick, bool) {
	h.receiptPicksMu.Lock()
	defer h.receiptPicksMu.Unlock()
	pick, ok := h.receiptPicks[userID]
	return pick, ok
}

func (h *Handler) forgetReceiptPick(userID int64) {
	h.receiptPicksMu.Lock()
	defer h.receiptPicksMu.Unlock()
	delete(h.receiptPicks, userID)
}

func (h *Handler) receiptPanelActive(userID int64, id string) bool {
	pick, ok := h.pendingReceiptPick(userID)
	return ok && pick.card && pick.view.ReceiptID == id
}

func (h *Handler) sendReceiptPick(ctx context.Context, b *bot.Bot, chatID int64, pick pendingReceiptPick) {
	text, keyboard := receiptPickContent(ctx, b, pick)
	disabled := true
	params := &bot.SendMessageParams{
		ChatID:             chatID,
		Text:               text,
		ParseMode:          models.ParseModeHTML,
		LinkPreviewOptions: &models.LinkPreviewOptions{IsDisabled: &disabled},
		ReplyMarkup:        keyboard,
	}
	if _, err := b.SendMessage(ctx, params); err != nil {
		h.logger.Warn("не удалось показать выбор участников чека", "error", err)
	}
}

func (h *Handler) sendPickExit(ctx context.Context, b *bot.Bot, chatID int64, text string) {
	h.setMainMenuButton(ctx, b, chatID)
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: text, ReplyMarkup: menuKeyboard(h.language(ctx, chatID))}); err != nil {
		h.logger.Warn("не удалось вернуть меню после выбора участников чека", "error", err)
	}
}

func (h *Handler) prepareReceiptCardPanel(ctx context.Context, b *bot.Bot, userID int64, view domain.ReceiptCollaborationView) (pendingReceiptPick, bool) {
	if !view.Owner || view.State != domain.ReceiptStateSetup {
		return pendingReceiptPick{}, false
	}
	requestID, err := h.receipts.ContactRequest(ctx, view.ReceiptID, userID)
	if err != nil {
		return pendingReceiptPick{}, false
	}
	pick := pendingReceiptPick{view: view, requestID: requestID, card: true}
	h.rememberReceiptPick(userID, pick)
	h.setReceiptMenuButton(ctx, b, userID, view.ReceiptID)
	return pick, true
}

func (h *Handler) sendReceiptCardPanel(ctx context.Context, b *bot.Bot, chatID int64, pick pendingReceiptPick) {
	keyboard := h.receiptCardPanelKeyboard(pick.view, pick.requestID)
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: textReceiptCardPanel, ReplyMarkup: keyboard}); err != nil {
		h.logger.Warn("не удалось показать действия чека", "error", err)
	}
}

func (h *Handler) receiptCardPanelKeyboard(view domain.ReceiptCollaborationView, requestID int32) models.ReplyKeyboardMarkup {
	contact := receiptContactButton(buttonReceiptCardContacts, view, requestID)
	keyboard := models.ReplyKeyboardMarkup{
		Keyboard: [][]models.KeyboardButton{
			{{Text: buttonReceiptCardRecent}, contact},
			{{Text: buttonBack}},
		},
		ResizeKeyboard: true,
		IsPersistent:   true,
	}
	if app := h.receiptAppToken(view.OwnerID, view.ReceiptID); app != "" && h.auth != nil {
		keyboard.Keyboard[1] = append(keyboard.Keyboard[1], models.KeyboardButton{Text: buttonReceiptContinue, WebApp: &models.WebAppInfo{URL: app + "&step=people"}})
	}
	return keyboard
}

func receiptContactButton(label string, view domain.ReceiptCollaborationView, requestID int32) models.KeyboardButton {
	return models.KeyboardButton{Text: label, RequestUsers: &models.KeyboardButtonRequestUsers{
		RequestID: requestID, MaxQuantity: receiptContactLimit(view), RequestName: true, RequestUsername: true,
	}}
}

func receiptContactLimit(view domain.ReceiptCollaborationView) int {
	return max(1, min(9, 10-receiptParticipantCount(view)))
}

func receiptParticipantCount(view domain.ReceiptCollaborationView) int {
	if view.Mode == domain.ReceiptModeManual {
		return len(view.Input.Participants)
	}
	return len(view.Participants)
}

func receiptPickContent(ctx context.Context, b *bot.Bot, pick pendingReceiptPick) (string, models.ReplyKeyboardMarkup) {
	contact := receiptContactButton(buttonPickContact, pick.view, pick.requestID)
	if !pick.listing {
		text := fmt.Sprintf(textReceiptRecentChoose, html.EscapeString(receiptCardTitle(pick.view)))
		return text, models.ReplyKeyboardMarkup{Keyboard: [][]models.KeyboardButton{{{Text: buttonRecentPartners}, contact}, {{Text: buttonBack}}}, ResizeKeyboard: true, IsPersistent: true}
	}
	text := textReceiptRecentEmpty
	if len(pick.partners) > 0 {
		text = fmt.Sprintf(textReceiptRecentPrompt, html.EscapeString(receiptCardTitle(pick.view)))
		for i, label := range pick.labels {
			line := html.EscapeString(label)
			if profile := partnerProfileURL(ctx, b, pick.partners[i].UserID); profile != "" {
				line = fmt.Sprintf(`<a href="%s">%s</a>`, profile, line)
			}
			text += "\n" + line
		}
		text += textReceiptRecentHint
	}
	rows := make([][]models.KeyboardButton, 0, len(pick.labels)/2+2)
	for i, label := range pick.labels {
		if i%2 == 0 {
			rows = append(rows, nil)
		}
		rows[len(rows)-1] = append(rows[len(rows)-1], models.KeyboardButton{Text: label})
	}
	rows = append(rows, []models.KeyboardButton{{Text: buttonBack}})
	return text, models.ReplyKeyboardMarkup{Keyboard: rows, ResizeKeyboard: true, IsPersistent: true}
}

func partnerProfileURL(ctx context.Context, b *bot.Bot, userID int64) string {
	chat, err := b.GetChat(ctx, &bot.GetChatParams{ChatID: userID})
	if err != nil || chat == nil {
		return ""
	}
	if chat.Username != "" {
		return "https://t.me/" + chat.Username
	}
	if !chat.HasPrivateForwards {
		return "tg://user?id=" + strconv.FormatInt(userID, 10)
	}
	return ""
}

func (h *Handler) receiptPickStep(ctx context.Context, b *bot.Bot, m *models.Message) bool {
	lang := h.language(ctx, m.From.ID)
	userID := m.From.ID
	text := strings.TrimSpace(m.Text)
	switch text {
	case buttonReceiptSend, buttonReceiptSendPrevious, buttonReceiptSendViaBot:
		h.forgetReceiptPick(userID)
		h.setMainMenuButton(ctx, b, userID)
		h.sendPickExit(ctx, b, m.Chat.ID, textReceiptSendOnCard)
		return true
	}
	pick, ok := h.pendingReceiptPick(userID)
	if !ok {
		if text == buttonPickContact {
			h.sendPickExit(ctx, b, m.Chat.ID, textReceiptPickExpired)
			return true
		}
		if text == buttonReceiptCardRecent || text == buttonReceiptCardContacts {
			h.sendPickExit(ctx, b, m.Chat.ID, textReceiptCardPanelExpired)
			return true
		}
		return false
	}
	if _, err := h.receipts.Get(ctx, pick.view.ReceiptID, userID); errors.Is(err, domain.ErrReceiptNotFound) {
		h.forgetReceiptPick(userID)
		switch text {
		case buttonBack, buttonPickContact, buttonRecentPartners, buttonReceiptCardRecent, buttonReceiptCardContacts:
			h.sendPickExit(ctx, b, m.Chat.ID, textReceiptCardPanelExpired)
			return true
		}
		if slices.Contains(pick.labels, text) {
			h.sendPickExit(ctx, b, m.Chat.ID, textReceiptCardPanelExpired)
			return true
		}
		return false
	}
	if !pick.card && !time.Now().Before(pick.until) {
		h.forgetReceiptPick(userID)
		h.sendPickExit(ctx, b, m.Chat.ID, textReceiptPickExpired)
		return true
	}
	switch {
	case pick.card && text == buttonReceiptCardRecent && !pick.listing:
		h.receiptRecentPartners(ctx, b, userID, pick.view, true)
		return true
	case pick.card && text == buttonBack && pick.listing:
		pick.listing = false
		h.rememberReceiptPick(userID, pick)
		h.sendReceiptCardPanel(ctx, b, m.Chat.ID, pick)
		return true
	case pick.card && text == buttonBack:
		h.forgetReceiptPick(userID)
		h.sendPickExit(ctx, b, m.Chat.ID, textMenuRestored)
		return true
	case text == buttonRecentPartners && !pick.listing:
		pick.listing = true
		h.rememberReceiptPick(userID, pick)
		h.sendReceiptPick(ctx, b, m.Chat.ID, pick)
		return true
	case text == buttonBack && pick.listing:
		pick.listing = false
		h.rememberReceiptPick(userID, pick)
		h.sendReceiptPick(ctx, b, m.Chat.ID, pick)
		return true
	case text == buttonBack:
		h.forgetReceiptPick(userID)
		h.sendPickExit(ctx, b, m.Chat.ID, textMenuRestored)
		h.sendReceiptCollaboration(ctx, b, m.Chat.ID, userID, pick.view)
		return true
	case pick.listing:
		for i, label := range pick.labels {
			if text != label {
				continue
			}
			partner := pick.partners[i]
			name := partner.Name
			if name == "" {
				name = partner.Label
			}
			current, err := h.receipts.Collaboration(ctx, pick.view.ReceiptID, userID)
			var view domain.ReceiptCollaborationView
			if err == nil {
				view, err = h.receipts.AddCollaborationParticipant(ctx, pick.view.ReceiptID, userID, current.Revision, partner.UserID, name)
			}
			added := textReceiptParticipantAdded
			if view.Revision == current.Revision {
				added = textReceiptParticipantExists
			}
			if err != nil {
				if pick.card {
					h.send(ctx, b, m.Chat.ID, h.userError(err, userID, lang))
					return true
				}
				h.forgetReceiptPick(userID)
				h.sendPickExit(ctx, b, m.Chat.ID, h.userError(err, userID, lang))
				return true
			}
			if pick.card {
				pick.view = view
				pick.listing = false
				h.rememberReceiptPick(userID, pick)
				h.sendDebtKeyboard(ctx, b, m.Chat.ID, added, h.receiptCardPanelKeyboard(view, pick.requestID))
			} else {
				h.forgetReceiptPick(userID)
				h.sendPickExit(ctx, b, m.Chat.ID, added)
			}
			h.updateReceiptOwnerCard(ctx, b, view.ReceiptID, userID, true)
			return true
		}
	}
	return false
}

func (h *Handler) receiptContactsShared(ctx context.Context, b *bot.Bot, m *models.Message) bool {
	if m.UsersShared == nil || m.UsersShared.RequestID >= 0 {
		return false
	}
	if h.receipts == nil {
		h.sendWithMenu(ctx, b, m.Chat.ID, textReceiptContactsUnavailable)
		return true
	}
	view, err := h.receipts.ResolveContactRequest(ctx, m.From.ID, int32(m.UsersShared.RequestID))
	if err != nil || view.State != domain.ReceiptStateSetup {
		h.sendWithMenu(ctx, b, m.Chat.ID, textReceiptContactsExpired)
		return true
	}
	text := textReceiptParticipantsAdded
	if len(m.UsersShared.Users) > 10-receiptParticipantCount(view) {
		text = textReceiptContactsFull
	} else {
		contacts := make([]receipt.Contact, 0, len(m.UsersShared.Users))
		for _, person := range m.UsersShared.Users {
			name := strings.TrimSpace(person.FirstName + " " + person.LastName)
			if name == "" {
				name = person.Username
			}
			contacts = append(contacts, receipt.Contact{UserID: person.UserID, Name: name, Username: person.Username})
		}
		updated, err := h.receipts.AddCollaborationContacts(ctx, view.ReceiptID, m.From.ID, view.Revision, contacts)
		if updated.Owner {
			view = updated
		}
		if err != nil {
			text = h.userError(err, m.From.ID, h.language(ctx, m.From.ID))
		}
	}
	pick, ok := h.prepareReceiptCardPanel(ctx, b, m.From.ID, view)
	if ok {
		h.sendDebtKeyboard(ctx, b, m.Chat.ID, html.EscapeString(text), h.receiptCardPanelKeyboard(view, pick.requestID))
	} else {
		h.sendWithMenu(ctx, b, m.Chat.ID, text)
	}
	h.updateReceiptOwnerCard(ctx, b, view.ReceiptID, m.From.ID, true)
	return true
}

func (h *Handler) ReceiptContactPreparer(b *bot.Bot) func(context.Context, string, int64) (string, error) {
	return func(ctx context.Context, id string, owner int64) (string, error) {
		requestID, err := h.receipts.ContactRequest(ctx, id, owner)
		if err != nil {
			return "", err
		}
		view, err := h.receipts.ResolveContactRequest(ctx, owner, requestID)
		if err != nil {
			return "", err
		}
		if view.ReceiptID != id || view.State != domain.ReceiptStateSetup || receiptParticipantCount(view) >= 10 {
			return "", domain.ErrReceiptStale
		}
		prepared, err := b.SavePreparedKeyboardButton(ctx, &bot.SavePreparedKeyboardButtonParams{
			UserID: owner, Button: receiptContactButton(buttonReceiptCardContacts, view, requestID),
		})
		if err != nil {
			return "", fmt.Errorf("подготовка выбора участников в Telegram: %w", withoutURL(err))
		}
		if prepared == nil || prepared.ID == "" {
			return "", fmt.Errorf("не получен идентификатор выбора участников Telegram")
		}
		return prepared.ID, nil
	}
}

func (h *Handler) ReceiptInvitationSender(b *bot.Bot) func(context.Context, string, int64, int64) (domain.ReceiptInvitationResult, error) {
	return func(ctx context.Context, id string, ownerID, revision int64) (domain.ReceiptInvitationResult, error) {
		draft, err := h.receipts.Get(ctx, id, ownerID)
		if err != nil {
			return domain.ReceiptInvitationResult{}, err
		}
		if draft.Collaboration != nil && draft.Collaboration.Mode == domain.ReceiptModeManual {
			if draft.Result == nil || draft.Revision != revision {
				return domain.ReceiptInvitationResult{}, domain.ErrReceiptStale
			}
			release := h.inviteLock(ownerID)
			defer release()
			people, err := h.receipts.Recipients(ctx, id, ownerID)
			if err != nil {
				return domain.ReceiptInvitationResult{}, err
			}
			delivery := h.deliverReceiptDebts(ctx, ownerID, draft, people)
			forwarding := false
			if len(delivery.failed) > 0 {
				forwarding = h.showReceiptDeliveryCard(ctx, b, id, ownerID, receiptInviteDelivery{failed: delivery.failed})
			} else if len(delivery.sent) > 0 {
				h.updateReceiptOwnerCard(ctx, b, id, ownerID, false)
			}
			view, err := h.receipts.Collaboration(ctx, id, ownerID)
			if err == nil {
				err = h.receipts.ManualDelivery(ctx, &view)
			}
			return domain.ReceiptInvitationResult{View: view, Sent: len(delivery.sent), Failed: len(delivery.failed), ForwardingMessageSent: forwarding}, errors.Join(err, delivery.err)
		}
		view, delivery, err := h.sendPendingReceiptInvitations(ctx, b, id, ownerID, revision)
		forwardingSent := false
		if len(delivery.failed) > 0 {
			forwardingSent = h.showReceiptDeliveryCard(ctx, b, id, ownerID, delivery)
		} else if view.Owner && (delivery.sent > 0 || err == nil && view.Revision != revision) {
			h.sendReceiptCollaboration(ctx, b, ownerID, ownerID, view)
		}
		return domain.ReceiptInvitationResult{View: view, Sent: delivery.sent, Failed: len(delivery.failed), ForwardingMessageSent: forwardingSent}, err
	}
}

type receiptInviteDelivery struct {
	sent               int
	failed             []undeliveredReceiptInvite
	unrecordedFailures bool
}

func (h *Handler) sendPendingReceiptInvitations(ctx context.Context, b *bot.Bot, id string, ownerID, revision int64) (domain.ReceiptCollaborationView, receiptInviteDelivery, error) {
	view, err := h.receipts.Collaboration(ctx, id, ownerID)
	if err != nil {
		return view, receiptInviteDelivery{}, err
	}
	if !view.Owner {
		return domain.ReceiptCollaborationView{}, receiptInviteDelivery{}, domain.ErrReceiptNotFound
	}
	if view.Revision != revision || h.botUsername == "" {
		return domain.ReceiptCollaborationView{}, receiptInviteDelivery{}, domain.ErrReceiptStale
	}
	switch view.State {
	case domain.ReceiptStateSetup:
		view, err = h.receipts.PublishCollaboration(ctx, id, ownerID, revision)
		if err != nil {
			return view, receiptInviteDelivery{}, err
		}
	case domain.ReceiptStateCollecting:
	default:
		return domain.ReceiptCollaborationView{}, receiptInviteDelivery{}, domain.ErrReceiptStale
	}
	delivery, sendErr := h.deliverPendingReceiptInvitations(ctx, b, view)
	updated, err := h.receipts.Collaboration(ctx, id, ownerID)
	return updated, delivery, errors.Join(sendErr, err)
}

func (h *Handler) deliverPendingReceiptInvitations(ctx context.Context, b *bot.Bot, view domain.ReceiptCollaborationView) (receiptInviteDelivery, error) {
	if view.State != domain.ReceiptStateCollecting || h.botUsername == "" {
		return receiptInviteDelivery{}, domain.ErrReceiptStale
	}
	ctx = receipt.WithCollaborationGeneration(ctx, view.CallbackVersion)
	recipients, err := h.receipts.Recipients(ctx, view.ReceiptID, view.OwnerID)
	if err != nil {
		return receiptInviteDelivery{}, fmt.Errorf("загрузить получателей приглашений: %w", err)
	}
	var delivery receiptInviteDelivery
	for _, person := range recipients {
		claimed, fresh, err := h.receipts.ClaimCollaborationNotification(ctx, view.ReceiptID, view.OwnerID, person.Slot)
		if err != nil {
			return delivery, fmt.Errorf("подготовить приглашение: %w", err)
		}
		if fresh {
			if sent, recorded := h.deliverReceiptInvitation(ctx, b, view.OwnerID, view, claimed, false); sent {
				delivery.sent++
			} else {
				delivery.failed = append(delivery.failed, receiptInviteFor(view, claimed))
				delivery.unrecordedFailures = delivery.unrecordedFailures || !recorded
			}
		}
	}
	return delivery, nil
}

func (h *Handler) showReceiptInvitationSummary(ctx context.Context, b *bot.Bot, view domain.ReceiptCollaborationView, delivery receiptInviteDelivery) {
	if delivery.sent > 0 {
		h.sendWithMenu(ctx, b, view.OwnerID, fmt.Sprintf(textReceiptInvitationsSent, receiptCardTitle(view), delivery.sent))
	}
	h.showReceiptDeliveryCard(ctx, b, view.ReceiptID, view.OwnerID, delivery)
}

func (h *Handler) showReceiptDeliveryCard(ctx context.Context, b *bot.Bot, id string, ownerID int64, delivery receiptInviteDelivery) bool {
	if !delivery.unrecordedFailures && h.updateReceiptOwnerCard(ctx, b, id, ownerID, true) {
		return len(delivery.failed) > 0
	}
	return h.showFailedReceiptInvitations(ctx, b, ownerID, delivery.failed)
}

func (h *Handler) deliverReceiptInvitation(ctx context.Context, b *bot.Bot, ownerID int64, view domain.ReceiptCollaborationView, person domain.ReceiptRecipient, reminder bool) (sent, recorded bool) {
	err := h.sendReceiptInvitation(ctx, b, view, person, reminder)
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	recordCtx = receipt.WithCollaborationGeneration(recordCtx, view.CallbackVersion)
	recordErr := h.receipts.RecordInvitationDelivery(recordCtx, view.ReceiptID, ownerID, person.UserID, err == nil)
	if recordErr != nil {
		h.logger.Warn("не удалось учесть доставку приглашения в чек", "error", recordErr)
	}
	if err == nil {
		return true, recordErr == nil
	}
	h.logger.Warn("не удалось доставить приглашение в совместный чек", "error", withoutURL(err), "receipt_id", view.ReceiptID, "user_id", person.UserID)
	if !reminder {
		return false, recordErr == nil
	}
	forward := h.receiptPersonalButton(receiptInviteFor(view, person), textReceiptInviteShare)
	failedRows := [][]models.InlineKeyboardButton{{forward}, {{Text: textReceiptInviteRetry, CallbackData: collectionCallback(view, "resend:"+strconv.Itoa(person.Slot))}}}
	text := fmt.Sprintf(textReceiptInviteFailed, person.Name)
	if forward.SwitchInlineQueryChosenChat != nil {
		text += textReceiptForwardTap
	}
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: ownerID, Text: text, ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: failedRows}}); err != nil {
		h.logger.Warn("не удалось сообщить о недоставленном приглашении", "error", withoutURL(err))
	}
	return false, recordErr == nil
}

func (h *Handler) sendReceiptInvitation(ctx context.Context, b *bot.Bot, view domain.ReceiptCollaborationView, person domain.ReceiptRecipient, reminder bool) error {
	open := models.InlineKeyboardButton{Text: textReceiptInviteOpen}
	if app := h.receiptApp(view.ReceiptID); app != "" && h.auth != nil {
		open.WebApp = &models.WebAppInfo{URL: app}
	} else {
		open.URL = "https://t.me/" + h.botUsername + "?start=receipt_" + view.ReceiptID
	}
	title := receiptCardTitle(view)
	text := fmt.Sprintf(textReceiptInvite, title)
	if reminder {
		text = fmt.Sprintf(textReceiptInviteReminder, title)
	}
	if view.PayerName != "" {
		text += fmt.Sprintf(textReceiptInvitePayer, view.PayerName)
	}
	switch view.Mode {
	case domain.ReceiptModeEqual:
		var amount domain.Money
		if person.Slot >= 0 && person.Slot < len(view.Participants) && view.Participants[person.Slot].Amount != nil {
			amount = *view.Participants[person.Slot].Amount
		}
		text += fmt.Sprintf(textReceiptInviteEqual, domain.MoneyText(amount, view.Input.Currency))
	case domain.ReceiptModeAmounts:
		text += textReceiptForwardAmounts
	default:
		text += textReceiptForwardItems
	}
	rows := [][]models.InlineKeyboardButton{}
	if view.Mode == domain.ReceiptModeEqual && view.State == domain.ReceiptStateCollecting {
		rows = append(rows,
			[]models.InlineKeyboardButton{{Style: "success", Text: buttonReceiptEqualAccept, CallbackData: collectionCallback(view, "eqyes")}},
			[]models.InlineKeyboardButton{{Style: "danger", Text: buttonReceiptEqualDecline, CallbackData: collectionCallback(view, "eqno")}},
		)
	} else {
		open.Style = "primary"
	}
	rows = append(rows, []models.InlineKeyboardButton{open})
	_, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: person.UserID, Text: text, ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: rows}})
	return err
}
