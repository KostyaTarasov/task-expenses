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
	debtStepReceiptModes debtStep = "receipt_modes"
	debtStepPhotoIntent  debtStep = "photo_intent"

	debtStepTTL     = 15 * time.Minute
	maxRepayButtons = 8
)

const (
	paymentCallback    = "debts:pay"
	paymentDelCallback = "debts:pay:del:"
	paymentAddCallback = "debts:pay:add"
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
}

func (h *Handler) debtsMenuKeyboard(userID int64, lang string) models.ReplyKeyboardMarkup {
	newReceipt := models.KeyboardButton{Text: langText(buttonNewReceipt, buttonNewReceiptEN, lang)}
	if app := h.receiptAppToken(userID, "new"); app != "" && h.receipts != nil && h.auth != nil {
		newReceipt.WebApp = &models.WebAppInfo{URL: app}
	}
	return models.ReplyKeyboardMarkup{
		Keyboard: [][]models.KeyboardButton{
			{{Text: langText(buttonDebtNew, buttonDebtNewEN, lang)}, newReceipt},
			{{Text: langText(buttonBack, buttonBackEN, lang)}, {Text: langText(buttonDebtRepay, buttonDebtRepayEN, lang)}},
		},
		ResizeKeyboard: true,
		IsPersistent:   true,
	}
}

func (h *Handler) showRepaymentMenu(ctx context.Context, b *bot.Bot, chatID, userID int64, text string, lang string) {
	h.setDebtStep(userID, debtStepRepay)
	h.sendDebtKeyboard(ctx, b, chatID, text, models.ReplyKeyboardMarkup{
		Keyboard: [][]models.KeyboardButton{
			{{Text: langText(buttonDebtRepaidMe, buttonDebtRepaidMeEN, lang)}, {Text: langText(buttonDebtRepaidI, buttonDebtRepaidIEN, lang)}},
			{{Text: langText(buttonBack, buttonBackEN, lang)}},
		},
		ResizeKeyboard: true,
		IsPersistent:   true,
	})
}

func newDebtKeyboard(lang string) models.ReplyKeyboardMarkup {
	return models.ReplyKeyboardMarkup{
		Keyboard: [][]models.KeyboardButton{
			{{Text: langText(buttonDebtOwed, buttonDebtOwedEN, lang)}, {Text: langText(buttonDebtOwe, buttonDebtOweEN, lang)}},
			{{Text: langText(buttonBack, buttonBackEN, lang)}},
		},
		ResizeKeyboard: true,
		IsPersistent:   true,
	}
}

func backKeyboard(labels []string, lang string) models.ReplyKeyboardMarkup {
	rows := make([][]models.KeyboardButton, 0, len(labels)+1)
	for _, label := range labels {
		rows = append(rows, []models.KeyboardButton{{Text: label}})
	}
	return models.ReplyKeyboardMarkup{Keyboard: append(rows, []models.KeyboardButton{{Text: langText(buttonBack, buttonBackEN, lang)}}), ResizeKeyboard: true, IsPersistent: true}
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
	lang := h.language(ctx, userID)
	if action == actionBack {
		switch step {
		case debtStepOwed, debtStepOwe:
			h.setDebtStep(userID, debtStepNew)
			h.sendDebtKeyboard(ctx, b, chatID, langText(textNewDebtMenu, textNewDebtMenuEN, lang), newDebtKeyboard(lang))
		case debtStepRepaidMe, debtStepRepaidI:
			h.showRepaymentMenu(ctx, b, chatID, userID, langText(textDebtRepayMenu, textDebtRepayMenuEN, lang), lang)
		case debtStepNew, debtStepRepay:
			h.sendDebtKeyboard(ctx, b, chatID, langText(buttonDebts, buttonDebtsEN, lang), h.debtsMenuKeyboard(userID, lang))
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
		h.sendWithMenu(ctx, b, chatID, langText(textSectionUnavailable, textSectionUnavailableEN, h.language(ctx, chatID)))
		return true
	}
	switch action {
	case actionDebtNew:
		h.setDebtStep(userID, debtStepNew)
		h.sendDebtKeyboard(ctx, b, chatID, langText(textNewDebtMenu, textNewDebtMenuEN, lang), newDebtKeyboard(lang))
	case actionDebtItems:
		h.createReceiptDraft(ctx, b, m, nil, 0, true)
	case actionDebtRepay:
		h.showRepaymentMenu(ctx, b, chatID, userID, langText(textDebtRepayMenu, textDebtRepayMenuEN, lang), lang)
	case actionDebtRepaidMe:
		h.offerRepayment(ctx, b, chatID, userID, domain.OwedToMe, lang)
	case actionDebtRepaidI:
		h.offerRepayment(ctx, b, chatID, userID, domain.IOwe, lang)
	case actionDebtOwed:
		h.askDebt(ctx, b, chatID, userID, debtStepOwed, langText(textDebtOwedPrompt, textDebtOwedPromptEN, lang), lang)
	case actionDebtOwe:
		h.askDebt(ctx, b, chatID, userID, debtStepOwe, langText(textDebtOwePrompt, textDebtOwePromptEN, lang), lang)
	case actionDebtSplit:
		h.startEqualReceipt(ctx, b, m)
	}
	return true
}

func (h *Handler) askDebt(ctx context.Context, b *bot.Bot, chatID, userID int64, step debtStep, prompt, lang string) {
	h.setDebtStep(userID, step)
	h.sendDebtKeyboard(ctx, b, chatID, prompt, backKeyboard(nil, lang))
}

type netRepayment struct {
	name          string
	currency      string
	amount        domain.Money
	owedAvailable domain.Money
	oweAvailable  domain.Money
	key           string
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
			nets = append(nets, netRepayment{name: personName(d), currency: d.Currency, key: key})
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

func (h *Handler) offerRepayment(ctx context.Context, b *bot.Bot, chatID, userID int64, direction domain.DebtDirection, lang string) {
	list, err := h.debts.List(ctx, domain.DebtFilter{UserID: userID})
	if err != nil {
		h.logger.Error("не удалось получить долги для возврата", "error", err, "user_id", userID)
		h.showRepaymentMenu(ctx, b, chatID, userID, langText(textMenuFailed, textMenuFailedEN, lang), lang)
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
	step, prompt, none := debtStepRepaidMe, langText(textDebtRepaidMePrompt, textDebtRepaidMePromptEN, lang), langText(textDebtRepaidMeNone, textDebtRepaidMeNoneEN, lang)
	if direction == domain.IOwe {
		step, prompt, none = debtStepRepaidI, langText(textDebtRepaidIPrompt, textDebtRepaidIPromptEN, lang), langText(textDebtRepaidINone, textDebtRepaidINoneEN, lang)
	}
	if len(labels) == 0 {
		h.showRepaymentMenu(ctx, b, chatID, userID, none, lang)
		return
	}
	h.setDebtStep(userID, step)
	h.sendDebtKeyboard(ctx, b, chatID, prompt, backKeyboard(labels, lang))
}

// repayByButton записывает возврат по нажатой кнопке «Имя · сумма» целиком,
// без ожидания ИИ-агента, чтобы возврат не падал с «сервис недоступен», когда LLM недоступна.
// Свободный текст вроде «Иван вернул 2000» не попадает сюда — уходит агенту как раньше.
func (h *Handler) repayByButton(ctx context.Context, b *bot.Bot, m *models.Message) bool {
	pending := h.peekDebtPending(m.From.ID)
	if pending.step != debtStepRepaidMe && pending.step != debtStepRepaidI {
		return false
	}
	direction := domain.OwedToMe
	if pending.step == debtStepRepaidI {
		direction = domain.IOwe
	}
	list, err := h.debts.List(ctx, domain.DebtFilter{UserID: m.From.ID})
	if err != nil {
		h.logger.Error("не удалось получить долги для возврата по кнопке", "error", err, "user_id", m.From.ID)
		return false
	}
	var matched netRepayment
	for _, net := range repaymentNets(list, m.From.ID, direction) {
		label := fitName(net.name, func(name string) string {
			return fmt.Sprintf(buttonRepayNet, name, debtAmount(net.amount, net.currency))
		})
		if label == m.Text {
			matched = net
			break
		}
	}
	if matched.name == "" {
		return false
	}
	h.takeDebtPending(m.From.ID)
	lang := h.language(ctx, m.From.ID)
	var anchorID int64
	for _, d := range list.Items {
		if d.Status != domain.DebtConfirmed || d.Remaining <= 0 || d.HasDeletedParty() || hasSettledPayment(d.Payments) ||
			d.Currency != matched.currency || d.Direction != direction || personKey(d, m.From.ID)+"|"+d.Currency != matched.key {
			continue
		}
		anchorID = d.ID
		break
	}
	if anchorID == 0 {
		h.send(ctx, b, m.Chat.ID, langText(textMenuFailed, textMenuFailedEN, lang))
		return true
	}
	result, err := h.debts.RepayAll(ctx, domain.RepayAll{UserID: m.From.ID, DebtID: anchorID, Amount: matched.amount, Currency: matched.currency})
	if err != nil {
		h.send(ctx, b, m.Chat.ID, h.userError(err, m.From.ID, lang))
		return true
	}
	h.send(ctx, b, m.Chat.ID, fmt.Sprintf(langText(textDebtRepaidDone, textDebtRepaidDoneEN, lang), matched.name, debtAmount(result.Amount, result.Currency)))
	return true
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

func payToLines(details []domain.PaymentDetails, lang string) []string {
	lines := make([]string, len(details))
	for i, d := range details {
		format := langText(textPersonPayToOr, textPersonPayToOrEN, lang)
		if i == 0 {
			format = langText(textPersonPayTo, textPersonPayToEN, lang)
		}
		lines[i] = fmt.Sprintf(format, paymentCopyableLine(d))
	}
	return lines
}

func (h *Handler) paymentRow(ctx context.Context, userID int64, lang string) []models.InlineKeyboardButton {
	details, err := h.debts.PaymentDetails(ctx, userID)
	if err != nil {
		if !errors.Is(err, domain.ErrValidation) {
			h.logger.Warn("не удалось получить реквизиты", "error", err, "user_id", userID)
		}
		return nil
	}
	switch {
	case len(details) == 1:
		return []models.InlineKeyboardButton{{Text: fitName(details[0].Bank, func(bank string) string {
			return fmt.Sprintf(langText(buttonPaymentMine, buttonPaymentMineEN, lang), bank)
		}), CallbackData: paymentCallback}}
	case len(details) > 1:
		return []models.InlineKeyboardButton{{Text: fmt.Sprintf(langText(buttonPaymentMany, buttonPaymentManyEN, lang), len(details)), CallbackData: paymentCallback}}
	default:
		return []models.InlineKeyboardButton{{Text: langText(buttonPaymentSet, buttonPaymentSetEN, lang), CallbackData: paymentCallback}}
	}
}

func paymentScreen(details []domain.PaymentDetails, lang string) (string, [][]models.InlineKeyboardButton) {
	if len(details) == 0 {
		return langText(textPaymentEmpty, textPaymentEmptyEN, lang), [][]models.InlineKeyboardButton{{{Style: "primary", Text: langText(buttonPaymentMore, buttonPaymentMoreEN, lang), CallbackData: paymentAddCallback}}}
	}
	text := fmt.Sprintf(langText(textPaymentList, textPaymentListEN, lang), paymentList(details))
	if len(details) < debt.MaxPaymentDetails {
		text += langText(textPaymentMore, textPaymentMoreEN, lang)
	} else {
		text += langText(textPaymentFull, textPaymentFullEN, lang)
	}
	rows := make([][]models.InlineKeyboardButton, len(details))
	for i, d := range details {
		tail := string([]rune(d.Number)[max(0, len([]rune(d.Number))-4):])
		rows[i] = []models.InlineKeyboardButton{{Style: "danger", Text: fitName(d.Bank, func(bank string) string {
			return fmt.Sprintf(langText(buttonPaymentDelete, buttonPaymentDeleteEN, lang), bank, tail)
		}), CallbackData: paymentDelCallback + strconv.FormatInt(d.ID, 10)}}
	}
	if len(details) < debt.MaxPaymentDetails {
		rows = append(rows, []models.InlineKeyboardButton{{Style: "primary", Text: langText(buttonPaymentMore, buttonPaymentMoreEN, lang), CallbackData: paymentAddCallback}})
	}
	return text + langText(textPaymentSeen, textPaymentSeenEN, lang), rows
}

func (h *Handler) showPayment(ctx context.Context, b *bot.Bot, userID int64) {
	lang := h.language(ctx, userID)
	details, err := h.debts.PaymentDetails(ctx, userID)
	if err != nil {
		h.send(ctx, b, userID, h.userError(err, userID, lang))
		return
	}
	if len(details) == 0 {
		h.startPaymentEntry(ctx, b, userID)
		return
	}
	text, rows := paymentScreen(details, lang)
	params := &bot.SendMessageParams{ChatID: userID, Text: text, ParseMode: models.ParseModeHTML}
	if len(rows) > 0 {
		params.ReplyMarkup = models.InlineKeyboardMarkup{InlineKeyboard: rows}
	}
	if _, err := b.SendMessage(ctx, params); err != nil {
		h.logger.Error("не удалось отправить сообщение в Telegram", "error", err)
	}
}

func (h *Handler) paymentInput(ctx context.Context, b *bot.Bot, m *models.Message) bool {
	lang := h.language(ctx, m.From.ID)
	pending := h.peekDebtPending(m.From.ID)
	if pending.step != debtStepPayment && pending.step != debtStepPaymentBank {
		return false
	}
	if m.Chat.Type != models.ChatTypePrivate || m.Chat.ID != m.From.ID {
		return true
	}
	switch pending.step {
	case debtStepPayment:
		number, err := debt.ParsePaymentNumber(m.Text)
		if err != nil {
			h.send(ctx, b, m.Chat.ID, h.userError(err, m.From.ID, lang))
			return true
		}
		h.storeDebtStep(m.From.ID, pendingDebtStep{step: debtStepPaymentBank, paymentNumber: number})
		h.send(ctx, b, m.Chat.ID, langText(textPaymentBankAsk, textPaymentBankAskEN, lang))
	case debtStepPaymentBank:
		details, err := debt.ParsePaymentDetails(strings.TrimSpace(m.Text) + " " + pending.paymentNumber)
		if err != nil {
			h.send(ctx, b, m.Chat.ID, h.userError(err, m.From.ID, lang))
			return true
		}
		if details.Number != pending.paymentNumber {
			h.send(ctx, b, m.Chat.ID, langText(textPaymentBankInvalid, textPaymentBankInvalidEN, lang))
			return true
		}
		if h.takeDebtStep(m.From.ID) != debtStepPaymentBank {
			return true
		}
		saved, err := h.debts.AddPaymentDetails(ctx, m.From.ID, details.Bank+" "+details.Number)
		if err != nil {
			h.storeDebtStep(m.From.ID, pending)
			h.send(ctx, b, m.Chat.ID, h.userError(err, m.From.ID, lang))
			return true
		}
		params := &bot.SendMessageParams{ChatID: m.Chat.ID, Text: fmt.Sprintf(langText(textPaymentSaved, textPaymentSavedEN, lang), paymentLine(details)), ParseMode: models.ParseModeHTML}
		if len(saved) < debt.MaxPaymentDetails {
			params.ReplyMarkup = models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Style: "primary", Text: langText(buttonPaymentMore, buttonPaymentMoreEN, lang), CallbackData: paymentAddCallback}}}}
		}
		if _, err := b.SendMessage(ctx, params); err != nil {
			h.logger.Error("не удалось отправить подтверждение реквизитов", "error", err)
		}
		h.sendDebtKeyboard(ctx, b, m.From.ID, langText(buttonDebts, buttonDebtsEN, lang), h.debtsMenuKeyboard(m.From.ID, lang))
	}
	return true
}

func (h *Handler) startPaymentEntry(ctx context.Context, b *bot.Bot, userID int64) {
	lang := h.language(ctx, userID)
	details, err := h.debts.PaymentDetails(ctx, userID)
	if err != nil {
		h.send(ctx, b, userID, h.userError(err, userID, lang))
		return
	}
	if len(details) >= debt.MaxPaymentDetails {
		h.send(ctx, b, userID, langText(textPaymentFull, textPaymentFullEN, lang))
		return
	}
	h.setDebtStep(userID, debtStepPayment)
	h.send(ctx, b, userID, langText(textPaymentAsk, textPaymentAskEN, lang))
}

func (h *Handler) askPaymentDetails(ctx context.Context, b *bot.Bot, chatID int64, d domain.Debt) {
	if !d.Creditor(chatID) {
		return
	}
	h.askPaymentDetailsForUser(ctx, b, chatID, h.language(ctx, chatID))
}

func (h *Handler) askPaymentDetailsForUser(ctx context.Context, b *bot.Bot, userID int64, lang string) {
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
	markup := models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Style: "primary", Text: langText(buttonPaymentSet, buttonPaymentSetEN, lang), CallbackData: paymentCallback}}}}
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: userID, Text: langText(textPaymentPrompt, textPaymentPromptEN, lang), ParseMode: models.ParseModeHTML, ReplyMarkup: markup}); err != nil {
		h.logger.Error("не удалось отправить сообщение в Telegram", "error", err)
	}
}

func (h *Handler) handlePaymentCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) bool {
	deleting := strings.HasPrefix(q.Data, paymentDelCallback)
	if q.Data != paymentCallback && q.Data != paymentAddCallback && !deleting {
		return false
	}
	h.answer(ctx, b, q.ID, "", false)
	if q.Message.Message == nil || q.Message.Message.Chat.Type != models.ChatTypePrivate || h.debts == nil {
		return true
	}
	userID := q.From.ID
	lang := h.language(ctx, userID)
	switch q.Data {
	case paymentCallback:
		h.showPayment(ctx, b, userID)
		return true
	case paymentAddCallback:
		h.startPaymentEntry(ctx, b, userID)
		return true
	}
	raw := strings.TrimPrefix(q.Data, paymentDelCallback)
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return true
	}
	details, err := h.debts.DeletePaymentDetails(ctx, q.From.ID, id)
	if err != nil {
		h.send(ctx, b, q.From.ID, h.userError(err, q.From.ID, lang))
		return true
	}
	text, rows := paymentScreen(details, lang)
	h.editMarkup(ctx, b, q.Message.Message, text, rows)
	return true
}
