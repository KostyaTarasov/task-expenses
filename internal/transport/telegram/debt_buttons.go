package telegram

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func parseCallback(data string) (string, int64, bool) {
	parts := strings.Split(data, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return "", 0, false
	}
	switch parts[0] {
	case cbDebtLink, cbDebtAccept, cbDebtAcceptPaid, cbDebtReject, cbPaymentAccept, cbPaymentReject, cbDebtCancel, cbDebtUnsentRemove, cbDebtDrop, cbDebtKeep, cbDebtSent, cbDebtRemind,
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
		rows = append(rows, []models.InlineKeyboardButton{
			{Text: fitName(d.Counterparty, func(name string) string { return fmt.Sprintf(buttonDebtSendUnsent, name, debtSum(d)) }), CallbackData: callback(cbDebtLink, d.ID, true)},
			{Text: buttonDebtCancelSmall, CallbackData: callback(cbDebtUnsentRemove, d.ID, true)},
		})
	}
	switch len(list.Outgoing) {
	case 0:
	case 1:
		d := list.Outgoing[0]
		rows = append(rows, []models.InlineKeyboardButton{
			{Text: fitName(d.Counterparty, func(name string) string {
				return fmt.Sprintf(buttonSentOne, name, debtAmount(d.Remaining, d.Currency))
			}), CallbackData: callback(cbDebtSent, d.ID, true)},
			{Text: buttonDebtCancelSmall, CallbackData: callback(cbDebtCancel, d.ID, true)},
		})
	default:
		rows = append(rows, []models.InlineKeyboardButton{{Text: fmt.Sprintf(buttonSentMany, len(list.Outgoing)), CallbackData: sentListCallback}})
	}
	seenDetails, seenAmounts := map[string]bool{}, map[string]bool{}
	for _, d := range list.Items {
		if d.Status != domain.DebtConfirmed || !d.Debtor(userID) {
			continue
		}
		key := personKey(d, userID) + "|" + d.Currency
		if seenAmounts[key] {
			continue
		}
		var owed, owe []domain.Debt
		for _, other := range list.Items {
			if other.Status != domain.DebtConfirmed || other.Currency != d.Currency || personKey(other, userID) != personKey(d, userID) {
				continue
			}
			switch other.Direction {
			case domain.OwedToMe:
				owed = append(owed, other)
			case domain.IOwe:
				owe = append(owe, other)
			}
		}
		settlements := map[int64]bool{}
		for _, debt := range append(append([]domain.Debt(nil), owed...), owe...) {
			if debt.Remaining > 0 && debt.SettlementID != nil {
				settlements[*debt.SettlementID] = true
			}
		}
		var owedSum, oweSum domain.Money
		for _, debt := range owed {
			owedSum += netDetailAmount(debt, settlements)
		}
		for _, debt := range owe {
			oweSum += netDetailAmount(debt, settlements)
		}
		remaining := oweSum - owedSum
		seenAmounts[key] = true
		if remaining <= 0 {
			continue
		}
		name := personName(d)
		if len(owe) > 0 {
			name = personName(owe[0])
		}
		amount := debtAmount(remaining, d.Currency)
		copyAmount := strings.ReplaceAll(strings.TrimSuffix(remaining.String(), ".00"), ".", ",")
		rows = append(rows, []models.InlineKeyboardButton{copyDebtText(fitName(name, func(n string) string {
			return fmt.Sprintf(buttonCopyDebtAmount, n, amount)
		}), copyAmount)})
		for _, debt := range owe {
			for _, details := range debt.PayTo {
				key := personKey(debt, userID) + "|" + details.Bank + "|" + details.Number
				if seenDetails[key] || details.Number == "" || utf8.RuneCountInString(details.Number) > 256 {
					continue
				}
				seenDetails[key] = true
				label := fitName(personName(debt)+" · "+details.Bank, func(n string) string {
					return fmt.Sprintf(buttonCopyDebtDetails, n)
				})
				rows = append(rows, []models.InlineKeyboardButton{copyDebtText(label, details.Number)})
			}
		}
	}
	return rows[:min(len(rows), maxDebtButtons)]
}

func copyDebtText(label, text string) models.InlineKeyboardButton {
	return models.InlineKeyboardButton{Text: label, CopyText: &models.CopyTextButton{Text: text}}
}
