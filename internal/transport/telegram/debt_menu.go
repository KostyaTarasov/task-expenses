package telegram

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strconv"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/debt"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

type debtStep string

const (
	debtStepNew          debtStep = "new"
	debtStepOwed         debtStep = "owed"
	debtStepOwe          debtStep = "owe"
	debtStepRepay        debtStep = "repay"
	debtStepRepaidMe     debtStep = "repaid_me"
	debtStepRepaidI      debtStep = "repaid_i"
	debtStepPayment      debtStep = "payment"
	debtStepPaymentBank  debtStep = "payment_bank"
	debtStepPaymentCheck debtStep = "payment_check"
	debtStepReceiptModes debtStep = "receipt_modes"
	debtStepPhotoIntent  debtStep = "photo_intent"

	debtStepTTL     = 15 * time.Minute
	maxRepayButtons = 8
)

const (
	paymentCallback     = "debts:pay"
	paymentDelCallback  = "debts:pay:del:"
	paymentAddCallback  = "debts:pay:add"
	paymentSaveCallback = "debts:pay:save:"
	paymentEditCallback = "debts:pay:edit:"
)

var debtStepPrefixes = map[debtStep]string{
	debtStepOwed:     "Мне должны, я дал в долг: ",
	debtStepOwe:      "Я должен, взял в долг: ",
	debtStepRepaidMe: "Мне вернули долг: ",
	debtStepRepaidI:  "Я вернул долг: ",
}

type pendingDebtStep struct {
	step          debtStep
	until         time.Time
	receiptID     string
	photoToken    string
	revision      int64
	fromPhoto     bool
	paymentNumber string
	paymentBank   string
	paymentDraft  int64
}

func (h *Handler) debtsMenuKeyboard(userID int64) models.ReplyKeyboardMarkup {
	newReceipt := models.KeyboardButton{Text: buttonNewReceipt}
	if app := h.receiptAppToken(userID, "new"); app != "" && h.receipts != nil && h.auth != nil {
		newReceipt.WebApp = &models.WebAppInfo{URL: app}
	}
	return models.ReplyKeyboardMarkup{
		Keyboard: [][]models.KeyboardButton{
			{{Text: buttonDebtNew}, newReceipt},
			{{Text: buttonBack}, {Text: buttonDebtRepay}},
		},
		ResizeKeyboard: true,
		IsPersistent:   true,
	}
}

func (h *Handler) showRepaymentMenu(ctx context.Context, b *bot.Bot, chatID, userID int64, text string) {
	h.setDebtStep(userID, debtStepRepay)
	h.sendDebtKeyboard(ctx, b, chatID, text, models.ReplyKeyboardMarkup{
		Keyboard: [][]models.KeyboardButton{
			{{Text: buttonDebtRepaidMe}, {Text: buttonDebtRepaidI}},
			{{Text: buttonBack}},
		},
		ResizeKeyboard: true,
		IsPersistent:   true,
	})
}

func newDebtKeyboard() models.ReplyKeyboardMarkup {
	return models.ReplyKeyboardMarkup{
		Keyboard: [][]models.KeyboardButton{
			{{Text: buttonDebtOwed}, {Text: buttonDebtOwe}},
			{{Text: buttonBack}},
		},
		ResizeKeyboard: true,
		IsPersistent:   true,
	}
}

func backKeyboard(labels []string) models.ReplyKeyboardMarkup {
	rows := make([][]models.KeyboardButton, 0, len(labels)+1)
	for _, label := range labels {
		rows = append(rows, []models.KeyboardButton{{Text: label}})
	}
	return models.ReplyKeyboardMarkup{Keyboard: append(rows, []models.KeyboardButton{{Text: buttonBack}}), ResizeKeyboard: true, IsPersistent: true}
}

func (h *Handler) setDebtStep(userID int64, step debtStep) {
	h.storeDebtStep(userID, pendingDebtStep{step: step})
}

func (h *Handler) setReceiptModeStep(userID int64, draft domain.ReceiptDraft, fromPhoto bool) {
	h.storeDebtStep(userID, pendingDebtStep{step: debtStepReceiptModes, receiptID: draft.ID, revision: draft.Revision, fromPhoto: fromPhoto})
}

func (h *Handler) setPhotoIntentStep(userID int64, token string) {
	h.storeDebtStep(userID, pendingDebtStep{step: debtStepPhotoIntent, photoToken: token})
}

func (h *Handler) storeDebtStep(userID int64, pending pendingDebtStep) {
	h.debtStepsMu.Lock()
	defer h.debtStepsMu.Unlock()
	now := time.Now()
	if h.debtSteps == nil {
		h.debtSteps = map[int64]pendingDebtStep{}
	}
	for id, old := range h.debtSteps {
		if now.After(old.until) {
			delete(h.debtSteps, id)
		}
	}
	pending.until = now.Add(debtStepTTL)
	h.debtSteps[userID] = pending
}

func (h *Handler) peekDebtStep(userID int64) debtStep {
	h.debtStepsMu.Lock()
	defer h.debtStepsMu.Unlock()
	pending, ok := h.debtSteps[userID]
	if !ok || time.Now().After(pending.until) {
		return ""
	}
	return pending.step
}

func (h *Handler) peekDebtPending(userID int64) pendingDebtStep {
	h.debtStepsMu.Lock()
	defer h.debtStepsMu.Unlock()
	pending, ok := h.debtSteps[userID]
	if !ok || time.Now().After(pending.until) {
		return pendingDebtStep{}
	}
	return pending
}

func (h *Handler) takeDebtPending(userID int64) pendingDebtStep {
	h.debtStepsMu.Lock()
	defer h.debtStepsMu.Unlock()
	pending, ok := h.debtSteps[userID]
	delete(h.debtSteps, userID)
	if !ok || time.Now().After(pending.until) {
		return pendingDebtStep{}
	}
	return pending
}

func (h *Handler) takeDebtStep(userID int64) debtStep {
	return h.takeDebtPending(userID).step
}

func (h *Handler) debtMenu(ctx context.Context, b *bot.Bot, m *models.Message, action menuAction, step debtStep) bool {
	chatID, userID := m.Chat.ID, m.From.ID
	if action == actionBack {
		switch step {
		case debtStepOwed, debtStepOwe:
			h.setDebtStep(userID, debtStepNew)
			h.sendDebtKeyboard(ctx, b, chatID, textNewDebtMenu, newDebtKeyboard())
		case debtStepRepaidMe, debtStepRepaidI:
			h.showRepaymentMenu(ctx, b, chatID, userID, textDebtRepayMenu)
		case debtStepNew, debtStepRepay:
			h.sendDebtKeyboard(ctx, b, chatID, buttonDebts, h.debtsMenuKeyboard(userID))
		default:
			return false
		}
		return true
	}
	switch action {
	case actionDebtNew, actionDebtOwed, actionDebtOwe, actionDebtSplit, actionDebtItems, actionDebtRepay, actionDebtRepaidMe, actionDebtRepaidI:
	default:
		return false
	}
	if h.debts == nil {
		h.sendWithMenu(ctx, b, chatID, textSectionUnavailable)
		return true
	}
	switch action {
	case actionDebtNew:
		h.setDebtStep(userID, debtStepNew)
		h.sendDebtKeyboard(ctx, b, chatID, textNewDebtMenu, newDebtKeyboard())
	case actionDebtItems:
		h.createReceiptDraft(ctx, b, m, nil, 0, true)
	case actionDebtRepay:
		h.showRepaymentMenu(ctx, b, chatID, userID, textDebtRepayMenu)
	case actionDebtRepaidMe:
		h.offerRepayment(ctx, b, chatID, userID, domain.OwedToMe)
	case actionDebtRepaidI:
		h.offerRepayment(ctx, b, chatID, userID, domain.IOwe)
	case actionDebtOwed:
		h.askDebt(ctx, b, chatID, userID, debtStepOwed, textDebtOwedPrompt)
	case actionDebtOwe:
		h.askDebt(ctx, b, chatID, userID, debtStepOwe, textDebtOwePrompt)
	case actionDebtSplit:
		h.startEqualReceipt(ctx, b, m)
	}
	return true
}

func (h *Handler) askDebt(ctx context.Context, b *bot.Bot, chatID, userID int64, step debtStep, prompt string) {
	h.setDebtStep(userID, step)
	h.sendDebtKeyboard(ctx, b, chatID, prompt, backKeyboard(nil))
}

type netRepayment struct {
	name          string
	currency      string
	amount        domain.Money
	owedAvailable domain.Money
	oweAvailable  domain.Money
}

func hasSettledPayment(payments []domain.DebtPayment) bool {
	for _, payment := range payments {
		if payment.FromSettlement() {
			return true
		}
	}
	return false
}

func repaymentNets(list domain.DebtList, userID int64, direction domain.DebtDirection) []netRepayment {
	var nets []netRepayment
	index := map[string]int{}
	for _, d := range list.Items {
		if d.Status != domain.DebtConfirmed || d.Remaining <= 0 || d.HasDeletedParty() || hasSettledPayment(d.Payments) {
			continue
		}
		key := personKey(d, userID) + "|" + d.Currency
		i, ok := index[key]
		if !ok {
			i = len(nets)
			index[key] = i
			nets = append(nets, netRepayment{name: personName(d), currency: d.Currency})
		}
		available := d.Remaining - d.Unconfirmed
		if d.Direction == domain.OwedToMe {
			nets[i].amount += d.Remaining
			nets[i].owedAvailable += available
		} else {
			nets[i].amount -= d.Remaining
			nets[i].oweAvailable += available
		}
	}
	var result []netRepayment
	for _, net := range nets {
		if net.amount == 0 || (direction == domain.IOwe && net.amount > 0) || (direction == domain.OwedToMe && net.amount < 0) {
			continue
		}
		net.amount = absMoney(net.amount)
		if direction == domain.IOwe && net.amount > net.oweAvailable || direction == domain.OwedToMe && net.amount > net.owedAvailable {
			continue
		}
		result = append(result, net)
	}
	return result
}

func (h *Handler) offerRepayment(ctx context.Context, b *bot.Bot, chatID, userID int64, direction domain.DebtDirection) {
	list, err := h.debts.List(ctx, domain.DebtFilter{UserID: userID})
	if err != nil {
		h.logger.Error("не удалось получить долги для возврата", "error", err, "user_id", userID)
		h.showRepaymentMenu(ctx, b, chatID, userID, textMenuFailed)
		return
	}
	var labels []string
	for _, net := range repaymentNets(list, userID, direction) {
		labels = append(labels, fitName(net.name, func(name string) string {
			return fmt.Sprintf(buttonRepayNet, name, debtAmount(net.amount, net.currency))
		}))
		if len(labels) == maxRepayButtons {
			break
		}
	}
	step, prompt, none := debtStepRepaidMe, textDebtRepaidMePrompt, textDebtRepaidMeNone
	if direction == domain.IOwe {
		step, prompt, none = debtStepRepaidI, textDebtRepaidIPrompt, textDebtRepaidINone
	}
	if len(labels) == 0 {
		h.showRepaymentMenu(ctx, b, chatID, userID, none)
		return
	}
	h.setDebtStep(userID, step)
	h.sendDebtKeyboard(ctx, b, chatID, prompt, backKeyboard(labels))
}

func (h *Handler) sendDebtKeyboard(ctx context.Context, b *bot.Bot, chatID int64, text string, keyboard models.ReplyKeyboardMarkup) {
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: text, ParseMode: models.ParseModeHTML, ReplyMarkup: keyboard}); err != nil {
		h.logger.Error("не удалось отправить сообщение в Telegram", "error", err)
	}
}

func paymentLine(details domain.PaymentDetails) string {
	return html.EscapeString(details.Bank) + " · <code>" + html.EscapeString(details.Number) + "</code>"
}

func paymentCopyableLine(d domain.PaymentDetails) string {
	line := paymentLine(d)
	if strings.TrimSpace(d.Number) != "" {
		line += " ⧉"
	}
	return line
}

func paymentList(details []domain.PaymentDetails) string {
	lines := make([]string, len(details))
	for i, d := range details {
		lines[i] = fmt.Sprintf("%d. %s", i+1, paymentCopyableLine(d))
	}
	return strings.Join(lines, "\n")
}

func payToLines(details []domain.PaymentDetails) []string {
	lines := make([]string, len(details))
	for i, d := range details {
		format := textPersonPayToOr
		if i == 0 {
			format = textPersonPayTo
		}
		lines[i] = fmt.Sprintf(format, paymentCopyableLine(d))
	}
	return lines
}

func (h *Handler) paymentRow(ctx context.Context, userID int64) []models.InlineKeyboardButton {
	details, err := h.debts.PaymentDetails(ctx, userID)
	if err != nil {
		if !errors.Is(err, domain.ErrValidation) {
			h.logger.Warn("не удалось получить реквизиты", "error", err, "user_id", userID)
		}
		return nil
	}
	switch {
	case len(details) == 1:
		return []models.InlineKeyboardButton{{Text: fitName(details[0].Bank, func(bank string) string { return fmt.Sprintf(buttonPaymentMine, bank) }), CallbackData: paymentCallback}}
	case len(details) > 1:
		return []models.InlineKeyboardButton{{Text: fmt.Sprintf(buttonPaymentMany, len(details)), CallbackData: paymentCallback}}
	default:
		return []models.InlineKeyboardButton{{Text: buttonPaymentSet, CallbackData: paymentCallback}}
	}
}

func paymentScreen(details []domain.PaymentDetails) (string, [][]models.InlineKeyboardButton) {
	if len(details) == 0 {
		return textPaymentEmpty, [][]models.InlineKeyboardButton{{{Style: "primary", Text: buttonPaymentMore, CallbackData: paymentAddCallback}}}
	}
	text := fmt.Sprintf(textPaymentList, paymentList(details))
	if len(details) < debt.MaxPaymentDetails {
		text += textPaymentMore
	} else {
		text += textPaymentFull
	}
	rows := make([][]models.InlineKeyboardButton, len(details))
	for i, d := range details {
		tail := string([]rune(d.Number)[max(0, len([]rune(d.Number))-4):])
		rows[i] = []models.InlineKeyboardButton{{Style: "danger", Text: fitName(d.Bank, func(bank string) string { return fmt.Sprintf(buttonPaymentDelete, bank, tail) }), CallbackData: paymentDelCallback + strconv.FormatInt(d.ID, 10)}}
	}
	if len(details) < debt.MaxPaymentDetails {
		rows = append(rows, []models.InlineKeyboardButton{{Style: "primary", Text: buttonPaymentMore, CallbackData: paymentAddCallback}})
	}
	return text + textPaymentSeen, rows
}

func (h *Handler) showPayment(ctx context.Context, b *bot.Bot, userID int64) {
	details, err := h.debts.PaymentDetails(ctx, userID)
	if err != nil {
		h.send(ctx, b, userID, h.userError(err, userID))
		return
	}
	if len(details) == 0 {
		h.startPaymentEntry(ctx, b, userID)
		return
	}
	text, rows := paymentScreen(details)
	params := &bot.SendMessageParams{ChatID: userID, Text: text, ParseMode: models.ParseModeHTML}
	if len(rows) > 0 {
		params.ReplyMarkup = models.InlineKeyboardMarkup{InlineKeyboard: rows}
	}
	if _, err := b.SendMessage(ctx, params); err != nil {
		h.logger.Error("не удалось отправить сообщение в Telegram", "error", err)
	}
}

func (h *Handler) paymentInput(ctx context.Context, b *bot.Bot, m *models.Message) bool {
	pending := h.peekDebtPending(m.From.ID)
	if pending.step != debtStepPayment && pending.step != debtStepPaymentBank && pending.step != debtStepPaymentCheck {
		return false
	}
	if m.Chat.Type != models.ChatTypePrivate || m.Chat.ID != m.From.ID {
		return true
	}
	switch pending.step {
	case debtStepPayment:
		number, err := debt.ParsePaymentNumber(m.Text)
		if err != nil {
			h.send(ctx, b, m.Chat.ID, h.userError(err, m.From.ID))
			return true
		}
		h.storeDebtStep(m.From.ID, pendingDebtStep{step: debtStepPaymentBank, paymentNumber: number, paymentDraft: pending.paymentDraft})
		h.send(ctx, b, m.Chat.ID, textPaymentBankAsk)
	case debtStepPaymentBank:
		details, err := debt.ParsePaymentDetails(strings.TrimSpace(m.Text) + " " + pending.paymentNumber)
		if err != nil {
			h.send(ctx, b, m.Chat.ID, h.userError(err, m.From.ID))
			return true
		}
		if details.Number != pending.paymentNumber {
			h.send(ctx, b, m.Chat.ID, textPaymentBankInvalid)
			return true
		}
		h.storeDebtStep(m.From.ID, pendingDebtStep{step: debtStepPaymentCheck, paymentNumber: details.Number, paymentBank: details.Bank, paymentDraft: pending.paymentDraft})
		rows := [][]models.InlineKeyboardButton{{
			{Style: "success", Text: buttonPaymentSave, CallbackData: paymentSaveCallback + strconv.FormatInt(pending.paymentDraft, 10)},
			{Text: buttonPaymentEdit, CallbackData: paymentEditCallback + strconv.FormatInt(pending.paymentDraft, 10)},
		}}
		if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: m.Chat.ID, Text: fmt.Sprintf(textPaymentCheck, paymentLine(details)), ParseMode: models.ParseModeHTML, ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: rows}}); err != nil {
			h.logger.Error("не удалось отправить реквизиты на проверку", "error", err)
		}
	case debtStepPaymentCheck:
		h.send(ctx, b, m.Chat.ID, textPaymentUseButtons)
	}
	return true
}

func (h *Handler) startPaymentEntry(ctx context.Context, b *bot.Bot, userID int64) {
	details, err := h.debts.PaymentDetails(ctx, userID)
	if err != nil {
		h.send(ctx, b, userID, h.userError(err, userID))
		return
	}
	if len(details) >= debt.MaxPaymentDetails {
		h.send(ctx, b, userID, textPaymentFull)
		return
	}
	h.storeDebtStep(userID, pendingDebtStep{step: debtStepPayment, paymentDraft: time.Now().UnixNano()})
	h.send(ctx, b, userID, textPaymentAsk)
}

func (h *Handler) askPaymentDetails(ctx context.Context, b *bot.Bot, chatID int64, d domain.Debt) {
	if !d.Creditor(chatID) {
		return
	}
	h.askPaymentDetailsForUser(ctx, b, chatID)
}

func (h *Handler) askPaymentDetailsForUser(ctx context.Context, b *bot.Bot, userID int64) {
	if h.debts == nil {
		return
	}
	ask, err := h.debts.ShouldAskPaymentDetails(ctx, userID)
	if err != nil {
		h.logger.Error("не удалось проверить реквизиты", "error", err, "user_id", userID)
		return
	}
	if !ask {
		return
	}
	markup := models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Style: "primary", Text: buttonPaymentSet, CallbackData: paymentCallback}}}}
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: userID, Text: textPaymentPrompt, ParseMode: models.ParseModeHTML, ReplyMarkup: markup}); err != nil {
		h.logger.Error("не удалось отправить сообщение в Telegram", "error", err)
	}
}

func (h *Handler) handlePaymentCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) bool {
	deleting := strings.HasPrefix(q.Data, paymentDelCallback)
	saveToken, saving := strings.CutPrefix(q.Data, paymentSaveCallback)
	editToken, editing := strings.CutPrefix(q.Data, paymentEditCallback)
	if q.Data != paymentCallback && q.Data != paymentAddCallback && !saving && !editing && !deleting {
		return false
	}
	h.answer(ctx, b, q.ID, "", false)
	if q.Message.Message == nil || q.Message.Message.Chat.Type != models.ChatTypePrivate || h.debts == nil {
		return true
	}
	userID := q.From.ID
	switch {
	case q.Data == paymentCallback:
		h.showPayment(ctx, b, userID)
		return true
	case q.Data == paymentAddCallback:
		h.startPaymentEntry(ctx, b, userID)
		return true
	case editing:
		draft, err := strconv.ParseInt(editToken, 10, 64)
		pending := h.peekDebtPending(userID)
		if err == nil && pending.step == debtStepPaymentCheck && pending.paymentDraft == draft {
			h.startPaymentEntry(ctx, b, userID)
		}
		return true
	case saving:
		draft, err := strconv.ParseInt(saveToken, 10, 64)
		pending := h.peekDebtPending(userID)
		if err != nil || pending.step != debtStepPaymentCheck || pending.paymentDraft != draft {
			return true
		}
		pending = h.takeDebtPending(userID)
		if pending.step != debtStepPaymentCheck || pending.paymentDraft != draft {
			return true
		}
		details, err := h.debts.AddPaymentDetails(ctx, userID, pending.paymentBank+" "+pending.paymentNumber)
		if err != nil {
			h.storeDebtStep(userID, pending)
			h.send(ctx, b, userID, h.userError(err, userID))
			return true
		}
		text := fmt.Sprintf(textPaymentSaved, paymentLine(domain.PaymentDetails{Bank: pending.paymentBank, Number: pending.paymentNumber}))
		rows := [][]models.InlineKeyboardButton{}
		if len(details) < debt.MaxPaymentDetails {
			rows = append(rows, []models.InlineKeyboardButton{{Style: "primary", Text: buttonPaymentMore, CallbackData: paymentAddCallback}})
		}
		h.editMarkup(ctx, b, q.Message.Message, text, rows)
		h.sendDebtKeyboard(ctx, b, userID, buttonDebts, h.debtsMenuKeyboard(userID))
		return true
	}
	raw := strings.TrimPrefix(q.Data, paymentDelCallback)
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return true
	}
	details, err := h.debts.DeletePaymentDetails(ctx, q.From.ID, id)
	if err != nil {
		h.send(ctx, b, q.From.ID, h.userError(err, q.From.ID))
		return true
	}
	text, rows := paymentScreen(details)
	h.editMarkup(ctx, b, q.Message.Message, text, rows)
	return true
}
