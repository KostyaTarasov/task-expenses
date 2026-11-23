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
	debtStepSplit        debtStep = "split"
	debtStepRepaidMe     debtStep = "repaid_me"
	debtStepRepaidI      debtStep = "repaid_i"
	debtStepPayment      debtStep = "payment"
	debtStepReceiptModes debtStep = "receipt_modes"
	debtStepPhotoIntent  debtStep = "photo_intent"

	debtStepTTL     = 15 * time.Minute
	maxRepayButtons = 8
)

const (
	buttonDebtNew       = "➕ Новый долг"
	buttonDebtRepaidMe  = "📥 Мне вернули"
	buttonDebtRepaidI   = "📤 Я вернул"
	buttonDebtOwed      = "📥 Мне должны"
	buttonDebtOwe       = "📤 Я должен"
	buttonDebtSplit     = "➗ Поровну"
	buttonDebtItems     = "🧾 По позициям чека"
	buttonRepayNet      = "%s · %s"
	buttonPaymentMine   = "💳 Мои реквизиты: %s"
	buttonPaymentMany   = "💳 Мои реквизиты: %d"
	buttonPaymentDelete = "🗑 %s · …%s"
	buttonPaymentMore   = "➕ Добавить ещё"
	buttonPaymentSet    = "💳 Указать реквизиты"
	paymentCallback     = "debts:pay"
	paymentDelCallback  = "debts:pay:del:"

	textDebtsMenu   = "🤝 Действия с долгами — на клавиатуре внизу 👇"
	textNewDebtMenu = "➕ <b>Новый долг</b> — выбери внизу 👇\n\n" +
		"📥 <b>Мне должны</b> — ты даёшь деньги или платишь за другого.\n" +
		"📤 <b>Я должен</b> — тебе дали деньги или заплатили за тебя.\n" +
		"➗ <b>Поровну</b> — ты платишь за общий счёт: твоя доля запишется расходом, остальным — долги.\n" +
		"🧾 <b>По позициям чека</b> — каждый платит за своё: откроется редактор чека.\n\n" +
		"Можно сразу прислать фото чека."
	textDebtOwedPrompt = "📥 <b>Мне должны</b>\nНапиши, кто и сколько, можно со сроком и за что:\n" +
		"«Иван 5000»\n«Вася 3000 до 15 ноября за билеты»\n«Петя 50 долларов»"
	textDebtOwePrompt = "📤 <b>Я должен</b>\nНапиши, кому и сколько, можно со сроком и за что:\n" +
		"«Ивану 5000»\n«Маше 2000 до пятницы за такси»"
	textDebtSplitPrompt = "➗ <b>Поровну</b>\nНапиши сумму и с кем делишь:\n" +
		"«ужин 6000 на троих с Иваном и Петей»\n«такси 1200 пополам с Машей»\n" +
		"Твоя доля запишется расходом, долги остальных предложу им отправить."
	textDebtRepaidMePrompt = "📥 <b>Мне вернули</b>\nЕсли сумма как в строке внизу — выбери её 👇\nЕсли вернули часть — напиши: «Иван вернул 2000»."
	textDebtRepaidIPrompt  = "📤 <b>Я вернул</b>\nЕсли сумма как в строке внизу — выбери её 👇\nЕсли вернул часть — напиши: «вернул Ивану 2000»."
	textDebtRepaidMeNone   = "📥 Сейчас тебе никто не должен."
	textDebtRepaidINone    = "📤 Сейчас у тебя нет долгов."

	textPaymentExamples = "«Т-Банк +7 900…»\n«Яндекс Банк 2204 …»"
	textPaymentAsk      = "💳 <b>Мои реквизиты</b>\n" +
		"Укажи карту, телефон (СБП) или IBAN, куда тебе удобно получать переводы. Друзья увидят реквизиты прямо в списке долгов и скопируют номер долгим нажатием — без вопросов «куда скинуть?» каждый раз.\n\n" +
		"Напиши банк и номер, несколько — каждые с новой строки:\nПримеры:\n" +
		textPaymentExamples
	textPaymentList   = "💳 <b>Мои реквизиты</b>\n%s\n\n"
	textPaymentMore   = "Чтобы добавить ещё, напиши банк и номер, несколько — каждые с новой строки:\nПримеры:\n" + textPaymentExamples + "\n🗑 — удалить.\n"
	textPaymentFull   = "Сохранено максимум. Чтобы добавить новые, удали лишние кнопкой 🗑.\n"
	textPaymentSeen   = "Эти реквизиты видят те, кто должен тебе деньги, прямо в списке долгов — номер копируется долгим нажатием без лишней переписки."
	textPaymentSaved  = "✅ <b>Реквизиты сохранены</b>\n%s\n\nТеперь те, кто должен тебе деньги, увидят их в списке долгов и скопируют номер долгим нажатием. Изменить или удалить — кнопкой «💳 Мои реквизиты» под списком."
	textPaymentPrompt = "💳 <b>Куда тебе переводить долги?</b>\n" +
		"Укажи банк и карту, телефон (СБП) или IBAN (можно несколько): друзья увидят реквизиты в списке долгов и скопируют номер долгим нажатием, не спрашивая каждый раз «куда скинуть?»."
	textPersonPayTo   = "💳 Вернуть: %s"
	textPersonPayToOr = "💳 или: %s"
)

var debtStepPrefixes = map[debtStep]string{
	debtStepOwed:     "Мне должны, я дал в долг: ",
	debtStepOwe:      "Я должен, взял в долг: ",
	debtStepSplit:    "Разделить поровну: ",
	debtStepRepaidMe: "Мне вернули долг: ",
	debtStepRepaidI:  "Я вернул долг: ",
}

type pendingDebtStep struct {
	step       debtStep
	until      time.Time
	receiptID  string
	photoToken string
	revision   int64
}

func debtsMenuKeyboard() models.ReplyKeyboardMarkup {
	return models.ReplyKeyboardMarkup{
		Keyboard: [][]models.KeyboardButton{
			{{Text: buttonDebtNew}},
			{{Text: buttonDebtRepaidMe}, {Text: buttonDebtRepaidI}},
			{{Text: buttonBack}},
		},
		ResizeKeyboard: true,
		IsPersistent:   true,
	}
}

func newDebtKeyboard() models.ReplyKeyboardMarkup {
	return models.ReplyKeyboardMarkup{
		Keyboard: [][]models.KeyboardButton{
			{{Text: buttonDebtOwed}, {Text: buttonDebtOwe}},
			{{Text: buttonDebtSplit}, {Text: buttonDebtItems}},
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

func (h *Handler) setReceiptModeStep(userID int64, id string, revision int64) {
	h.storeDebtStep(userID, pendingDebtStep{step: debtStepReceiptModes, receiptID: id, revision: revision})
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
		case debtStepOwed, debtStepOwe, debtStepSplit:
			h.setDebtStep(userID, debtStepNew)
			h.sendDebtKeyboard(ctx, b, chatID, textNewDebtMenu, newDebtKeyboard())
		case debtStepNew, debtStepRepaidMe, debtStepRepaidI:
			h.sendDebtKeyboard(ctx, b, chatID, textDebtsMenu, debtsMenuKeyboard())
		default:
			return false
		}
		return true
	}
	switch action {
	case actionDebtNew, actionDebtOwed, actionDebtOwe, actionDebtSplit, actionDebtItems, actionDebtRepaidMe, actionDebtRepaidI:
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
	case actionDebtRepaidMe:
		h.offerRepayment(ctx, b, chatID, userID, domain.OwedToMe)
	case actionDebtRepaidI:
		h.offerRepayment(ctx, b, chatID, userID, domain.IOwe)
	case actionDebtOwed:
		h.askDebt(ctx, b, chatID, userID, debtStepOwed, textDebtOwedPrompt)
	case actionDebtOwe:
		h.askDebt(ctx, b, chatID, userID, debtStepOwe, textDebtOwePrompt)
	case actionDebtSplit:
		h.askDebt(ctx, b, chatID, userID, debtStepSplit, textDebtSplitPrompt)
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
		h.sendDebtKeyboard(ctx, b, chatID, textMenuFailed, debtsMenuKeyboard())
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
		h.sendDebtKeyboard(ctx, b, chatID, none, debtsMenuKeyboard())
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
		return []models.InlineKeyboardButton{{Style: "primary", Text: fitName(details[0].Bank, func(bank string) string { return fmt.Sprintf(buttonPaymentMine, bank) }), CallbackData: paymentCallback}}
	case len(details) > 1:
		return []models.InlineKeyboardButton{{Style: "primary", Text: fmt.Sprintf(buttonPaymentMany, len(details)), CallbackData: paymentCallback}}
	default:
		return []models.InlineKeyboardButton{{Style: "primary", Text: buttonPaymentSet, CallbackData: paymentCallback}}
	}
}

func paymentScreen(details []domain.PaymentDetails) (string, [][]models.InlineKeyboardButton) {
	if len(details) == 0 {
		return textPaymentAsk, nil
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
	return text + textPaymentSeen, rows
}

func (h *Handler) showPayment(ctx context.Context, b *bot.Bot, userID int64) {
	details, err := h.debts.PaymentDetails(ctx, userID)
	if err != nil {
		h.send(ctx, b, userID, h.userError(err, userID))
		return
	}
	h.setDebtStep(userID, debtStepPayment)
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
	if h.peekDebtStep(m.From.ID) != debtStepPayment {
		return false
	}
	details, err := h.debts.AddPaymentDetails(ctx, m.From.ID, m.Text)
	if err != nil {
		h.send(ctx, b, m.Chat.ID, h.userError(err, m.From.ID))
		return true
	}
	h.takeDebtStep(m.From.ID)
	params := &bot.SendMessageParams{ChatID: m.Chat.ID, Text: fmt.Sprintf(textPaymentSaved, paymentList(details)), ParseMode: models.ParseModeHTML}
	if len(details) < debt.MaxPaymentDetails {
		params.ReplyMarkup = models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: buttonPaymentMore, CallbackData: paymentCallback}}}}
	}
	if _, err := b.SendMessage(ctx, params); err != nil {
		h.logger.Error("не удалось отправить сообщение в Telegram", "error", err)
	}
	return true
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
	if !strings.HasPrefix(q.Data, paymentCallback) {
		return false
	}
	raw, deleting := strings.CutPrefix(q.Data, paymentDelCallback)
	h.answer(ctx, b, q.ID, "", false)
	if q.Message.Message == nil || q.Message.Message.Chat.Type != models.ChatTypePrivate || h.debts == nil {
		return true
	}
	if !deleting {
		h.showPayment(ctx, b, q.From.ID)
		return true
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return true
	}
	details, err := h.debts.DeletePaymentDetails(ctx, q.From.ID, id)
	if err != nil {
		h.send(ctx, b, q.From.ID, h.userError(err, q.From.ID))
		return true
	}
	h.setDebtStep(q.From.ID, debtStepPayment)
	text, rows := paymentScreen(details)
	h.editMarkup(ctx, b, q.Message.Message, text, rows)
	return true
}
