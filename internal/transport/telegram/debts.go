package telegram

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"time"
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
	cbDebtSent          = "debt_sent"
	cbDebtRemind        = "debt_remind"
	cbDebtDrop          = "debt_drop"
	cbDebtKeep          = "debt_keep"
	cbDebtSend          = "debt_send"
	cbCreditPaid        = "credit_paid"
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
	if h.debts == nil {
		return textSectionUnavailable, nil, nil
	}
	list, err := h.debts.List(ctx, domain.DebtFilter{UserID: userID})
	if err != nil {
		return "", nil, err
	}
	rows := debtsKeyboard(list, userID)
	if row := h.paymentRow(ctx, userID, list); row != nil {
		rows = append(rows, row)
	}
	if h.receipts != nil {
		label := "🧾 Открыть чеки"
		if open, err := h.receipts.ListCollaborations(ctx, userID); err == nil && len(open) > 0 {
			label = fmt.Sprintf("🧾 Открыть чеки · незавершённых: %d", len(open))
		}
		rows = append([][]models.InlineKeyboardButton{{{Style: "primary", Text: label, CallbackData: receiptListCallback}}}, rows...)
	}
	return formatDebts(list, userID, h.service.Today()), rows, nil
}

func (h *Handler) sendDebts(ctx context.Context, b *bot.Bot, chatID, userID int64) {
	text, rows, err := h.debtsScreen(ctx, userID)
	if err != nil {
		h.logger.Error("не удалось подготовить ответ меню", "error", err, "user_id", userID, "action", actionDebts)
		h.sendWithMenu(ctx, b, chatID, textMenuFailed)
		return
	}
	if h.debts == nil {
		h.sendWithMenu(ctx, b, chatID, text)
		return
	}
	parts := screenParts(text)
	if len(rows) > 0 && len(parts) == 1 {
		h.sendDebtKeyboard(ctx, b, chatID, textDebtsMenu, debtsMenuKeyboard())
	}
	for i, part := range parts[:len(parts)-1] {
		params := &bot.SendMessageParams{ChatID: chatID, Text: part, ParseMode: models.ParseModeHTML}
		if i == 0 && len(rows) > 0 {
			params.ReplyMarkup = debtsMenuKeyboard()
		}
		if _, err := b.SendMessage(ctx, params); err != nil {
			h.logger.Error("не удалось отправить сообщение в Telegram", "error", err)
			return
		}
	}
	last := parts[len(parts)-1]
	if len(rows) == 0 {
		h.sendDebtKeyboard(ctx, b, chatID, last, debtsMenuKeyboard())
		return
	}
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: last, ParseMode: models.ParseModeHTML, ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: rows}}); err != nil {
		h.logger.Error("не удалось отправить сообщение в Telegram", "error", err)
	}
}

func screenParts(text string) []string {
	var parts []string
	var current []string
	size := 0
	for _, line := range strings.Split(text, "\n") {
		length := utf8.RuneCountInString(line) + 1
		if size+length > maxScreenRunes && len(current) > 0 {
			parts = append(parts, strings.Join(current, "\n"))
			current, size = nil, 0
		}
		current = append(current, line)
		size += length
	}
	return append(parts, strings.Join(current, "\n"))
}

func inviteToken(text string) (string, bool) {
	fields := strings.Fields(text)
	if len(fields) != 2 || strings.SplitN(strings.ToLower(fields[0]), "@", 2)[0] != "/start" || !strings.HasPrefix(fields[1], invitePrefix) {
		return "", false
	}
	return strings.TrimPrefix(fields[1], invitePrefix), true
}

func (h *Handler) claimInvite(ctx context.Context, b *bot.Bot, m *models.Message, token string) {
	if h.debts == nil {
		h.send(ctx, b, m.Chat.ID, textSectionUnavailable)
		return
	}
	if err := h.service.UpsertUser(ctx, m.From.ID, fullName(m.From.FirstName, m.From.LastName)); err != nil {
		h.logger.Error("не удалось сохранить данные пользователя Telegram", "error", err)
		h.send(ctx, b, m.Chat.ID, textUnavailable)
		return
	}
	d, err := h.debts.Claim(ctx, token, m.From.ID)
	if err != nil {
		h.send(ctx, b, m.Chat.ID, h.userError(err, m.From.ID))
		return
	}
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: m.Chat.ID, Text: inviteCard(d), ParseMode: models.ParseModeHTML, ReplyMarkup: inviteButtons(d)}); err != nil {
		h.logger.Error("не удалось отправить сообщение в Telegram", "error", err)
	}
}

// offerInvites предлагает отправить долги, записанные одним сообщением, по очереди: клавиатура внизу одна.
func (h *Handler) offerInvites(ctx context.Context, b *bot.Bot, chatID, userID int64, ids []int64) {
	if len(ids) == 0 {
		return
	}
	release := h.inviteLock(userID)
	defer release()
	h.offerInvite(ctx, b, chatID, userID, ids[0], inviteBatch{next: ids[1:], number: 1, total: len(ids)})
}

// offerInvite показывает, как отправить долг. Вызывающий держит inviteLock пользователя.
func (h *Handler) offerInvite(ctx context.Context, b *bot.Bot, chatID, userID, debtID int64, batch inviteBatch) {
	token, d, err := h.debts.CreateInvite(ctx, debtID, userID)
	if err != nil {
		h.sendWithMenu(ctx, b, chatID, h.userError(err, userID))
		h.continueBatch(ctx, b, chatID, userID, batch, 0)
		return
	}
	partners, err := h.debts.QuickPartners(ctx, debtID, userID)
	if err != nil {
		h.logger.Warn("не удалось подобрать частых собеседников", "error", err, "user_id", userID)
		partners = nil
	}
	// Кому уже ушла доля из этой же очереди, второй раз среди недавних не показываем.
	var fresh []domain.DebtPartner
	for _, partner := range partners {
		if !batch.excludes(partner.UserID) {
			fresh = append(fresh, partner)
		}
	}
	partners = fresh
	name, sum := html.EscapeString(d.Counterparty), html.EscapeString(debtSum(d))
	pick := debtID <= math.MaxInt32
	if !pick {
		h.offerInline(ctx, b, chatID, d, token, partners)
		h.continueBatch(ctx, b, chatID, userID, batch, 0)
		return
	}
	// Кому отправить, выбирается кнопками внизу: недавние — сразу в бот, из контактов — в бот, если
	// человек им пользуется, а иначе бот предложит приглашение ссылкой.
	matched := namedPartner(partners, d.Counterparty)
	if matched > 0 {
		partners = append([]domain.DebtPartner{partners[matched]}, append(partners[:matched:matched], partners[matched+1:]...)...)
	}
	if len(partners) > maxRecentPartners {
		partners = partners[:maxRecentPartners]
	}
	prompt := fmt.Sprintf(textInviteChoose, name, sum)
	if batch.total > 1 {
		prompt = fmt.Sprintf(textInviteBatch, batch.number, batch.total) + prompt
	}
	if len(partners) > 0 {
		prompt += textInviteChooseRecent
	}
	prompt += textInviteChooseContact
	if hasComments(d) {
		prompt += textInviteComments
	}
	// В вопросе над недавними только сумма: имя из записи легко спутать с подписью кнопки.
	invite := newPendingInvite(debtID, sum, prompt, partners)
	invite.batch = batch
	invite.listing = matched >= 0
	h.rememberInvite(userID, invite)
	h.sendInviteStep(ctx, b, chatID, invite)
}

// offerInline — запасной путь для долгов, чей id не помещается в кнопку контактов: недавние и ссылка
// приходят кнопками в сообщении, поэтому несколько таких долгов друг другу не мешают.
func (h *Handler) offerInline(ctx context.Context, b *bot.Bot, chatID int64, d domain.Debt, token string, partners []domain.DebtPartner) {
	link := h.inviteLink(token)
	name, sum := html.EscapeString(d.Counterparty), html.EscapeString(debtSum(d))
	if link == "" && len(partners) == 0 {
		h.sendWithMenu(ctx, b, chatID, textMenuFailed)
		return
	}
	debtID := d.ID
	text := fmt.Sprintf(textInviteHowNoPick, name, sum)
	rows := make([][]models.InlineKeyboardButton, 0, len(partners)+1)
	for _, partner := range partners {
		rows = append(rows, []models.InlineKeyboardButton{{Text: fmt.Sprintf(buttonQuickSend, partnerTitle(partner)), CallbackData: sendCallback(debtID, partner.UserID)}})
	}
	if link != "" {
		rows = append(rows, []models.InlineKeyboardButton{shareButton(buttonInviteShare, invitePrefix+token)})
	}
	if len(rows) > 0 {
		header := fmt.Sprintf(textInviteShareTitle, name, sum)
		if len(partners) > 0 {
			header = fmt.Sprintf(textInviteQuick, name, sum)
		}
		if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: header, ParseMode: models.ParseModeHTML, ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: rows}}); err != nil {
			h.logger.Error("не удалось отправить сообщение в Telegram", "error", err)
			return
		}
		text = ""
	}
	if hasComments(d) {
		text += textInviteComments
	}
	text = strings.TrimLeft(text, "\n")
	if text == "" {
		return
	}
	disabled := true
	params := &bot.SendMessageParams{ChatID: chatID, Text: text, ParseMode: models.ParseModeHTML, LinkPreviewOptions: &models.LinkPreviewOptions{IsDisabled: &disabled}}
	if _, err := b.SendMessage(ctx, params); err != nil {
		h.logger.Error("не удалось отправить сообщение в Telegram", "error", err)
	}
}

func (h *Handler) inviteShared(ctx context.Context, b *bot.Bot, m *models.Message) {
	release := h.inviteLock(m.From.ID)
	defer release()
	// Очередь продолжается, только если контакт выбран для того долга, который бот сейчас предлагал.
	var batch inviteBatch
	if invite, ok := h.pendingInvite(m.From.ID); ok && m.UsersShared != nil && invite.debtID == int64(m.UsersShared.RequestID) {
		batch = invite.batch
	}
	h.forgetInvite(m.From.ID)
	shared := m.UsersShared
	if h.debts == nil || len(shared.Users) == 0 {
		h.sendWithMenu(ctx, b, m.Chat.ID, textBack)
		return
	}
	debtID, inviteeID := int64(shared.RequestID), shared.Users[0].UserID
	token, d, delivered, err := h.debts.InviteUser(ctx, debtID, m.From.ID, inviteeID)
	h.logger.Info("выбор контакта для долга", "user_id", m.From.ID, "id", debtID, "partner_id", inviteeID, "delivered", delivered, "error", errText(err))
	if err != nil {
		h.sendWithMenu(ctx, b, m.Chat.ID, h.userError(err, m.From.ID))
		h.retryInBatch(ctx, b, m.Chat.ID, m.From.ID, debtID, batch)
		return
	}
	h.reportInvite(ctx, b, m.Chat.ID, token, d, delivered)
	h.continueBatch(ctx, b, m.Chat.ID, m.From.ID, batch, inviteeID)
}

func (h *Handler) reportInvite(ctx context.Context, b *bot.Bot, chatID int64, token string, d domain.Debt, delivered bool) {
	defer h.askPaymentDetails(ctx, b, chatID, d)
	name := who(d, textEventAccount)
	if delivered {
		h.sendMenuMessage(ctx, b, chatID, fmt.Sprintf(textInviteSent, name), models.ParseModeHTML)
		return
	}
	text := fmt.Sprintf(textInviteNotSent, name)
	link := h.inviteLink(token)
	if link == "" {
		h.sendMenuMessage(ctx, b, chatID, text+textInviteNoLink, models.ParseModeHTML)
		return
	}
	// Первое сообщение возвращает основное меню, второе несёт кнопку: у одного сообщения не может быть обеих клавиатур.
	h.sendMenuMessage(ctx, b, chatID, text, models.ParseModeHTML)
	params := &bot.SendMessageParams{ChatID: chatID, Text: textInviteShare, ReplyMarkup: models.InlineKeyboardMarkup{
		InlineKeyboard: [][]models.InlineKeyboardButton{{shareButton(buttonInviteShare, invitePrefix+token)}},
	}}
	if _, err := b.SendMessage(ctx, params); err != nil {
		h.logger.Error("не удалось отправить сообщение в Telegram", "error", err)
	}
}

// shareText — сообщение от имени отправителя второму человеку: без рода, чтобы подходило любому.
func shareText(d domain.Debt) string {
	due := ""
	if d.DueAt != nil {
		due = fmt.Sprintf(textShareDue, d.DueAt.Format("02.01.2006"))
	}
	format := textShareOwedToMe
	if d.Direction == domain.IOwe {
		format = textShareIOwe
	}
	return fmt.Sprintf(format, debtAmount(d.Remaining, d.Currency), due)
}

func (h *Handler) quickSend(ctx context.Context, b *bot.Bot, q *models.CallbackQuery, message *models.Message, debtID, partnerID int64) {
	userID := q.From.ID
	token, d, delivered, err := h.debts.SendToPartner(ctx, debtID, userID, partnerID)
	h.logger.Info("нажатие кнопки долга", "user_id", userID, "action", cbDebtSend, "id", debtID, "partner_id", partnerID, "delivered", delivered, "error", errText(err))
	if err != nil {
		h.answer(ctx, b, q.ID, h.userError(err, userID), true)
		return
	}
	h.answer(ctx, b, q.ID, "", false)
	chatID := userID
	if message != nil {
		chatID = message.Chat.ID
		account := d.Account
		if account == "" {
			account = d.Counterparty
		}
		h.editCard(ctx, b, message, fmt.Sprintf(textInviteQuickDone, html.EscapeString(d.Counterparty), html.EscapeString(debtSum(d)), html.EscapeString(account)))
	}
	h.reportInvite(ctx, b, chatID, token, d, delivered)
}

func partnerTitle(partner domain.DebtPartner) string {
	name := strings.TrimSpace(partner.Name)
	label := strings.TrimSpace(partner.Label)
	switch {
	case label == "" && name == "":
		return strconv.FormatInt(partner.UserID, 10)
	case label == "" || normalizeTitle(label) == normalizeTitle(name):
		if name == "" {
			return label
		}
		return name
	case name == "":
		return label
	}
	return label + " (" + name + ")"
}

func normalizeTitle(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(value), " "))
}

func sendCallback(debtID, partnerID int64) string {
	return cbDebtSend + ":" + strconv.FormatInt(debtID, 10) + ":" + strconv.FormatInt(partnerID, 10)
}

func parseSendCallback(data string) (int64, int64, bool) {
	parts := strings.Split(data, ":")
	if len(parts) != 3 || parts[0] != cbDebtSend {
		return 0, 0, false
	}
	debtID, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || debtID <= 0 {
		return 0, 0, false
	}
	partnerID, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || partnerID <= 0 {
		return 0, 0, false
	}
	return debtID, partnerID, true
}

func (h *Handler) handleCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) {
	if q.Data == cbBudgetShow || q.Data == cbBudgetHide {
		h.toggleBudget(ctx, b, q)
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
	message := q.Message.Message
	if err := h.service.UpsertUser(requestCtx, userID, fullName(q.From.FirstName, q.From.LastName)); err != nil {
		h.logger.Error("не удалось сохранить данные пользователя Telegram", "error", err)
		h.answer(ctx, b, q.ID, textUnavailable, true)
		return
	}
	if creditAction {
		payment, expense, err := h.credits.ConfirmPayment(requestCtx, id, userID)
		if err != nil {
			h.answer(ctx, b, q.ID, h.creditUserError(err), true)
			if message != nil {
				h.dropButtons(requestCtx, b, message)
			}
			return
		}
		h.answer(ctx, b, q.ID, "Расход записан", false)
		if message != nil {
			h.editCard(requestCtx, b, message, fmt.Sprintf("✅ Платёж по кредиту «%s» отмечен.\nРасход %s записан за %s.",
				html.EscapeString(payment.CreditName), rubles(expense.Amount), expense.SpentAt.Format("02.01.2006")))
		}
		return
	}
	if quick {
		h.quickSend(requestCtx, b, q, message, debtID, partnerID)
		return
	}
	if action == cbDebtLink {
		h.answer(ctx, b, q.ID, "", false)
		if message != nil {
			h.offerInvites(requestCtx, b, message.Chat.ID, userID, []int64{id})
		}
		return
	}
	if action == cbDebtSent {
		h.answer(ctx, b, q.ID, "", false)
		h.showSent(requestCtx, b, message, userID, id, !fromList)
		return
	}
	if action == cbDebtRemind {
		h.remindSent(requestCtx, b, q, message, userID, id)
		return
	}
	if action == cbDebtKeep {
		h.answer(ctx, b, q.ID, textDuplicateKept, false)
		if message != nil {
			h.editCard(requestCtx, b, message, textDuplicateKept)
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
			card = fmt.Sprintf(textSettlementOutgoing, html.EscapeString(request.Counterparty))
			note = "Предложение объединить долги отправлено."
		}
	case cbSettlementAccept, cbSettlementReject:
		accept := action == cbSettlementAccept
		var request domain.DebtSettlementRequest
		request, err = h.debts.RespondSettlement(requestCtx, id, userID, accept)
		if err == nil {
			if request.Kind == domain.SettlementIncrease && accept {
				card, note = "✅ Добавление к существующему долгу подтверждено.", "Изменение долга подтверждено."
			} else if request.Kind == domain.SettlementIncrease {
				card, note = fmt.Sprintf(textSettlementIncreaseRejected, html.EscapeString(request.Counterparty), html.EscapeString(debtAmount(request.AdditionalAmount, request.Currency))), "Предложение отклонено."
			} else if accept {
				card, note = "✅ Долги объединены в один.", "Долги объединены."
			} else {
				card, note = "✖️ Предложение объединить долги отклонено. Долги не изменены.", "Предложение отклонено."
			}
		}
	case cbDebtAccept, cbDebtAcceptPaid:
		var d domain.Debt
		d, err = h.debts.Accept(requestCtx, id, userID, action == cbDebtAcceptPaid)
		card, note = inviteCard(d)+"\n\n"+textCardAccepted, textCardAccepted
		if err == nil && message != nil {
			defer h.offerDuplicates(requestCtx, b, message.Chat.ID, userID, id)
		}
	case cbDebtCancel:
		var d domain.Debt
		d, err = h.debts.CancelInvite(requestCtx, id, userID)
		card, note = fmt.Sprintf(textDebtWithdrawn, html.EscapeString(d.Counterparty), html.EscapeString(debtAmount(d.Remaining, d.Currency))), "Запрос отозван"
	case cbDebtDrop:
		_, err = h.debts.DropDuplicate(requestCtx, id, userID)
		card, note = textDuplicateDropped, textDuplicateDropped
	case cbDebtReject:
		var d domain.Debt
		d, err = h.debts.Reject(requestCtx, id, userID)
		card, note = inviteCard(d)+"\n\n"+textCardRejected, textCardRejected
	case cbPaymentAccept:
		var d domain.Debt
		var payment domain.DebtPayment
		payment, d, err = h.debts.ConfirmPayment(requestCtx, id, userID)
		card, note = paymentCard(d, payment)+"\n\n"+textCardPayAccepted, textCardPayAccepted
	case cbPaymentReject:
		var d domain.Debt
		var payment domain.DebtPayment
		payment, d, err = h.debts.RejectPayment(requestCtx, id, userID)
		card, note = paymentCard(d, payment)+"\n\n"+textCardPayRejected, textCardPayRejected
	}
	// Нажатия пишутся в лог с результатом: по нему видно, дошла ли кнопка и почему не сработала.
	h.logger.Info("нажатие кнопки долга", "user_id", userID, "action", action, "id", id, "from_list", fromList, "error", errText(err))
	if err != nil {
		h.answer(ctx, b, q.ID, h.userError(err, userID), true)
		if message != nil && fromList && (errors.Is(err, domain.ErrSettlementStale) || errors.Is(err, domain.ErrSettlementNotFound)) {
			h.refreshDebts(requestCtx, b, message, userID)
		} else if message != nil && !fromList && (errors.Is(err, domain.ErrInviteNotFound) || errors.Is(err, domain.ErrPaymentNotFound) || errors.Is(err, domain.ErrSettlementNotFound) || errors.Is(err, domain.ErrSettlementStale)) {
			if errors.Is(err, domain.ErrSettlementStale) {
				h.editCard(requestCtx, b, message, textSettlementStale)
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

func (h *Handler) offerDuplicates(ctx context.Context, b *bot.Bot, chatID, userID, id int64) {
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
		names = append(names, "«"+html.EscapeString(d.Counterparty)+" — "+html.EscapeString(debtSum(d))+"»")
		rows = append(rows, []models.InlineKeyboardButton{{Style: "danger", Text: fitName(d.Counterparty, func(name string) string { return fmt.Sprintf(buttonDuplicateDrop, name+" — "+debtSum(d)) }), CallbackData: callback(cbDebtDrop, d.ID, false)}})
	}
	rows = append(rows, []models.InlineKeyboardButton{{Text: buttonDuplicateKeep, CallbackData: callback(cbDebtKeep, id, false)}})
	text := fmt.Sprintf(textDuplicateFound, strings.Join(names, ", "))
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
	params := &bot.EditMessageTextParams{ChatID: message.Chat.ID, MessageID: message.ID, Text: text, ParseMode: models.ParseModeHTML}
	if len(rows) > 0 {
		params.ReplyMarkup = models.InlineKeyboardMarkup{InlineKeyboard: rows}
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

func (h *Handler) userError(err error, userID int64) string {
	switch {
	case errors.Is(err, domain.ErrSavedButUndelivered):
		return domain.ErrSavedButUndelivered.Error() + "; не повторяйте действие"
	case errors.Is(err, domain.ErrInviteNotFound):
		return textInviteGone
	case errors.Is(err, domain.ErrPaymentNotFound):
		return textPaymentGone
	case errors.Is(err, domain.ErrSettlementNotFound):
		return "Это предложение уже обработано или не найдено."
	case errors.Is(err, domain.ErrSettlementStale):
		return textSettlementStale
	case errors.Is(err, domain.ErrSettlementPending):
		return "По этим долгам уже ждёт ответа другое предложение."
	case errors.Is(err, domain.ErrDebtNotFound), errors.Is(err, domain.ErrDebtOverpaid), errors.Is(err, domain.ErrDebtBelowRepaid), errors.Is(err, domain.ErrAlreadyInvited):
		return err.Error()
	case errors.Is(err, domain.ErrValidation):
		return strings.TrimPrefix(err.Error(), domain.ErrValidation.Error()+": ")
	}
	h.logger.Error("не удалось выполнить действие с долгом", "error", err, "user_id", userID)
	return textUnavailable
}

func (h *Handler) creditUserError(err error) string {
	if errors.Is(err, domain.ErrCreditPaymentNotFound) {
		return "Этот платёж уже обработан или недоступен."
	}
	if errors.Is(err, domain.ErrValidation) {
		return strings.TrimPrefix(err.Error(), domain.ErrValidation.Error()+": ")
	}
	h.logger.Error("не удалось записать платёж по кредиту", "error", err)
	return textUnavailable
}

func parseCallback(data string) (string, int64, bool) {
	parts := strings.Split(data, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return "", 0, false
	}
	switch parts[0] {
	case cbDebtLink, cbDebtAccept, cbDebtAcceptPaid, cbDebtReject, cbPaymentAccept, cbPaymentReject, cbDebtCancel, cbDebtDrop, cbDebtKeep, cbDebtSent, cbDebtRemind,
		cbSettlementPropose, cbSettlementAccept, cbSettlementReject, cbCreditPaid:
	default:
		return "", 0, false
	}
	id, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || id <= 0 {
		return "", 0, false
	}
	return parts[0], id, len(parts) == 3 && parts[2] == callbackList
}

func callback(action string, id int64, fromList bool) string {
	data := action + ":" + strconv.FormatInt(id, 10)
	if fromList {
		data += ":" + callbackList
	}
	return data
}

func inviteButtons(d domain.Debt) models.InlineKeyboardMarkup {
	if d.Direction == domain.IOwe {
		return models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
			{{Style: "success", Text: buttonCardBorrowed, CallbackData: callback(cbDebtAccept, d.ID, false)}},
			{{Style: "success", Text: buttonCardPaidFor, CallbackData: callback(cbDebtAcceptPaid, d.ID, false)}},
			{{Style: "danger", Text: buttonCardNotOwe, CallbackData: callback(cbDebtReject, d.ID, false)}},
		}}
	}
	return models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{
		{Style: "success", Text: buttonCardAccept, CallbackData: callback(cbDebtAccept, d.ID, false)},
		{Style: "danger", Text: buttonCardReject, CallbackData: callback(cbDebtReject, d.ID, false)},
	}}}
}

// batchCallback — кнопка сразу для нескольких возвратов: «pays_ok:12,13,14». Пусто, если не влезает в 64 байта Telegram.
func batchCallback(action string, ids []int64, fromList bool) string {
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, strconv.FormatInt(id, 10))
	}
	data := action + ":" + strings.Join(parts, ",")
	if fromList {
		data += ":" + callbackList
	}
	if len(ids) == 0 || len(data) > 64 {
		return ""
	}
	return data
}

func parseBatchCallback(data string) (string, []int64, bool, bool) {
	parts := strings.Split(data, ":")
	if len(parts) < 2 || len(parts) > 3 || parts[0] != cbPaymentsAccept && parts[0] != cbPaymentsReject || len(parts) == 3 && parts[2] != callbackList {
		return "", nil, false, false
	}
	var ids []int64
	for _, raw := range strings.Split(parts[1], ",") {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			return "", nil, false, false
		}
		ids = append(ids, id)
	}
	return parts[0], ids, len(parts) == 3, true
}

// paymentsButtons — одна пара кнопок на все возвраты; если id не влезают в кнопку, у каждого возврата своя пара.
func paymentsButtons(payments []domain.DebtPayment, total string) models.InlineKeyboardMarkup {
	ids := make([]int64, 0, len(payments))
	for _, payment := range payments {
		ids = append(ids, payment.ID)
	}
	accept, reject := batchCallback(cbPaymentsAccept, ids, false), batchCallback(cbPaymentsReject, ids, false)
	if accept != "" && reject != "" {
		return models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{
			{Style: "success", Text: fmt.Sprintf(buttonPaymentsAccept, total), CallbackData: accept},
			{Style: "danger", Text: buttonCardPayReject, CallbackData: reject},
		}}}
	}
	var rows [][]models.InlineKeyboardButton
	for _, payment := range payments {
		rows = append(rows, paymentButtons(payment.ID).InlineKeyboard...)
	}
	return models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func (h *Handler) paymentsCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery, action string, ids []int64, fromList bool) {
	requestCtx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	userID := q.From.ID
	message := q.Message.Message
	var payments []domain.DebtPayment
	var err error
	if action == cbPaymentsAccept {
		payments, err = h.debts.ConfirmPayments(requestCtx, ids, userID)
	} else {
		payments, err = h.debts.RejectPayments(requestCtx, ids, userID)
	}
	h.logger.Info("нажатие кнопки долга", "user_id", userID, "action", action, "ids", ids, "from_list", fromList, "error", errText(err))
	if err != nil {
		h.answer(ctx, b, q.ID, h.userError(err, userID), true)
		if message != nil && !fromList && (errors.Is(err, domain.ErrValidation) || errors.Is(err, domain.ErrPaymentNotFound)) {
			h.dropButtons(requestCtx, b, message)
		}
		return
	}
	var total domain.Money
	for _, payment := range payments {
		total += payment.Amount
	}
	amount := html.EscapeString(debtAmount(total, payments[0].Currency))
	note := fmt.Sprintf(textCardPaysAccepted, amount, len(payments))
	if action == cbPaymentsReject {
		note = fmt.Sprintf(textCardPaysRejected, amount)
	}
	h.answer(ctx, b, q.ID, html.UnescapeString(note), false)
	if message == nil {
		return
	}
	if fromList {
		h.refreshDebts(requestCtx, b, message, userID)
		return
	}
	h.editCard(requestCtx, b, message, note)
}

func paymentButtons(id int64) models.InlineKeyboardMarkup {
	return models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{
		{Style: "success", Text: buttonCardPayAccept, CallbackData: callback(cbPaymentAccept, id, false)},
		{Style: "danger", Text: buttonCardPayReject, CallbackData: callback(cbPaymentReject, id, false)},
	}}}
}

// settlementButtons — ответ на предложение: объединить встречные долги или добавить сумму к долгу.
func settlementButtons(request domain.DebtSettlementRequest, fromList bool) []models.InlineKeyboardButton {
	accept, reject := buttonSettlementAccept, buttonSettlementReject
	if request.Kind == domain.SettlementIncrease {
		accept, reject = fmt.Sprintf(buttonIncreaseAccept, debtAmount(request.AdditionalAmount, request.Currency)), buttonIncreaseReject
	}
	return []models.InlineKeyboardButton{
		{Style: "success", Text: accept, CallbackData: callback(cbSettlementAccept, request.ID, fromList)},
		{Style: "danger", Text: reject, CallbackData: callback(cbSettlementReject, request.ID, fromList)},
	}
}

func inlineRow(row []models.InlineKeyboardButton) models.InlineKeyboardMarkup {
	return models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{row}}
}

func debtsKeyboard(list domain.DebtList, userID int64) [][]models.InlineKeyboardButton {
	var rows [][]models.InlineKeyboardButton
	for _, request := range list.SettlementRequests {
		if request.Incoming {
			rows = append(rows, settlementButtons(request, true))
		}
	}
	for _, d := range list.Invites {
		if d.Direction == domain.IOwe {
			rows = append(rows,
				[]models.InlineKeyboardButton{{Style: "success", Text: fitName(d.Counterparty, func(name string) string { return fmt.Sprintf(buttonDebtBorrowed, name, debtSum(d)) }), CallbackData: callback(cbDebtAccept, d.ID, true)}},
				[]models.InlineKeyboardButton{
					{Style: "success", Text: buttonCardPaidFor, CallbackData: callback(cbDebtAcceptPaid, d.ID, true)},
					{Style: "danger", Text: buttonCardNotOwe, CallbackData: callback(cbDebtReject, d.ID, true)},
				})
			continue
		}
		rows = append(rows, []models.InlineKeyboardButton{
			{Style: "success", Text: fitName(d.Counterparty, func(name string) string { return fmt.Sprintf(buttonDebtAccept, name, debtSum(d)) }), CallbackData: callback(cbDebtAccept, d.ID, true)},
			{Style: "danger", Text: buttonDebtReject, CallbackData: callback(cbDebtReject, d.ID, true)},
		})
	}
	// Возвраты одного человека в одной валюте подтверждаются одной кнопкой, если их несколько.
	type pendingPayments struct {
		name, currency string
		ids            []int64
		rows           [][]models.InlineKeyboardButton
		total          domain.Money
	}
	var order []string
	pending := map[string]*pendingPayments{}
	for _, d := range list.Items {
		if d.Status != domain.DebtConfirmed || d.Direction != domain.OwedToMe {
			continue
		}
		for _, payment := range d.Payments {
			if payment.Confirmed {
				continue
			}
			key := personKey(d, userID) + "|" + d.Currency
			group := pending[key]
			if group == nil {
				group = &pendingPayments{name: personName(d), currency: d.Currency}
				pending[key] = group
				order = append(order, key)
			}
			group.ids = append(group.ids, payment.ID)
			group.total += payment.Amount
			group.rows = append(group.rows, []models.InlineKeyboardButton{
				{Style: "success", Text: fitName(d.Counterparty, func(name string) string {
					return fmt.Sprintf(buttonPaymentAccept, name, debtAmount(payment.Amount, d.Currency))
				}), CallbackData: callback(cbPaymentAccept, payment.ID, true)},
				{Style: "danger", Text: buttonPaymentReject, CallbackData: callback(cbPaymentReject, payment.ID, true)},
			})
		}
	}
	for _, key := range order {
		group := pending[key]
		accept, reject := batchCallback(cbPaymentsAccept, group.ids, true), batchCallback(cbPaymentsReject, group.ids, true)
		if len(group.ids) < 2 || accept == "" || reject == "" {
			rows = append(rows, group.rows...)
			continue
		}
		rows = append(rows, []models.InlineKeyboardButton{
			{Style: "success", Text: fitName(group.name, func(name string) string {
				return fmt.Sprintf(buttonPaymentsListOK, name, debtAmount(group.total, group.currency))
			}), CallbackData: accept},
			{Style: "danger", Text: buttonPaymentReject, CallbackData: reject},
		})
	}
	for _, d := range list.Unsent {
		rows = append(rows, []models.InlineKeyboardButton{{Text: fitName(d.Counterparty, func(name string) string { return fmt.Sprintf(buttonDebtSendUnsent, name, debtSum(d)) }), CallbackData: callback(cbDebtLink, d.ID, true)}})
	}
	switch len(list.Outgoing) {
	case 0:
	case 1:
		d := list.Outgoing[0]
		rows = append(rows, []models.InlineKeyboardButton{{Text: fitName(d.Counterparty, func(name string) string {
			return fmt.Sprintf(buttonSentOne, name, debtAmount(d.Remaining, d.Currency))
		}), CallbackData: callback(cbDebtSent, d.ID, true)}})
	default:
		rows = append(rows, []models.InlineKeyboardButton{{Text: fmt.Sprintf(buttonSentMany, len(list.Outgoing)), CallbackData: sentListCallback}})
	}
	return rows[:min(len(rows), maxDebtButtons)]
}

func formatDebts(list domain.DebtList, userID int64, today time.Time) string {
	if len(list.Items) == 0 && len(list.Invites) == 0 && len(list.Outgoing) == 0 && len(list.Unsent) == 0 && len(list.SettlementRequests) == 0 {
		return textDebtsEmpty
	}
	lines := []string{textDebtsTitle}
	if len(list.Invites) > 0 {
		lines = append(lines, "", "<b>"+textDebtsInvites+"</b>")
		for _, d := range list.Invites {
			owed := textDebtsInviteOwe
			if d.Direction == domain.OwedToMe {
				owed = textDebtsInviteOwed
			}
			lines = append(lines, "• "+html.EscapeString(d.Counterparty)+owed+html.EscapeString(debtSum(d)))
		}
	}
	if len(list.Items) > 0 {
		// Сверху общие суммы, ниже долги по людям: у каждого все его позиции и итог, если позиций несколько.
		lines = append(lines, "")
		for _, side := range []struct {
			direction domain.DebtDirection
			title     string
			total     domain.Money
		}{
			{domain.OwedToMe, textDebtsOwedToMe, list.OwedToMe},
			{domain.IOwe, textDebtsIOwe, list.IOwe},
		} {
			approx, present := "", false
			for _, d := range list.Items {
				if d.Direction == side.direction {
					present = true
					if foreign(d.Currency) {
						approx = textDebtsApprox
					}
				}
			}
			if present {
				lines = append(lines, "<b>"+side.title+approx+rubles(side.total)+"</b>")
			}
		}
		lines = append(lines, personGroups(list, userID, today)...)
	}
	if list.Warning != "" {
		lines = append(lines, "", textWarning+html.EscapeString(list.Warning))
	}
	if len(list.SettlementRequests) > 0 {
		lines = append(lines, "", textSettlementRequests)
		for _, request := range list.SettlementRequests {
			name := html.EscapeString(request.Counterparty)
			if request.Kind == domain.SettlementIncrease {
				amount := html.EscapeString(debtAmount(request.AdditionalAmount, request.Currency))
				if request.Incoming {
					lines = append(lines, fmt.Sprintf("• %s предлагает добавить %s к существующему долгу", name, amount))
				} else {
					lines = append(lines, fmt.Sprintf("• Ваш запрос добавить %s к существующему долгу для %s ожидает подтверждения.", amount, name))
				}
			} else if request.Kind == domain.SettlementBalance {
				if request.Incoming {
					lines = append(lines, fmt.Sprintf(textSettlementIncoming, name, settlementOutcome(request)))
				} else {
					lines = append(lines, fmt.Sprintf("• Ваше предложение объединить долги с %s ждёт ответа — %s", name, settlementOutcome(request)))
				}
			} else if request.Incoming {
				lines = append(lines, fmt.Sprintf(textSettlementIncoming, name, settlementOutcome(request)))
			} else {
				lines = append(lines, fmt.Sprintf("• Ваше предложение объединить долги с %s ждёт ответа — %s", name, settlementOutcome(request)))
			}
		}
	}
	if len(list.Unsent) > 0 {
		lines = append(lines, "", textDebtsUnsent)
	}
	if len(list.Outgoing) > 0 {
		lines = append(lines, "", textDebtsOutgoing)
		link := false
		for _, d := range list.Outgoing {
			line := fmt.Sprintf(textDebtsOutgoingLine, html.EscapeString(d.Counterparty), html.EscapeString(debtAmount(d.Remaining, d.Currency)))
			if linkOnly(d) {
				line += textDebtsOutgoingLinkMark
				link = true
			}
			lines = append(lines, line)
		}
		if link {
			lines = append(lines, textDebtsOutgoingLink)
		}
	}
	hint := textDebtsHint
	if len(list.Items) > 0 {
		hint = textDebtsHintFolded
	}
	lines = append(lines, "", hint)
	return strings.Join(lines, "\n")
}

// linkOnly — у долга есть только ссылка-приглашение: бот никому его не отправлял, адресат появится, когда кто-то откроет ссылку.
func linkOnly(d domain.Debt) bool {
	return d.Status == domain.DebtPersonal && d.InviteeID == nil
}

// personKey — человек, к которому относится долг: связанный пользователь, а если долг ни с кем не связан, имя.
// Так же группирует долги сервис, когда ищет встречные.
func personKey(d domain.Debt, userID int64) string {
	if other := d.Other(userID); other != 0 {
		return "user:" + strconv.FormatInt(other, 10)
	}
	return "name:" + normalizeTitle(personName(d))
}

func personName(d domain.Debt) string {
	if account := strings.TrimSpace(d.Account); account != "" {
		return account
	}
	return d.Counterparty
}

// moneyTotal складывает остатки по валютам: «54,38 ₾» или «11,10 ₾ + 2 000 ₽ (≈ 2 344,19 ₽)».
func moneyTotal(debts []domain.Debt) string {
	var currencies []string
	sums := map[string]domain.Money{}
	rub, rubKnown := domain.Money(0), true
	for _, d := range debts {
		currency := d.Currency
		if currency == "" {
			currency = "RUB"
		}
		if _, ok := sums[currency]; !ok {
			currencies = append(currencies, currency)
		}
		sums[currency] += d.Remaining
		switch {
		case !foreign(currency):
			rub += d.Remaining
		case d.RemainingRUB != nil:
			rub += *d.RemainingRUB
		default:
			rubKnown = false
		}
	}
	parts := make([]string, 0, len(currencies))
	for _, currency := range currencies {
		parts = append(parts, debtAmount(sums[currency], currency))
	}
	text := html.EscapeString(strings.Join(parts, " + "))
	if len(currencies) == 1 && foreign(currencies[0]) && rubKnown {
		text += " (" + rubles(rub) + ")"
	} else if len(currencies) > 1 && rubKnown {
		text += " (≈ " + rubles(rub) + ")"
	}
	return text
}

func sameCurrencyNet(owed, owe []domain.Debt) (string, domain.Money, bool) {
	currency, net := "", domain.Money(0)
	for i, d := range append(append([]domain.Debt(nil), owed...), owe...) {
		if i > 0 && d.Currency != currency {
			return "", 0, false
		}
		currency = d.Currency
		if d.Direction == domain.OwedToMe {
			net += d.Remaining
		} else {
			net -= d.Remaining
		}
	}
	return currency, net, currency != ""
}

// debtAmounts перечисляет остатки долгов: «22,31 ₾ + 16,25 ₾».
func debtAmounts(debts []domain.Debt) string {
	parts := make([]string, 0, len(debts))
	for _, d := range debts {
		parts = append(parts, debtAmount(d.Remaining, d.Currency))
	}
	return html.EscapeString(strings.Join(parts, " + "))
}

// settlementParts — что именно объединится, глазами получателя предложения; пусто, если долги не переданы.
func settlementParts(request domain.DebtSettlementRequest) string {
	var owed, owe []domain.Debt
	for _, d := range request.Debts {
		if d.Direction == domain.OwedToMe {
			owed = append(owed, d)
		} else {
			owe = append(owe, d)
		}
	}
	owedText, oweText := debtAmounts(owed), debtAmounts(owe)
	if request.Kind == domain.SettlementBalance && request.AdditionalAmount > 0 {
		added := html.EscapeString(debtAmount(request.AdditionalAmount, request.Currency)) + " (новый)"
		if request.AdditionalDirection == domain.OwedToMe {
			owedText = strings.TrimPrefix(owedText+" + "+added, " + ")
		} else {
			oweText = strings.TrimPrefix(oweText+" + "+added, " + ")
		}
	}
	text := ""
	if owedText != "" {
		text += fmt.Sprintf(textSettlementOwedPart, owedText)
	}
	if oweText != "" {
		text += fmt.Sprintf(textSettlementOwePart, oweText)
	}
	return text
}

func absMoney(m domain.Money) domain.Money {
	if m < 0 {
		return -m
	}
	return m
}

func settlementOutcome(request domain.DebtSettlementRequest) string {
	if request.Kind == domain.SettlementBalance || request.ResidualCurrency != "" {
		if request.ResidualAmount == 0 {
			return "долги взаимно погасятся и ничего не останется"
		}
		amount := html.EscapeString(debtAmount(request.ResidualAmount, request.ResidualCurrency))
		if request.ResidualDirection == domain.OwedToMe {
			return "останется один долг: вам должны " + amount
		}
		return "останется один долг: вы должны " + amount
	}
	if request.NetRUB > 0 {
		return "останется один долг: вам должны " + rubles(request.NetRUB)
	}
	if request.NetRUB < 0 {
		return "останется один долг: вы должны " + rubles(-request.NetRUB)
	}
	return "долги взаимно погасятся и ничего не останется"
}

func who(d domain.Debt, format string) string {
	name := html.EscapeString(d.Counterparty)
	account := strings.TrimSpace(d.Account)
	if account != "" && !strings.EqualFold(account, strings.TrimSpace(d.Counterparty)) {
		name += fmt.Sprintf(format, html.EscapeString(account))
	}
	return name
}

// personGroups — долги по людям: заголовок с именем, все позиции, итог при нескольких позициях. Если долги
// в обе стороны, у каждой позиции написано, кто кому должен, а итог — разница.
func personGroups(list domain.DebtList, userID int64, today time.Time) []string {
	var order []string
	groups := map[string][]domain.Debt{}
	for _, d := range list.Items {
		key := personKey(d, userID)
		if _, ok := groups[key]; !ok {
			order = append(order, key)
		}
		groups[key] = append(groups[key], d)
	}
	var lines []string
	for _, key := range order {
		debts := groups[key]
		name := personName(debts[0])
		var owed, owe []domain.Debt
		for _, d := range debts {
			if d.Direction == domain.OwedToMe {
				owed = append(owed, d)
			} else {
				owe = append(owe, d)
			}
		}
		mixed := len(owed) > 0 && len(owe) > 0
		header := "👤 <b>" + html.EscapeString(name) + "</b>"
		switch {
		case mixed:
		case len(owe) > 0:
			header += textPersonOwe
		default:
			header += textPersonOwed
		}
		lines = append(lines, "", header)
		for _, d := range debts {
			lines = append(lines, personLine(d, name, mixed, today))
		}
		if len(debts) > 1 || debts[0].SettlementID != nil {
			lines = append(lines, personTotal(owed, owe))
		}
		for _, d := range owe {
			if len(d.PayTo) > 0 {
				lines = append(lines, payToLines(d.PayTo)...)
				break
			}
		}
	}
	return lines
}

// personLine — позиция в группе человека: его имя уже в заголовке, поэтому своё название долга
// показывается, только если оно другое («Володя» у долга Saribekyan).
func personLine(d domain.Debt, name string, mixed bool, today time.Time) string {
	line := "• "
	if label := strings.TrimSpace(d.Counterparty); label != "" && normalizeTitle(label) != normalizeTitle(name) {
		line += html.EscapeString(label) + " — "
	}
	if mixed {
		if d.Direction == domain.OwedToMe {
			line += textPersonLineOwed
		} else {
			line += textPersonLineOwe
		}
	}
	return line + debtDetails(d, today)
}

func personTotal(owed, owe []domain.Debt) string {
	if len(owed) == 0 || len(owe) == 0 {
		return fmt.Sprintf(textPersonTotal, moneyTotal(append(owed, owe...)))
	}
	amount := ""
	var net domain.Money
	if currency, native, ok := sameCurrencyNet(owed, owe); ok {
		net, amount = native, html.EscapeString(debtAmount(absMoney(native), currency))
	} else {
		known := true
		for _, d := range append(append([]domain.Debt(nil), owed...), owe...) {
			switch {
			case !foreign(d.Currency):
				net += signed(d, d.Remaining)
			case d.RemainingRUB != nil:
				net += signed(d, *d.RemainingRUB)
			default:
				known = false
			}
		}
		if !known {
			return textPersonTotalUnknown
		}
		amount = "≈ " + rubles(absMoney(net))
	}
	switch {
	case net > 0:
		return fmt.Sprintf(textPersonTotalOwed, amount)
	case net < 0:
		return fmt.Sprintf(textPersonTotalOwe, amount)
	}
	return textPersonTotalEven
}

func signed(d domain.Debt, amount domain.Money) domain.Money {
	if d.Direction == domain.IOwe {
		return -amount
	}
	return amount
}

// debtDetails — сумма, срок, ожидающий возврат и комментарий долга.
func debtDetails(d domain.Debt, today time.Time) string {
	line := html.EscapeString(debtSum(d))
	if d.DueAt != nil {
		layout := "02.01"
		if d.DueAt.Year() != today.Year() {
			layout = "02.01.06"
		}
		line += fmt.Sprintf(textDebtsDue, d.DueAt.Format(layout))
		if dayKey(d.DueAt.Time) < dayKey(today) {
			line += textDebtsOverdue
		}
	}
	if d.Unconfirmed > 0 {
		line += fmt.Sprintf(textDebtsUnconfirmed, debtAmount(d.Unconfirmed, d.Currency))
	}
	if d.Comment != "" {
		line += " · " + html.EscapeString(d.Comment)
	}
	return line
}

func foreign(currency string) bool { return currency != "" && currency != "RUB" }

func debtAmount(m domain.Money, currency string) string {
	if !foreign(currency) {
		return rubles(m)
	}
	sign := currencySigns[currency]
	if sign == "" {
		sign = currency
	}
	return strings.TrimSuffix(rubles(m), " ₽") + " " + sign
}

func debtSum(d domain.Debt) string {
	text := debtAmount(d.Remaining, d.Currency)
	if d.Repaid > 0 {
		text += fmt.Sprintf(textDebtsOf, debtAmount(d.Amount, d.Currency))
	}
	if foreign(d.Currency) && d.RemainingRUB != nil {
		text += " (" + rubles(*d.RemainingRUB) + ")"
	}
	return text
}

func inviteCard(d domain.Debt) string {
	owed := textInviteCardOwe
	if d.Direction == domain.OwedToMe {
		owed = textInviteCardOwed
	}
	lines := []string{fmt.Sprintf(textInviteCard, html.EscapeString(d.Counterparty)), owed + html.EscapeString(debtSum(d))}
	if d.DueAt != nil {
		lines = append(lines, fmt.Sprintf(textInviteCardDue, d.DueAt.Format("02.01.2006")))
	}
	if d.Comment != "" {
		lines = append(lines, fmt.Sprintf(textInviteCardNote, html.EscapeString(d.Comment)))
	}
	hint := textInviteCardHint
	if d.Direction == domain.IOwe {
		hint = textInviteCardHintOwe
	}
	return strings.Join(append(lines, "", hint), "\n")
}

func paymentCard(d domain.Debt, payment domain.DebtPayment) string {
	return fmt.Sprintf(textPaymentCard, who(d, textEventAccount), html.EscapeString(debtAmount(payment.Amount, d.Currency)), html.EscapeString(debtAmount(d.Amount, d.Currency)))
}

func debtEvent(event domain.DebtEvent) (string, models.ReplyMarkup) {
	if event.Settlement != nil {
		request := event.Settlement
		name := html.EscapeString(request.Counterparty)
		switch event.Kind {
		case domain.SettlementProposed:
			if request.Kind == domain.SettlementIncrease {
				return fmt.Sprintf(textSettlementIncreaseProposed, name, html.EscapeString(debtAmount(request.AdditionalAmount, request.Currency))), inlineRow(settlementButtons(*request, false))
			}
			return fmt.Sprintf(textSettlementProposed, name, settlementParts(*request), settlementOutcome(*request)), inlineRow(settlementButtons(*request, false))
		case domain.SettlementAccepted:
			if request.Kind == domain.SettlementIncrease {
				return fmt.Sprintf(textSettlementIncreaseAccepted, name, html.EscapeString(debtAmount(request.AdditionalAmount, request.Currency))), nil
			}
			return fmt.Sprintf(textSettlementAccepted, name), nil
		case domain.SettlementRejected:
			if request.Kind == domain.SettlementIncrease {
				return fmt.Sprintf(textSettlementIncreaseRejected, name, html.EscapeString(debtAmount(request.AdditionalAmount, request.Currency))), nil
			}
			return fmt.Sprintf(textSettlementRejected, name), nil
		}
	}
	if len(event.Parts) > 1 {
		return paymentsEvent(event)
	}
	d := event.Debt
	name, sum := who(d, textEventAccount), html.EscapeString(debtSum(d))
	paid := ""
	if event.Payment != nil {
		paid = html.EscapeString(debtAmount(event.Payment.Amount, d.Currency))
	}
	rest := textEventClosed
	if d.Remaining > 0 {
		rest = fmt.Sprintf(textEventLeft, sum)
	}
	switch event.Kind {
	case domain.DebtInvited:
		return inviteCard(d), inviteButtons(d)
	case domain.PaymentProposed:
		if event.Payment != nil {
			return paymentCard(d, *event.Payment), paymentButtons(event.Payment.ID)
		}
	case domain.DebtAccepted:
		return fmt.Sprintf(textEventAccepted, name, sum), nil
	case domain.DebtRejected:
		return fmt.Sprintf(textEventRejected, name, sum), nil
	case domain.DebtChanged:
		text := fmt.Sprintf(textEventChanged, name, sum)
		if d.DueAt != nil {
			text += fmt.Sprintf(textDebtsDue, d.DueAt.Format("02.01.2006"))
		}
		return text, nil
	case domain.DebtForgiven:
		return fmt.Sprintf(textEventForgiven, name, sum), nil
	case domain.PaymentAdded:
		return fmt.Sprintf(textEventPayment, name, paid, rest), nil
	case domain.PaymentConfirmed:
		return fmt.Sprintf(textEventPayOK, name, paid, rest), nil
	case domain.PaymentRejected:
		return fmt.Sprintf(textEventPayNo, name, paid), nil
	case domain.PaymentRemoved:
		return fmt.Sprintf(textEventPayRemoved, name, paid, rest), nil
	}
	return "", nil
}

// paymentsEvent — один возврат сразу по нескольким долгам: что закрыто и сколько осталось по каждому.
func paymentsEvent(event domain.DebtEvent) (string, models.ReplyMarkup) {
	first := event.Parts[0].Debt
	name := who(first, textEventAccount)
	var total domain.Money
	var payments []domain.DebtPayment
	lines := make([]string, 0, len(event.Parts))
	for _, part := range event.Parts {
		if part.Payment == nil {
			continue
		}
		d, payment := part.Debt, *part.Payment
		total += payment.Amount
		payments = append(payments, payment)
		// Пока возврат не подтверждён, он не входит в остаток: показываем, что останется после подтверждения.
		rest := d.Remaining
		if !payment.Confirmed {
			rest -= d.Unconfirmed
		}
		state := textPaymentsClosed
		if rest > 0 {
			state = fmt.Sprintf(textPaymentsLeft, debtAmount(rest, d.Currency))
		}
		comment := ""
		if d.Comment != "" {
			comment = " · " + d.Comment
		}
		lines = append(lines, html.EscapeString(fmt.Sprintf(textPaymentsPart, debtAmount(payment.Amount, d.Currency), debtAmount(d.Amount, d.Currency), comment, state)))
	}
	amount := debtAmount(total, first.Currency)
	list := strings.Join(lines, "\n")
	switch event.Kind {
	case domain.PaymentProposed:
		return fmt.Sprintf(textPaymentsCard, name, html.EscapeString(amount), list), paymentsButtons(payments, amount)
	case domain.PaymentConfirmed:
		return fmt.Sprintf(textEventPaymentsOK, name, html.EscapeString(amount), list), nil
	case domain.PaymentRejected:
		return fmt.Sprintf(textEventPaymentsNo, name, html.EscapeString(amount)), nil
	}
	return fmt.Sprintf(textEventPayments, name, html.EscapeString(amount), list), nil
}

func hasComments(d domain.Debt) bool {
	if d.Comment != "" {
		return true
	}
	for _, payment := range d.Payments {
		if payment.Comment != "" {
			return true
		}
	}
	return false
}

func fullName(first, last string) string {
	return strings.TrimSpace(strings.TrimSpace(first) + " " + strings.TrimSpace(last))
}

type Notifier struct {
	bot    *bot.Bot
	logger *slog.Logger
}

func NewNotifier(b *bot.Bot, logger *slog.Logger) *Notifier {
	return &Notifier{bot: b, logger: logger}
}

func (n *Notifier) NotifyDebt(ctx context.Context, recipientID int64, event domain.DebtEvent) error {
	text, markup := debtEvent(event)
	if text == "" {
		return nil
	}
	params := &bot.SendMessageParams{ChatID: recipientID, Text: text, ParseMode: models.ParseModeHTML}
	if markup != nil {
		params.ReplyMarkup = markup
	}
	if _, err := n.bot.SendMessage(ctx, params); err != nil {
		n.logger.Warn("не удалось отправить уведомление о долге", "error", err, "user_id", recipientID, "event", event.Kind)
		return deliveryError(err)
	}
	return nil
}

func (n *Notifier) NotifyReminders(ctx context.Context, recipientID int64, reminders []domain.DebtEvent) error {
	if len(reminders) == 0 {
		return nil
	}
	for i, part := range screenParts(reminderDigest(reminders)) {
		if _, err := n.bot.SendMessage(ctx, &bot.SendMessageParams{ChatID: recipientID, Text: part, ParseMode: models.ParseModeHTML}); err != nil {
			n.logger.Warn("не удалось отправить напоминание о долгах", "error", err, "user_id", recipientID, "part", i+1)
			if i > 0 {
				return nil
			}
			return deliveryError(err)
		}
	}
	return nil
}

func (n *Notifier) NotifyCreditReminders(ctx context.Context, recipientID int64, payments []domain.CreditPayment) error {
	if len(payments) == 0 {
		return nil
	}
	lines := []string{"💳 Платежи по кредитам:"}
	rows := make([][]models.InlineKeyboardButton, 0, len(payments))
	for _, payment := range payments {
		lines = append(lines, fmt.Sprintf("• <b>%s</b> — %s, до %s.",
			html.EscapeString(payment.CreditName), rubles(payment.Amount), payment.DueAt.Format("02.01.2006")))
		rows = append(rows, []models.InlineKeyboardButton{{
			Text:         "✅ Оплатил — " + payment.DueAt.Format("02.01"),
			CallbackData: callback(cbCreditPaid, payment.ID, false),
		}})
	}
	markup := models.InlineKeyboardMarkup{InlineKeyboard: rows}
	if _, err := n.bot.SendMessage(ctx, &bot.SendMessageParams{
		ChatID: recipientID, Text: strings.Join(lines, "\n"), ParseMode: models.ParseModeHTML, ReplyMarkup: markup,
	}); err != nil {
		n.logger.Warn("не удалось отправить напоминание о кредите", "error", err, "user_id", recipientID, "payments", len(payments))
		return deliveryError(err)
	}
	return nil
}

func deliveryError(err error) error {
	if errors.Is(err, bot.ErrorForbidden) || errors.Is(err, bot.ErrorBadRequest) {
		return fmt.Errorf("%w: %w", domain.ErrUnreachable, err)
	}
	return err
}

func reminderDigest(reminders []domain.DebtEvent) string {
	lines := []string{textRemindersTitle}
	for _, event := range reminders {
		d := event.Debt
		owed := textInviteCardOwe
		if d.Direction == domain.OwedToMe {
			owed = textInviteCardOwed
		}
		name, sum := who(d, textEventAccount), html.EscapeString(debtSum(d))
		if event.Kind == domain.DebtOverdue && d.DueAt != nil {
			lines = append(lines, fmt.Sprintf(textReminderOverdue, d.DueAt.Format("02.01.2006"), owed, name, sum))
			continue
		}
		lines = append(lines, fmt.Sprintf(textReminderDue, owed, name, sum))
	}
	return strings.Join(lines, "\n")
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

const (
	maxButtonRunes = 34
	minButtonName  = 4
)

func fitName(name string, build func(string) string) string {
	text := build(name)
	short := []rune(strings.TrimSpace(name))
	for len([]rune(text)) > maxButtonRunes && len(short) > minButtonName {
		short = short[:len(short)-1]
		text = build(strings.TrimSpace(string(short)) + "…")
	}
	return text
}

func namedPartner(partners []domain.DebtPartner, name string) int {
	want := normalizeTitle(name)
	if want == "" || domain.IsSplitPlaceholder(strings.TrimSpace(name)) {
		return -1
	}
	found := -1
	for i, partner := range partners {
		if normalizeTitle(partner.Label) != want && normalizeTitle(partner.Name) != want {
			continue
		}
		if found >= 0 {
			return -1
		}
		found = i
	}
	return found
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
	list, err := h.debts.List(ctx, domain.DebtFilter{UserID: q.From.ID})
	if err != nil {
		h.sendWithMenu(ctx, b, q.From.ID, h.userError(err, q.From.ID))
		return true
	}
	text, rows := textSentChoose, make([][]models.InlineKeyboardButton, 0, len(list.Outgoing))
	for _, d := range list.Outgoing {
		label := fitName(d.Counterparty, func(name string) string {
			return fmt.Sprintf(buttonSentItem, name, debtAmount(d.Remaining, d.Currency))
		})
		if comment := strings.TrimSpace(d.Comment); comment != "" {
			label = truncateRunes(label+" · "+comment, 40)
		}
		rows = append(rows, []models.InlineKeyboardButton{{Text: label, CallbackData: callback(cbDebtSent, d.ID, false)}})
	}
	if len(rows) == 0 {
		text = textSentNone
	}
	h.showCard(ctx, b, q.Message.Message, q.Data == sentListEditCallback, text, rows[:min(len(rows), maxDebtButtons)])
	return true
}

func (h *Handler) showSent(ctx context.Context, b *bot.Bot, message *models.Message, userID, id int64, edit bool) {
	d, err := h.debts.Get(ctx, id, userID)
	if err != nil || d.CreatedBy != userID || d.Status != domain.DebtPending && !linkOnly(d) {
		h.showCard(ctx, b, message, edit, textSentGone, nil)
		return
	}
	list, err := h.debts.List(ctx, domain.DebtFilter{UserID: userID})
	if err != nil {
		h.showCard(ctx, b, message, edit, h.userError(err, userID), nil)
		return
	}
	name, amount := html.EscapeString(d.Counterparty), html.EscapeString(debtAmount(d.Remaining, d.Currency))
	who := fmt.Sprintf(textSentOwedToMe, name, amount)
	if d.Direction == domain.IOwe {
		who = fmt.Sprintf(textSentIOwe, name, amount)
	}
	text := fmt.Sprintf(textSentCard, who)
	if comment := strings.TrimSpace(d.Comment); comment != "" {
		text += fmt.Sprintf(textSentFor, html.EscapeString(comment))
	}
	if sent, ok := debt.SentAt(d); ok {
		text += fmt.Sprintf(textSentAt, sent.In(h.service.Location()).Format("02.01 в 15:04"))
	}
	var rows [][]models.InlineKeyboardButton
	if linkOnly(d) {
		text += textSentLinkOnly
	} else {
		text += fmt.Sprintf(textSentWaiting, name)
		rows = append(rows, []models.InlineKeyboardButton{{Style: "primary", Text: fitName(d.Counterparty, func(name string) string { return fmt.Sprintf(buttonSentRemind, name) }), CallbackData: callback(cbDebtRemind, d.ID, false)}})
	}
	text += textSentWithdrawHint
	rows = append(rows, []models.InlineKeyboardButton{{Text: buttonSentWithdraw, CallbackData: callback(cbDebtCancel, d.ID, false)}})
	if len(list.Outgoing) > 1 {
		rows = append(rows, []models.InlineKeyboardButton{{Text: buttonSentAll, CallbackData: sentListEditCallback}})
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
	d, next, err := h.debts.RemindInvite(ctx, id, userID)
	h.logger.Info("напоминание о долге", "user_id", userID, "id", id, "error", errText(err))
	switch {
	case errors.Is(err, debt.ErrReminderTooSoon):
		h.answer(ctx, b, q.ID, fmt.Sprintf(textSentTooSoon, d.Counterparty, next.In(h.service.Location()).Format("02.01 в 15:04")), true)
	case err != nil:
		h.answer(ctx, b, q.ID, h.userError(err, userID), true)
		h.showSent(ctx, b, message, userID, id, true)
	default:
		h.answer(ctx, b, q.ID, fmt.Sprintf(textSentReminded, d.Counterparty), false)
	}
}
