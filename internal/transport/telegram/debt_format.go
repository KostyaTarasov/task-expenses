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

func formatDebts(list domain.DebtList, userID int64, lang string, today time.Time) string {
	if len(list.Items) == 0 && len(list.Invites) == 0 && len(list.Outgoing) == 0 && len(list.Unsent) == 0 && len(list.SettlementRequests) == 0 {
		return langText(textDebtsEmpty, textDebtsEmptyEN, lang)
	}
	var lines []string
	if len(list.Invites) > 0 {
		lines = append(lines, "", "<b>"+langText(textDebtsInvites, textDebtsInvitesEN, lang)+"</b>")
		for _, d := range list.Invites {
			owed := langText(textDebtsInviteOwe, textDebtsInviteOweEN, lang)
			if d.Direction == domain.OwedToMe {
				owed = langText(textDebtsInviteOwed, textDebtsInviteOwedEN, lang)
			}
			lines = append(lines, "• "+html.EscapeString(d.Counterparty)+owed+html.EscapeString(debtSum(d, lang)))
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
			{domain.OwedToMe, langText(textDebtsOwedToMe, textDebtsOwedToMeEN, lang), owedTotal},
			{domain.IOwe, langText(textDebtsIOwe, textDebtsIOweEN, lang), oweTotal},
		} {
			approx, present := "", false
			for _, d := range list.Items {
				if d.Direction == side.direction {
					present = true
					if foreign(d.Currency) {
						approx = langText(textDebtsApprox, textDebtsApproxEN, lang)
					}
				}
			}
			if present {
				lines = append(lines, "<b>"+side.title+approx+rubles(side.total)+"</b>")
			}
		}
		lines = append(lines, personGroups(list, userID, lang, today)...)
	}
	if list.Warning != "" {
		lines = append(lines, "", langText(textWarning, textWarningEN, lang)+html.EscapeString(list.Warning))
	}
	if len(list.SettlementRequests) > 0 {
		lines = append(lines, "", langText(textSettlementRequests, textSettlementRequestsEN, lang))
		for _, request := range list.SettlementRequests {
			name := html.EscapeString(request.Counterparty)
			if request.Kind == domain.SettlementIncrease {
				amount := html.EscapeString(debtAmount(request.AdditionalAmount, request.Currency))
				if request.Incoming {
					lines = append(lines, fmt.Sprintf(langText(textSettlementIncreaseIncoming, textSettlementIncreaseIncomingEN, lang), name, amount))
				} else {
					lines = append(lines, fmt.Sprintf(langText(textSettlementIncreaseOutgoing, textSettlementIncreaseOutgoingEN, lang), amount, name))
				}
			} else if request.Incoming {
				lines = append(lines, fmt.Sprintf(langText(textSettlementIncoming, textSettlementIncomingEN, lang), name, settlementOutcome(request, lang)))
			} else {
				lines = append(lines, fmt.Sprintf(langText(textSettlementPendingLine, textSettlementPendingLineEN, lang), name, settlementOutcome(request, lang)))
			}
		}
	}
	if len(list.Unsent) > 0 {
		lines = append(lines, "", langText(textDebtsUnsent, textDebtsUnsentEN, lang))
	}
	if len(list.Outgoing) > 0 {
		lines = append(lines, "", langText(textDebtsOutgoing, textDebtsOutgoingEN, lang))
		link := false
		for _, d := range list.Outgoing {
			line := fmt.Sprintf(langText(textDebtsOutgoingLine, textDebtsOutgoingLineEN, lang), html.EscapeString(d.Counterparty), html.EscapeString(debtAmount(d.Remaining, d.Currency)))
			if linkOnly(d) {
				line += langText(textDebtsOutgoingLinkMark, textDebtsOutgoingLinkMarkEN, lang)
				if d.InviteExpired {
					line += langText(textDebtsOutgoingLinkExpired, textDebtsOutgoingLinkExpiredEN, lang)
				}
				link = true
			}
			lines = append(lines, line)
		}
		if link {
			lines = append(lines, langText(textDebtsOutgoingLink, textDebtsOutgoingLinkEN, lang))
		}
	}
	hint := langText(textDebtsHint, textDebtsHintEN, lang)
	if len(list.Items) > 0 {
		hint = langText(textDebtsHintFolded, textDebtsHintFoldedEN, lang)
	}
	lines = append(lines, "", hint)
	return strings.TrimPrefix(strings.Join(lines, "\n"), "\n")
}

func linkOnly(d domain.Debt) bool {
	return d.Status == domain.DebtPersonal && d.InviteeID == nil && d.InviteUntil != nil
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
func settlementParts(request domain.DebtSettlementRequest, lang string) string {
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
		text += fmt.Sprintf(langText(textSettlementOwedPart, textSettlementOwedPartEN, lang), owedText)
	}
	if oweText != "" {
		text += fmt.Sprintf(langText(textSettlementOwePart, textSettlementOwePartEN, lang), oweText)
	}
	return text
}

func absMoney(m domain.Money) domain.Money {
	if m < 0 {
		return -m
	}
	return m
}

func settlementOutcome(request domain.DebtSettlementRequest, lang string) string {
	if request.Kind == domain.SettlementBalance || request.ResidualCurrency != "" {
		if request.ResidualAmount == 0 {
			return langText(textSettlementOutcomeEven, textSettlementOutcomeEvenEN, lang)
		}
		amount := html.EscapeString(debtAmount(request.ResidualAmount, request.ResidualCurrency))
		if request.ResidualDirection == domain.OwedToMe {
			return langText(textSettlementOutcomeOwed, textSettlementOutcomeOwedEN, lang) + amount
		}
		return langText(textSettlementOutcomeOwe, textSettlementOutcomeOweEN, lang) + amount
	}
	if request.NetRUB > 0 {
		return langText(textSettlementOutcomeOwed, textSettlementOutcomeOwedEN, lang) + rubles(request.NetRUB)
	}
	if request.NetRUB < 0 {
		return langText(textSettlementOutcomeOwe, textSettlementOutcomeOweEN, lang) + rubles(-request.NetRUB)
	}
	return langText(textSettlementOutcomeEven, textSettlementOutcomeEvenEN, lang)
}

func who(d domain.Debt, format string) string {
	name := html.EscapeString(d.Counterparty)
	account := strings.TrimSpace(d.Account)
	if account != "" && !strings.EqualFold(account, strings.TrimSpace(d.Counterparty)) {
		name += fmt.Sprintf(format, html.EscapeString(account))
	}
	return name
}

func personGroups(list domain.DebtList, userID int64, lang string, today time.Time) []string {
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
		lines = append(lines, "", "👤 <b>"+html.EscapeString(name)+"</b>")
		for _, d := range visible {
			lines = append(lines, personLine(d, mixed, lang, today))
		}
		lines = append(lines, personTotal(owed, owe, lang))
		for _, d := range owe {
			if len(d.PayTo) > 0 {
				lines = append(lines, payToLines(d.PayTo, lang)...)
				break
			}
		}
	}
	return lines
}

func personLine(d domain.Debt, mixed bool, lang string, today time.Time) string {
	line := "• "
	if mixed {
		if d.Direction == domain.OwedToMe {
			line += langText(textPersonLineOwed, textPersonLineOwedEN, lang)
		} else {
			line += langText(textPersonLineOwe, textPersonLineOweEN, lang)
		}
	}
	return line + debtDetails(d, lang, today)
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

func personTotal(owed, owe []domain.Debt, lang string) string {
	if len(owed) == 0 || len(owe) == 0 {
		native, rubleText := moneyTotal(append(owed, owe...))
		if len(owed) > 0 {
			return fmt.Sprintf(langText(textPersonTotalOwed, textPersonTotalOwedEN, lang), native) + rubleText
		}
		return fmt.Sprintf(langText(textPersonTotalOwe, textPersonTotalOweEN, lang), native) + rubleText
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
			detail = fmt.Sprintf(langText(textPersonTotalNet, textPersonTotalNetEN, lang), html.EscapeString(debtAmount(larger, currency)), html.EscapeString(debtAmount(smaller, currency)))
		}
	} else {
		value, known := netRubles(owed, owe)
		if !known {
			return langText(textPersonTotalUnknown, textPersonTotalUnknownEN, lang)
		}
		net = value
		amount = "≈ " + rubles(absMoney(net))
	}
	total := langText(textPersonTotalEven, textPersonTotalEvenEN, lang)
	switch {
	case net > 0:
		total = fmt.Sprintf(langText(textPersonTotalOwed, textPersonTotalOwedEN, lang), amount) + rubleText
	case net < 0:
		total = fmt.Sprintf(langText(textPersonTotalOwe, textPersonTotalOweEN, lang), amount) + rubleText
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

func debtDetails(d domain.Debt, lang string, today time.Time) string {
	line := html.EscapeString(debtSum(d, lang))
	if d.DueAt != nil {
		layout := "02.01"
		if d.DueAt.Year() != today.Year() {
			layout = "02.01.06"
		}
		line += fmt.Sprintf(langText(textDebtsDue, textDebtsDueEN, lang), d.DueAt.Format(layout))
		if dayKey(d.DueAt.Time) < dayKey(today) {
			line += langText(textDebtsOverdue, textDebtsOverdueEN, lang)
		}
	}
	if d.Unconfirmed > 0 {
		line += fmt.Sprintf(langText(textDebtsUnconfirmed, textDebtsUnconfirmedEN, lang), debtAmount(d.Unconfirmed, d.Currency))
	}
	if comment := domain.SettlementCommentLines(d.Comment); comment != "" {
		line += " · " + html.EscapeString(comment)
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

func debtSum(d domain.Debt, lang string) string {
	text := debtAmount(d.Remaining, d.Currency)
	if d.Repaid > 0 {
		text += fmt.Sprintf(langText(textDebtsOf, textDebtsOfEN, lang), debtAmount(d.Amount, d.Currency))
	}
	if foreign(d.Currency) && d.RemainingRUB != nil {
		text += " (" + rubles(*d.RemainingRUB) + ")"
	}
	return text
}

func inviteCard(d domain.Debt, lang string) string {
	owed := langText(textInviteCardOwe, textInviteCardOweEN, lang)
	if d.Direction == domain.OwedToMe {
		owed = langText(textInviteCardOwed, textInviteCardOwedEN, lang)
	}
	lines := []string{fmt.Sprintf(langText(textInviteCard, textInviteCardEN, lang), html.EscapeString(d.Counterparty)), owed + html.EscapeString(debtSum(d, lang))}
	if d.DueAt != nil {
		lines = append(lines, fmt.Sprintf(langText(textInviteCardDue, textInviteCardDueEN, lang), d.DueAt.Format("02.01.2006")))
	}
	if d.Comment != "" {
		lines = append(lines, fmt.Sprintf(langText(textInviteCardNote, textInviteCardNoteEN, lang), html.EscapeString(d.Comment)))
	}
	hint := langText(textInviteCardHint, textInviteCardHintEN, lang)
	if d.Direction == domain.IOwe {
		hint = langText(textInviteCardHintOwe, textInviteCardHintOweEN, lang)
	}
	return strings.Join(append(lines, "", hint), "\n")
}

func paymentCard(d domain.Debt, payment domain.DebtPayment, lang string) string {
	return fmt.Sprintf(langText(textPaymentCard, textPaymentCardEN, lang), who(d, accountFormat(lang)), html.EscapeString(debtAmount(payment.Amount, d.Currency)), html.EscapeString(debtAmount(d.Amount, d.Currency)))
}

func accountFormat(lang string) string {
	if lang == domain.LanguageEnglish {
		return textEventAccountEN
	}
	return textEventAccount
}

func debtEvent(event domain.DebtEvent, lang string) (string, models.ReplyMarkup) {
	if event.Settlement != nil {
		request := event.Settlement
		name := html.EscapeString(request.Counterparty)
		switch event.Kind {
		case domain.SettlementProposed:
			if request.Kind == domain.SettlementIncrease {
				return fmt.Sprintf(langText(textSettlementIncreaseProposed, textSettlementIncreaseProposedEN, lang), name, html.EscapeString(debtAmount(request.AdditionalAmount, request.Currency))), inlineRow(settlementButtons(*request, lang, false))
			}
			return fmt.Sprintf(langText(textSettlementProposed, textSettlementProposedEN, lang), name, settlementParts(*request, lang), settlementOutcome(*request, lang)), inlineRow(settlementButtons(*request, lang, false))
		case domain.SettlementAccepted:
			if request.Kind == domain.SettlementIncrease {
				return fmt.Sprintf(langText(textSettlementIncreaseAccepted, textSettlementIncreaseAcceptedEN, lang), name, html.EscapeString(debtAmount(request.AdditionalAmount, request.Currency))), nil
			}
			return fmt.Sprintf(langText(textSettlementAccepted, textSettlementAcceptedEN, lang), name), nil
		case domain.SettlementRejected:
			if request.Kind == domain.SettlementIncrease {
				return fmt.Sprintf(langText(textSettlementIncreaseRejected, textSettlementIncreaseRejectedEN, lang), name, html.EscapeString(debtAmount(request.AdditionalAmount, request.Currency))), nil
			}
			return fmt.Sprintf(langText(textSettlementRejected, textSettlementRejectedEN, lang), name), nil
		}
	}
	if len(event.Parts) > 1 {
		return paymentsEvent(event, lang)
	}
	d := event.Debt
	name, sum := who(d, accountFormat(lang)), html.EscapeString(debtSum(d, lang))
	paid := ""
	if event.Payment != nil {
		paid = html.EscapeString(debtAmount(event.Payment.Amount, d.Currency))
	}
	rest := langText(textEventClosed, textEventClosedEN, lang)
	if d.Remaining > 0 {
		rest = fmt.Sprintf(langText(textEventLeft, textEventLeftEN, lang), sum)
	}
	switch event.Kind {
	case domain.DebtInvited:
		return inviteCard(d, lang), inviteButtons(d, lang)
	case domain.PaymentProposed:
		if event.Payment != nil {
			return paymentCard(d, *event.Payment, lang), paymentButtons(event.Payment.ID, lang)
		}
	case domain.DebtAccepted:
		var markup models.ReplyMarkup
		if event.NeedsPaymentDetails {
			markup = inlineRow([]models.InlineKeyboardButton{{Style: "primary", Text: langText(buttonPaymentSet, buttonPaymentSetEN, lang), CallbackData: paymentCallback}})
		}
		return fmt.Sprintf(langText(textEventAccepted, textEventAcceptedEN, lang), name, sum), markup
	case domain.DebtRejected:
		return fmt.Sprintf(langText(textEventRejected, textEventRejectedEN, lang), name, sum), nil
	case domain.DebtChanged:
		text := fmt.Sprintf(langText(textEventChanged, textEventChangedEN, lang), name, sum)
		if d.DueAt != nil {
			text += fmt.Sprintf(langText(textDebtsDue, textDebtsDueEN, lang), d.DueAt.Format("02.01.2006"))
		}
		return text, nil
	case domain.DebtForgiven:
		return fmt.Sprintf(langText(textEventForgiven, textEventForgivenEN, lang), name, sum), nil
	case domain.PaymentAdded:
		return fmt.Sprintf(langText(textEventPayment, textEventPaymentEN, lang), name, paid, rest), nil
	case domain.PaymentConfirmed:
		return fmt.Sprintf(langText(textEventPayOK, textEventPayOKEN, lang), name, paid, rest), nil
	case domain.PaymentRejected:
		return fmt.Sprintf(langText(textEventPayNo, textEventPayNoEN, lang), name, paid), nil
	case domain.PaymentRemoved:
		return fmt.Sprintf(langText(textEventPayRemoved, textEventPayRemovedEN, lang), name, paid, rest), nil
	}
	return "", nil
}

// paymentsEvent — один возврат сразу по нескольким долгам: что закрыто и сколько осталось по каждому.
func paymentsEvent(event domain.DebtEvent, lang string) (string, models.ReplyMarkup) {
	first := event.Parts[0].Debt
	name := who(first, accountFormat(lang))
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
		state := langText(textPaymentsClosed, textPaymentsClosedEN, lang)
		if rest > 0 {
			state = fmt.Sprintf(langText(textPaymentsLeft, textPaymentsLeftEN, lang), debtAmount(rest, d.Currency))
		}
		comment := ""
		if d.Comment != "" {
			comment = " · " + d.Comment
		}
		lines = append(lines, html.EscapeString(fmt.Sprintf(langText(textPaymentsPart, textPaymentsPartEN, lang), debtAmount(payment.Amount, d.Currency), debtAmount(d.Amount, d.Currency), comment, state)))
	}
	amount := debtAmount(total, first.Currency)
	list := strings.Join(lines, "\n")
	switch event.Kind {
	case domain.PaymentProposed:
		return fmt.Sprintf(langText(textPaymentsCard, textPaymentsCardEN, lang), name, html.EscapeString(amount), list), paymentsButtons(payments, amount, lang)
	case domain.PaymentConfirmed:
		return fmt.Sprintf(langText(textEventPaymentsOK, textEventPaymentsOKEN, lang), name, html.EscapeString(amount), list), nil
	case domain.PaymentRejected:
		return fmt.Sprintf(langText(textEventPaymentsNo, textEventPaymentsNoEN, lang), name, html.EscapeString(amount)), nil
	}
	return fmt.Sprintf(langText(textEventPayments, textEventPaymentsEN, lang), name, html.EscapeString(amount), list), nil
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
