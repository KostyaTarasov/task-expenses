package telegram

import (
	"fmt"
	"html"
	"strconv"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot/models"
)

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
		lines = append(lines, "")
		owedTotal, oweTotal := netTotals(list, userID)
		for _, side := range []struct {
			direction domain.DebtDirection
			title     string
			total     domain.Money
		}{
			{domain.OwedToMe, textDebtsOwedToMe, owedTotal},
			{domain.IOwe, textDebtsIOwe, oweTotal},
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
					lines = append(lines, fmt.Sprintf(textSettlementIncreaseIncoming, name, amount))
				} else {
					lines = append(lines, fmt.Sprintf(textSettlementIncreaseOutgoing, amount, name))
				}
			} else if request.Incoming {
				lines = append(lines, fmt.Sprintf(textSettlementIncoming, name, settlementOutcome(request)))
			} else {
				lines = append(lines, fmt.Sprintf(textSettlementPendingLine, name, settlementOutcome(request)))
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

func personKey(d domain.Debt, userID int64) string {
	if d.HasDeletedParty() {
		return "debt:" + strconv.FormatInt(d.ID, 10)
	}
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

// moneyTotal складывает остатки по валютам и возвращает сумму и рублёвую подпись отдельно.
func moneyTotal(debts []domain.Debt) (string, string) {
	var currencies []string
	sums := map[string]domain.Money{}
	rub, rubKnown := domain.Money(0), true
	for _, d := range debts {
		if d.Remaining == 0 {
			continue
		}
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
	text, rubleText := html.EscapeString(strings.Join(parts, " + ")), ""
	if (len(currencies) == 1 && foreign(currencies[0]) || len(currencies) > 1) && rubKnown {
		rubleText = " ("
		if len(currencies) > 1 {
			rubleText += "≈ "
		}
		rubleText += rubles(rub) + ")"
	}
	return text, rubleText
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

func netRubles(owed, owe []domain.Debt) (domain.Money, bool) {
	currency, native, same := sameCurrencyNet(owed, owe)
	if same && !foreign(currency) {
		return native, true
	}
	var net domain.Money
	known := true
	for _, d := range append(append([]domain.Debt(nil), owed...), owe...) {
		amount := d.Remaining
		if foreign(d.Currency) {
			if d.RemainingRUB == nil {
				known = false
				continue
			}
			amount = *d.RemainingRUB
		}
		net += signed(d, amount)
	}
	return net, known
}

func netTotals(list domain.DebtList, userID int64) (owed, owe domain.Money) {
	groups := map[string][]domain.Debt{}
	for _, d := range list.Items {
		key := personKey(d, userID)
		groups[key] = append(groups[key], d)
	}
	for _, debts := range groups {
		var credit, debit []domain.Debt
		for _, d := range debts {
			if d.Direction == domain.OwedToMe {
				credit = append(credit, d)
			} else {
				debit = append(debit, d)
			}
		}
		net, known := netRubles(credit, debit)
		if !known {
			continue
		}
		if net > 0 {
			owed += net
		} else {
			owe -= net
		}
	}
	return owed, owe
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
			return textSettlementOutcomeEven
		}
		amount := html.EscapeString(debtAmount(request.ResidualAmount, request.ResidualCurrency))
		if request.ResidualDirection == domain.OwedToMe {
			return textSettlementOutcomeOwed + amount
		}
		return textSettlementOutcomeOwe + amount
	}
	if request.NetRUB > 0 {
		return textSettlementOutcomeOwed + rubles(request.NetRUB)
	}
	if request.NetRUB < 0 {
		return textSettlementOutcomeOwe + rubles(-request.NetRUB)
	}
	return textSettlementOutcomeEven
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
		var visible []domain.Debt
		for _, d := range debts {
			if d.Remaining > 0 {
				visible = append(visible, d)
			}
		}
		if len(visible) == 0 {
			continue
		}
		name := personName(visible[0])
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
		for _, d := range visible {
			lines = append(lines, personLine(d, name, mixed, today))
		}
		if len(debts) > 1 || debts[0].FromSettlement() {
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

func netDetailAmount(d domain.Debt, settlements map[int64]bool) domain.Money {
	if d.Remaining > 0 {
		if d.FromSettlement() {
			return 0
		}
		return d.Remaining
	}
	var settled domain.Money
	for _, payment := range d.Payments {
		if !payment.Confirmed || !payment.FromSettlement() || payment.SettlementID == nil || !settlements[*payment.SettlementID] {
			continue
		}
		settled += payment.Amount
	}
	return settled
}

func personTotal(owed, owe []domain.Debt) string {
	if len(owed) == 0 || len(owe) == 0 {
		native, rubleText := moneyTotal(append(owed, owe...))
		return fmt.Sprintf(textPersonTotal, native) + rubleText
	}
	amount, rubleText, detail := "", "", ""
	var net domain.Money
	if currency, native, ok := sameCurrencyNet(owed, owe); ok {
		net, amount = native, html.EscapeString(debtAmount(absMoney(native), currency))
		if foreign(currency) {
			if rub, known := netRubles(owed, owe); known {
				rubleText = " ≈ " + rubles(absMoney(rub))
			}
		}
		settlements := map[int64]bool{}
		for _, d := range append(append([]domain.Debt(nil), owed...), owe...) {
			if d.Remaining > 0 && d.SettlementID != nil {
				settlements[*d.SettlementID] = true
			}
		}
		var owedSum, oweSum domain.Money
		for _, d := range owed {
			owedSum += netDetailAmount(d, settlements)
		}
		for _, d := range owe {
			oweSum += netDetailAmount(d, settlements)
		}
		if owedSum > 0 && oweSum > 0 {
			larger, smaller := owedSum, oweSum
			if net < 0 {
				larger, smaller = oweSum, owedSum
			}
			detail = fmt.Sprintf(textPersonTotalNet, html.EscapeString(debtAmount(larger, currency)), html.EscapeString(debtAmount(smaller, currency)))
		}
	} else {
		value, known := netRubles(owed, owe)
		if !known {
			return textPersonTotalUnknown
		}
		net = value
		amount = "≈ " + rubles(absMoney(net))
	}
	total := textPersonTotalEven
	switch {
	case net > 0:
		total = fmt.Sprintf(textPersonTotalOwed, amount) + rubleText
	case net < 0:
		total = fmt.Sprintf(textPersonTotalOwe, amount) + rubleText
	}
	if detail != "" && net != 0 {
		return detail + "\n" + total
	}
	return total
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
		var markup models.ReplyMarkup
		if event.NeedsPaymentDetails {
			markup = inlineRow([]models.InlineKeyboardButton{{Style: "primary", Text: buttonPaymentSet, CallbackData: paymentCallback}})
		}
		return fmt.Sprintf(textEventAccepted, name, sum), markup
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
