package telegram

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/app/debt"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const (
	invitePrefix        = "debt_"
	maxDebtButtons      = 20
	callbackList        = "list"
	cbDebtLink          = "debt_link"
	cbDebtAccept        = "debt_accept"
	cbDebtAcceptPaid    = "debt_paid"
	cbDebtReject        = "debt_reject"
	cbPaymentAccept     = "pay_accept"
	cbPaymentReject     = "pay_reject"
	cbPaymentsAccept    = "pays_ok"
	cbPaymentsReject    = "pays_no"
	cbSettlementPropose = "settle_propose"
	cbSettlementAccept  = "settle_accept"
	cbSettlementReject  = "settle_reject"
	cbDebtCancel        = "debt_cancel"
	cbDebtUnsentRemove  = "debt_unsent_remove"
	cbDebtInvitedRemove = "debt_invited_remove"
	cbDebtSent          = "debt_sent"
	cbDebtRemind        = "debt_remind"
	cbDebtDrop          = "debt_drop"
	cbDebtKeep          = "debt_keep"
	cbDebtSend          = "debt_send"
	cbCreditPaid        = "credit_paid"
	cbDebtsDivider      = "debt_divider"
	cbDebtPrepareInvite = "debt_prepare_invite"
	maxScreenRunes      = 4000
)

func (h *Handler) WithBotUsername(username string) *Handler {
	h.botUsername = strings.TrimPrefix(strings.TrimSpace(username), "@")
	return h
}

func (h *Handler) inviteLink(token string) string {
	if h.botUsername == "" || token == "" {
		return ""
	}
	return "https://t.me/" + h.botUsername + "?start=" + invitePrefix + token
}

func (h *Handler) debtsScreen(ctx context.Context, userID int64) (string, [][]models.InlineKeyboardButton, error) {
	lang := h.language(ctx, userID)
	if h.debts == nil {
		return langText(textSectionUnavailable, textSectionUnavailableEN, lang), nil, nil
	}
	list, err := h.debts.List(ctx, domain.DebtFilter{UserID: userID, IncludeSettled: true})
	if err != nil {
		return "", nil, err
	}
	var rows [][]models.InlineKeyboardButton
	if h.receipts != nil {
		label := langText(buttonOpenReceipts, buttonOpenReceiptsEN, lang)
		if open, err := h.receipts.ListCollaborations(ctx, userID); err == nil && len(open) > 0 {
			label = fmt.Sprintf(langText(buttonOpenReceiptsWithNum, buttonOpenReceiptsWithNumEN, lang), len(open))
		}
		rows = append(rows, []models.InlineKeyboardButton{{Text: label, CallbackData: receiptListCallback}})
	}
	if h.gifts != nil && h.botUsername != "" {
		rows = append(rows, []models.InlineKeyboardButton{{Text: langText(buttonGiftCollections, buttonGiftCollectionsEN, lang), CallbackData: giftCallbackPrefix + "owner"}})
	}
	if row := h.paymentRow(ctx, userID, lang); row != nil {
		rows = append(rows, row)
	}
	rows = append(rows, debtsKeyboard(list, userID, lang)...)
	return formatDebts(list, userID, lang, h.service.Today()), rows, nil
}

func (h *Handler) sendDebts(ctx context.Context, b *bot.Bot, chatID, userID int64) {
	lang := h.language(ctx, userID)
	text, rows, err := h.debtsScreen(ctx, userID)
	if err != nil {
		h.logger.Error("не удалось подготовить ответ меню", "error", err, "user_id", userID, "action", actionDebts)
		h.sendWithMenu(ctx, b, chatID, langText(textMenuFailed, textMenuFailedEN, lang))
		return
	}
	if h.debts == nil {
		h.sendWithMenu(ctx, b, chatID, text)
		return
	}
	parts := screenParts(text)
	if len(rows) > 0 && len(parts) == 1 {
		h.sendDebtKeyboard(ctx, b, chatID, langText(buttonDebts, buttonDebtsEN, lang), h.debtsMenuKeyboard(userID, lang))
	}
	for i, part := range parts[:len(parts)-1] {
		params := &bot.SendMessageParams{ChatID: chatID, Text: part, ParseMode: models.ParseModeHTML}
		if i == 0 && len(rows) > 0 {
			params.ReplyMarkup = h.debtsMenuKeyboard(userID, lang)
		}
		if _, err := b.SendMessage(ctx, params); err != nil {
			h.logger.Error("не удалось отправить сообщение в Telegram", "error", err)
			return
		}
	}
	last := parts[len(parts)-1]
	if len(rows) == 0 {
		h.sendDebtKeyboard(ctx, b, chatID, last, h.debtsMenuKeyboard(userID, lang))
		return
	}
	if h.richDebts(ctx, userID) {
		_, err := b.SendRichMessage(ctx, &bot.SendRichMessageParams{ChatID: chatID, RichMessage: models.InputRichMessage{HTML: richDebtsHTML(last, rows)}})
		if err == nil {
			return
		}
		if !richUnsupported(err) {
			h.logger.Error("не удалось отправить rich-сообщение в Telegram", "error", err)
			return
		}
		h.logger.Warn("rich-сообщение не поддержано, отправляю обычное", "error", err)
	}
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: last, ParseMode: models.ParseModeHTML, ReplyMarkup: classicDebtsKeyboard(rows)}); err != nil {
		h.logger.Error("не удалось отправить сообщение в Telegram", "error", err)
	}
}

func (h *Handler) richDebts(ctx context.Context, userID int64) bool {
	return h.widgets != nil && h.widgets.SupportsRichMessages(ctx, userID)
}

func richUnsupported(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "not supported")
}

func screenParts(text string) []string {
	lines := strings.Split(text, "\n")
	lengths := make([]int, len(lines))
	for i, line := range lines {
		lengths[i] = utf8.RuneCountInString(line) + 1
	}
	var parts []string
	var current []string
	size := 0
	for i, line := range lines {
		length := lengths[i]
		if size+length > maxScreenRunes && len(current) > 0 {
			parts = append(parts, strings.Join(current, "\n"))
			current, size = nil, 0
		}
		if strings.Contains(line, "<blockquote") && !strings.Contains(line, "</blockquote>") {
			quote := length
			for j := i + 1; j < len(lines); j++ {
				quote += lengths[j]
				if strings.Contains(lines[j], "</blockquote>") {
					break
				}
			}
			if len(current) > 0 && size+quote > maxScreenRunes {
				parts = append(parts, strings.Join(current, "\n"))
				current, size = nil, 0
			}
		}
		current = append(current, line)
		size += length
	}
	return append(parts, strings.Join(current, "\n"))
}

func (h *Handler) handleCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) {
	if isBudgetCallback(q.Data) {
		h.toggleBudget(ctx, b, q)
		return
	}
	if q.Data == cbDebtsDivider {
		h.answer(ctx, b, q.ID, "", false)
		return
	}
	if action, ids, fromList, ok := parseBatchCallback(q.Data); ok && h.debts != nil {
		h.paymentsCallback(ctx, b, q, action, ids, fromList)
		return
	}
	action, id, fromList := parseCallback(q.Data)
	debtID, partnerID, quick := parseSendCallback(q.Data)
	creditAction := action == cbCreditPaid
	if (!creditAction && h.debts == nil) || action == "" && (!quick || h.debts == nil) || creditAction && h.credits == nil {
		h.answer(ctx, b, q.ID, "", false)
		return
	}
	requestCtx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	userID := q.From.ID
	lang := h.language(requestCtx, userID)
	message := q.Message.Message
	if err := h.service.UpsertUser(requestCtx, userID, fullName(q.From.FirstName, q.From.LastName)); err != nil {
		h.logger.Error("не удалось сохранить данные пользователя Telegram", "error", err)
		h.answer(ctx, b, q.ID, langText(textUnavailable, textUnavailableEN, lang), true)
		return
	}
	if creditAction {
		h.confirmCreditPayment(requestCtx, b, q, id, fromList)
		return
	}
	if quick {
		h.quickSend(requestCtx, b, q, message, debtID, partnerID)
		return
	}
	if action == cbDebtLink {
		h.answer(ctx, b, q.ID, "", false)
		if fromList {
			h.showUnsentDebt(requestCtx, b, message, userID, id, lang)
		} else if message != nil {
			h.offerInvites(requestCtx, b, message.Chat.ID, userID, []int64{id})
		}
		return
	}
	if action == cbDebtSent {
		h.answer(ctx, b, q.ID, "", false)
		h.showSent(requestCtx, b, message, userID, id, !fromList, "", lang)
		return
	}
	if action == cbDebtPrepareInvite {
		if message == nil || h.botUsername == "" {
			h.answer(ctx, b, q.ID, langText(textUnavailable, textUnavailableEN, lang), true)
			return
		}
		_, value, _ := strings.Cut(strings.TrimPrefix(q.Data, cbDebtPrepareInvite+":"), ":")
		revision, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			h.answer(ctx, b, q.ID, langText(textSentCardStale, textSentCardStaleEN, lang), true)
			return
		}
		token := debtShareToken(b.Token(), userID, id, revision)
		_, err = h.debts.ShareUnaddressedInvite(requestCtx, id, userID, revision, token)
		if errors.Is(err, domain.ErrDebtChanged) || errors.Is(err, domain.ErrInviteNotFound) {
			h.answer(ctx, b, q.ID, langText(textSentCardStale, textSentCardStaleEN, lang), true)
			return
		}
		if err != nil {
			h.answer(ctx, b, q.ID, h.userError(err, userID, lang), true)
			return
		}
		h.answer(ctx, b, q.ID, "", false)
		h.showSent(requestCtx, b, message, userID, id, true, token, lang)
		return
	}
	if action == cbDebtRemind {
		h.remindSent(requestCtx, b, q, message, userID, id)
		return
	}
	if action == cbDebtKeep {
		h.answer(ctx, b, q.ID, langText(textDuplicateKept, textDuplicateKeptEN, lang), false)
		if message != nil {
			h.editCard(requestCtx, b, message, langText(textDuplicateKept, textDuplicateKeptEN, lang))
		}
		return
	}
	var card, note string
	var err error
	switch action {
	case cbSettlementPropose:
		var request domain.DebtSettlementRequest
		request, err = h.debts.RequestSettlement(requestCtx, id, userID)
		if err == nil {
			card = fmt.Sprintf(langText(textSettlementOutgoing, textSettlementOutgoingEN, lang), html.EscapeString(request.Counterparty))
			note = langText(textSettlementProposalSent, textSettlementProposalSentEN, lang)
		}
	case cbSettlementAccept, cbSettlementReject:
		accept := action == cbSettlementAccept
		var request domain.DebtSettlementRequest
		request, err = h.debts.RespondSettlement(requestCtx, id, userID, accept)
		if err == nil {
			if request.Kind == domain.SettlementIncrease && accept {
				card, note = langText(textSettlementIncreaseAcceptedCard, textSettlementIncreaseAcceptedCardEN, lang), langText(textSettlementIncreaseAcceptedNote, textSettlementIncreaseAcceptedNoteEN, lang)
			} else if request.Kind == domain.SettlementIncrease {
				card, note = fmt.Sprintf(langText(textSettlementIncreaseRejected, textSettlementIncreaseRejectedEN, lang), html.EscapeString(request.Counterparty), html.EscapeString(debtAmount(request.AdditionalAmount, request.Currency))), langText(textSettlementRejectedNote, textSettlementRejectedNoteEN, lang)
			} else if accept {
				card, note = langText(textSettlementAcceptedCard, textSettlementAcceptedCardEN, lang), langText(textSettlementAcceptedNote, textSettlementAcceptedNoteEN, lang)
			} else {
				card, note = langText(textSettlementRejectedCard, textSettlementRejectedCardEN, lang), langText(textSettlementRejectedNote, textSettlementRejectedNoteEN, lang)
			}
		}
	case cbDebtAccept, cbDebtAcceptPaid:
		var d domain.Debt
		d, err = h.debts.Accept(requestCtx, id, userID, action == cbDebtAcceptPaid)
		card, note = inviteCard(d, lang)+"\n\n"+langText(textCardAccepted, textCardAcceptedEN, lang), langText(textCardAccepted, textCardAcceptedEN, lang)
		if err == nil && message != nil {
			defer h.offerDuplicates(requestCtx, b, message.Chat.ID, userID, id, lang)
		}
	case cbDebtCancel:
		var d domain.Debt
		d, err = h.debts.CancelInvite(requestCtx, id, userID)
		card, note = fmt.Sprintf(langText(textDebtWithdrawn, textDebtWithdrawnEN, lang), html.EscapeString(d.Counterparty), html.EscapeString(debtAmount(d.Remaining, d.Currency))), langText(textDebtWithdrawnNote, textDebtWithdrawnNoteEN, lang)
	case cbDebtUnsentRemove:
		_, err = h.debts.DropDuplicate(requestCtx, id, userID)
		card, note = langText(textDebtUnsentRemoved, textDebtUnsentRemovedEN, lang), langText(textDebtUnsentRemoved, textDebtUnsentRemovedEN, lang)
	case cbDebtInvitedRemove:
		err = h.debts.DeleteInvitedDebt(requestCtx, id, userID)
		card, note = langText(textDebtInvitedRemoved, textDebtInvitedRemovedEN, lang), langText(textDebtInvitedRemoved, textDebtInvitedRemovedEN, lang)
	case cbDebtDrop:
		_, err = h.debts.DropDuplicate(requestCtx, id, userID)
		card, note = langText(textDuplicateDropped, textDuplicateDroppedEN, lang), langText(textDuplicateDropped, textDuplicateDroppedEN, lang)
	case cbDebtReject:
		var d domain.Debt
		d, err = h.debts.Reject(requestCtx, id, userID)
		card, note = inviteCard(d, lang)+"\n\n"+langText(textCardRejected, textCardRejectedEN, lang), langText(textCardRejected, textCardRejectedEN, lang)
	case cbPaymentAccept:
		var d domain.Debt
		var payment domain.DebtPayment
		payment, d, err = h.debts.ConfirmPayment(requestCtx, id, userID)
		card, note = paymentCard(d, payment, lang)+"\n\n"+langText(textCardPayAccepted, textCardPayAcceptedEN, lang), langText(textCardPayAccepted, textCardPayAcceptedEN, lang)
	case cbPaymentReject:
		var d domain.Debt
		var payment domain.DebtPayment
		payment, d, err = h.debts.RejectPayment(requestCtx, id, userID)
		card, note = paymentCard(d, payment, lang)+"\n\n"+langText(textCardPayRejected, textCardPayRejectedEN, lang), langText(textCardPayRejected, textCardPayRejectedEN, lang)
	}
	h.logger.Info("нажатие кнопки долга", "user_id", userID, "action", action, "id", id, "from_list", fromList, "error", errText(err))
	if err != nil {
		h.answer(ctx, b, q.ID, h.userError(err, userID, lang), true)
		if message != nil && fromList && (errors.Is(err, domain.ErrSettlementStale) || errors.Is(err, domain.ErrSettlementNotFound)) {
			h.refreshDebts(requestCtx, b, message, userID)
		} else if message != nil && !fromList && (errors.Is(err, domain.ErrInviteNotFound) || errors.Is(err, domain.ErrPaymentNotFound) || errors.Is(err, domain.ErrSettlementNotFound) || errors.Is(err, domain.ErrSettlementStale)) {
			if errors.Is(err, domain.ErrSettlementStale) {
				h.editCard(requestCtx, b, message, langText(textSettlementStale, textSettlementStaleEN, lang))
			}
			h.dropButtons(requestCtx, b, message)
		}
		return
	}
	h.answer(ctx, b, q.ID, note, false)
	if message == nil {
		return
	}
	if fromList {
		h.refreshDebts(requestCtx, b, message, userID)
		return
	}
	h.editCard(requestCtx, b, message, card)
}

func (h *Handler) editCard(ctx context.Context, b *bot.Bot, message *models.Message, text string) {
	if _, err := b.EditMessageText(ctx, &bot.EditMessageTextParams{ChatID: message.Chat.ID, MessageID: message.ID, Text: text, ParseMode: models.ParseModeHTML}); err != nil {
		h.logger.Warn("не удалось обновить карточку долга", "error", err)
	}
}

func (h *Handler) offerDuplicates(ctx context.Context, b *bot.Bot, chatID, userID, id int64, lang string) {
	similar, err := h.debts.Duplicates(ctx, id, userID)
	if err != nil {
		h.logger.Warn("не удалось найти похожие долги", "error", err, "user_id", userID)
		return
	}
	if len(similar) == 0 {
		return
	}
	names := make([]string, 0, len(similar))
	rows := make([][]models.InlineKeyboardButton, 0, len(similar)+1)
	for _, d := range similar {
		names = append(names, "«"+html.EscapeString(d.Counterparty)+" — "+html.EscapeString(debtSum(d, lang))+"»")
		rows = append(rows, []models.InlineKeyboardButton{{Style: "danger", Text: fitName(d.Counterparty, func(name string) string {
			return fmt.Sprintf(langText(buttonDuplicateDrop, buttonDuplicateDropEN, lang), name+" — "+debtSum(d, lang))
		}), CallbackData: callback(cbDebtDrop, d.ID, false)}})
	}
	rows = append(rows, []models.InlineKeyboardButton{{Text: langText(buttonDuplicateKeep, buttonDuplicateKeepEN, lang), CallbackData: callback(cbDebtKeep, id, false)}})
	text := fmt.Sprintf(langText(textDuplicateFound, textDuplicateFoundEN, lang), strings.Join(names, ", "))
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: text, ParseMode: models.ParseModeHTML, ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: rows}}); err != nil {
		h.logger.Error("не удалось отправить сообщение в Telegram", "error", err)
	}
}

func (h *Handler) refreshDebts(ctx context.Context, b *bot.Bot, message *models.Message, userID int64) {
	text, rows, err := h.debtsScreen(ctx, userID)
	if err != nil {
		h.logger.Error("не удалось обновить раздел долгов", "error", err, "user_id", userID)
		return
	}
	if len(screenParts(text)) > 1 {
		h.dropButtons(ctx, b, message)
		h.sendDebts(ctx, b, message.Chat.ID, userID)
		return
	}
	if h.richDebts(ctx, userID) {
		_, err := b.EditMessageText(ctx, &bot.EditMessageTextParams{ChatID: message.Chat.ID, MessageID: message.ID, RichMessage: &models.InputRichMessage{HTML: richDebtsHTML(text, rows)}})
		if err == nil {
			return
		}
		if !richUnsupported(err) {
			h.logger.Warn("не удалось обновить rich-сообщение долгов", "error", err)
			return
		}
		h.logger.Warn("rich-сообщение не поддержано, обновляю обычным", "error", err)
	}
	params := &bot.EditMessageTextParams{ChatID: message.Chat.ID, MessageID: message.ID, Text: text, ParseMode: models.ParseModeHTML}
	if len(rows) > 0 {
		params.ReplyMarkup = classicDebtsKeyboard(rows)
	}
	if _, err := b.EditMessageText(ctx, params); err != nil {
		h.logger.Warn("не удалось обновить раздел долгов", "error", err)
	}
}

func (h *Handler) dropButtons(ctx context.Context, b *bot.Bot, message *models.Message) {
	if _, err := b.EditMessageReplyMarkup(ctx, &bot.EditMessageReplyMarkupParams{ChatID: message.Chat.ID, MessageID: message.ID}); err != nil {
		h.logger.Warn("не удалось убрать кнопки", "error", err)
	}
}

func (h *Handler) answer(ctx context.Context, b *bot.Bot, id, text string, alert bool) {
	if _, err := b.AnswerCallbackQuery(ctx, &bot.AnswerCallbackQueryParams{CallbackQueryID: id, Text: text, ShowAlert: alert}); err != nil {
		h.logger.Warn("не удалось ответить на нажатие кнопки", "error", err)
	}
}

func (h *Handler) userError(err error, userID int64, lang string) string {
	switch {
	case errors.Is(err, domain.ErrSavedButUndelivered):
		return langText(domain.ErrSavedButUndelivered.Error()+textSavedUndelivered, textSavedUndeliveredEN, lang)
	case errors.Is(err, domain.ErrInviteNotFound):
		return langText(textInviteGone, textInviteGoneEN, lang)
	case errors.Is(err, domain.ErrPaymentNotFound):
		return langText(textPaymentGone, textPaymentGoneEN, lang)
	case errors.Is(err, domain.ErrSettlementNotFound):
		return langText(textSettlementNotFound, textSettlementNotFoundEN, lang)
	case errors.Is(err, domain.ErrSettlementStale):
		return langText(textSettlementStale, textSettlementStaleEN, lang)
	case errors.Is(err, domain.ErrSettlementPending):
		return langText(textSettlementPending, textSettlementPendingEN, lang)
	case errors.Is(err, domain.ErrDebtNotFound), errors.Is(err, domain.ErrDebtOverpaid), errors.Is(err, domain.ErrDebtBelowRepaid), errors.Is(err, domain.ErrAlreadyInvited):
		return err.Error()
	case errors.Is(err, domain.ErrValidation):
		return strings.TrimPrefix(err.Error(), domain.ErrValidation.Error()+": ")
	}
	h.logger.Error("не удалось выполнить действие с долгом", "error", err, "user_id", userID)
	return langText(textUnavailable, textUnavailableEN, lang)
}

func (h *Handler) creditUserError(err error, lang string) string {
	if errors.Is(err, domain.ErrCreditPaymentNotFound) {
		return langText(textCreditPaymentUnavailable, textCreditPaymentUnavailableEN, lang)
	}
	if errors.Is(err, domain.ErrValidation) {
		return strings.TrimPrefix(err.Error(), domain.ErrValidation.Error()+": ")
	}
	h.logger.Error("не удалось записать платёж по кредиту", "error", err)
	return langText(textUnavailable, textUnavailableEN, lang)
}

const (
	sentListCallback     = "debts:sent"
	sentListEditCallback = "debts:sent:e"
)

func (h *Handler) handleSentListCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) bool {
	if q.Data != sentListCallback && q.Data != sentListEditCallback {
		return false
	}
	h.answer(ctx, b, q.ID, "", false)
	if h.debts == nil || q.Message.Message == nil || q.Message.Message.Chat.Type != models.ChatTypePrivate {
		return true
	}
	lang := h.language(ctx, q.From.ID)
	list, err := h.debts.List(ctx, domain.DebtFilter{UserID: q.From.ID})
	if err != nil {
		h.sendWithMenu(ctx, b, q.From.ID, h.userError(err, q.From.ID, lang))
		return true
	}
	text, rows := langText(textSentChoose, textSentChooseEN, lang), make([][]models.InlineKeyboardButton, 0, len(list.Outgoing))
	for _, d := range list.Outgoing {
		label := fitName(d.Counterparty, func(name string) string {
			return fmt.Sprintf(langText(buttonSentItem, buttonSentItemEN, lang), name, debtAmount(d.Remaining, d.Currency))
		})
		if comment := strings.TrimSpace(d.Comment); comment != "" {
			label = truncateRunes(label+" · "+comment, 40)
		}
		if linkOnly(d) {
			label = buttonSentLink + label
		}
		rows = append(rows, []models.InlineKeyboardButton{{Text: label, CallbackData: callback(cbDebtSent, d.ID, false)}})
	}
	if len(rows) == 0 {
		text = langText(textSentNone, textSentNoneEN, lang)
	}
	h.showCard(ctx, b, q.Message.Message, q.Data == sentListEditCallback, text, rows[:min(len(rows), maxDebtButtons)])
	return true
}

func (h *Handler) showUnsentDebt(ctx context.Context, b *bot.Bot, message *models.Message, userID, id int64, lang string) {
	if message == nil {
		return
	}
	d, err := h.debts.Get(ctx, id, userID)
	if err != nil || d.CreatedBy != userID || d.Status != domain.DebtPersonal {
		h.showCard(ctx, b, message, false, langText(textUnsentDebtGone, textUnsentDebtGoneEN, lang), nil)
		return
	}
	text := fmt.Sprintf(langText(textUnsentDebtCard, textUnsentDebtCardEN, lang), html.EscapeString(d.Counterparty), html.EscapeString(debtSum(d, lang)))
	if comment := strings.TrimSpace(d.Comment); comment != "" {
		text += fmt.Sprintf(langText(textSentFor, textSentForEN, lang), html.EscapeString(comment))
	}
	h.showCard(ctx, b, message, false, text, [][]models.InlineKeyboardButton{
		{{Text: langText(buttonUnsentDebtSend, buttonUnsentDebtSendEN, lang), CallbackData: callback(cbDebtLink, id, false)}},
		{{Text: langText(buttonDebtRemove, buttonDebtRemoveEN, lang), Style: "danger", CallbackData: callback(cbDebtUnsentRemove, id, false)}},
	})
}

func (h *Handler) showSent(ctx context.Context, b *bot.Bot, message *models.Message, userID, id int64, edit bool, token string, lang string) {
	d, err := h.debts.Get(ctx, id, userID)
	onlyLink := linkOnly(d)
	if err != nil || d.CreatedBy != userID || d.Status != domain.DebtPending && !onlyLink {
		h.showCard(ctx, b, message, edit, langText(textSentGone, textSentGoneEN, lang), nil)
		return
	}
	list, err := h.debts.List(ctx, domain.DebtFilter{UserID: userID})
	if err != nil {
		h.showCard(ctx, b, message, edit, h.userError(err, userID, lang), nil)
		return
	}
	name, amount := html.EscapeString(d.Counterparty), html.EscapeString(debtAmount(d.Remaining, d.Currency))
	who := fmt.Sprintf(langText(textSentOwedToMe, textSentOwedToMeEN, lang), name, amount)
	if d.Direction == domain.IOwe {
		who = fmt.Sprintf(langText(textSentIOwe, textSentIOweEN, lang), name, amount)
	}
	card, timestamp := langText(textSentCard, textSentCardEN, lang), langText(textSentAt, textSentAtEN, lang)
	if onlyLink {
		card, timestamp = langText(textSentLinkCard, textSentLinkCardEN, lang), langText(textSentLinkCreatedAt, textSentLinkCreatedAtEN, lang)
	}
	text := fmt.Sprintf(card, who)
	if comment := strings.TrimSpace(d.Comment); comment != "" {
		text += fmt.Sprintf(langText(textSentFor, textSentForEN, lang), html.EscapeString(comment))
	}
	if at, ok := debt.SentAt(d); ok {
		text += fmt.Sprintf(timestamp, at.In(h.service.Location()).Format(langText(textTimeLayout, textTimeLayoutEN, lang)))
	}
	var rows [][]models.InlineKeyboardButton
	if onlyLink {
		text += langText(textSentLinkOnly, textSentLinkOnlyEN, lang)
		if d.InviteExpired {
			text += langText(textSentLinkExpired, textSentLinkExpiredEN, lang)
		}
		if token != "" {
			text += langText(textSentLinkReady, textSentLinkReadyEN, lang)
			button := shareButton(langText(buttonInviteShare, buttonInviteShareEN, lang), invitePrefix+token)
			button.Style = "primary"
			rows = append(rows, []models.InlineKeyboardButton{button})
		} else {
			text += langText(textSentLinkChoose, textSentLinkChooseEN, lang)
			rows = append(rows, []models.InlineKeyboardButton{{Style: "primary", Text: langText(buttonUnsentDebtSend, buttonUnsentDebtSendEN, lang), CallbackData: callback(cbDebtLink, d.ID, false)}})
			if h.botUsername != "" {
				text += langText(textSentLinkShare, textSentLinkShareEN, lang)
				rows = append(rows, []models.InlineKeyboardButton{shareButton(langText(buttonInviteShare, buttonInviteShareEN, lang), debtShareQuery(d))})
			}
		}
	} else {
		text += fmt.Sprintf(langText(textSentWaiting, textSentWaitingEN, lang), name)
		rows = append(rows, []models.InlineKeyboardButton{{Style: "primary", Text: fitName(d.Counterparty, func(name string) string {
			return fmt.Sprintf(langText(buttonSentRemind, buttonSentRemindEN, lang), name)
		}), CallbackData: callback(cbDebtRemind, d.ID, false)}})
	}
	text += langText(textSentWithdrawHint, textSentWithdrawHintEN, lang)
	rows = append(rows,
		[]models.InlineKeyboardButton{{Text: langText(buttonSentWithdraw, buttonSentWithdrawEN, lang), CallbackData: callback(cbDebtCancel, d.ID, false)}},
		[]models.InlineKeyboardButton{{Text: langText(buttonDebtRemove, buttonDebtRemoveEN, lang), Style: "danger", CallbackData: callback(cbDebtInvitedRemove, d.ID, false)}},
	)
	if len(list.Outgoing) > 1 {
		rows = append(rows, []models.InlineKeyboardButton{{Text: langText(buttonSentAll, buttonSentAllEN, lang), CallbackData: sentListEditCallback}})
	}
	h.showCard(ctx, b, message, edit, text, rows)
}

func (h *Handler) showCard(ctx context.Context, b *bot.Bot, message *models.Message, edit bool, text string, rows [][]models.InlineKeyboardButton) {
	markup := models.InlineKeyboardMarkup{InlineKeyboard: rows}
	if rows == nil {
		markup.InlineKeyboard = [][]models.InlineKeyboardButton{}
	}
	if edit && message != nil {
		if _, err := b.EditMessageText(ctx, &bot.EditMessageTextParams{ChatID: message.Chat.ID, MessageID: message.ID, Text: text, ParseMode: models.ParseModeHTML, ReplyMarkup: markup}); err != nil {
			h.logger.Warn("не удалось обновить карточку отправленного долга", "error", err)
		}
		return
	}
	if message == nil {
		return
	}
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: message.Chat.ID, Text: text, ParseMode: models.ParseModeHTML, ReplyMarkup: markup}); err != nil {
		h.logger.Warn("не удалось показать отправленный долг", "error", err)
	}
}

func truncateRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit-1]) + "…"
}

func (h *Handler) remindSent(ctx context.Context, b *bot.Bot, q *models.CallbackQuery, message *models.Message, userID, id int64) {
	lang := h.language(ctx, userID)
	d, next, err := h.debts.RemindInvite(ctx, id, userID)
	h.logger.Info("напоминание о долге", "user_id", userID, "id", id, "error", errText(err))
	switch {
	case errors.Is(err, debt.ErrReminderTooSoon):
		h.answer(ctx, b, q.ID, fmt.Sprintf(langText(textSentTooSoon, textSentTooSoonEN, lang), d.Counterparty, next.In(h.service.Location()).Format(langText(textTimeLayout, textTimeLayoutEN, lang))), true)
	case err != nil:
		h.answer(ctx, b, q.ID, h.userError(err, userID, lang), true)
		h.showSent(ctx, b, message, userID, id, true, "", lang)
	default:
		h.answer(ctx, b, q.ID, fmt.Sprintf(langText(textSentReminded, textSentRemindedEN, lang), d.Counterparty), false)
	}
}
