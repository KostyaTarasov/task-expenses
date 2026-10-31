package telegram

import (
	"fmt"
	"html"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func formatBudget(month time.Time, b domain.Budget) string {
	lines := []string{
		fmt.Sprintf(textBudgetTitle, months[month.Month()-1]),
		textBudgetEarned + budgetMoney(b.IncomeAmount),
		textBudgetSpent + budgetMoney(-b.ExpenseAmount),
		textBudgetSaved + budgetIncome(b.Saved) + savedShare(b.Saved, b.IncomeAmount),
	}
	// Ниже — куда ушли накопления: вложения без минуса, потому что деньги не потеряны, а лежат в акциях,
	// крипте и на вкладах. Строки видны даже нулевые, чтобы экран каждый месяц выглядел одинаково, но только
	// если у пользователя вообще есть акции, крипта или вклады.
	var invested []string
	if b.HasStocks || b.InvestedInStocks != 0 {
		invested = append(invested, textBudgetToStocks+budgetMoney(b.InvestedInStocks))
	}
	if b.HasCrypto || b.InvestedInCrypto != 0 {
		invested = append(invested, textBudgetToCrypto+budgetMoney(b.InvestedInCrypto))
	}
	if b.HasDeposits || b.InvestedInDeposits != 0 || b.DepositPaidOut != 0 || b.DepositReturned != 0 {
		invested = append(invested,
			textBudgetToDeposits+budgetMoney(b.InvestedInDeposits),
			textBudgetInterest+budgetIncome(b.DepositPaidOut),
		)
	}
	// Возврат тела вклада бывает редко, раз в полгода-год, поэтому строка видна только в месяц возврата.
	if b.DepositReturned != 0 {
		invested = append(invested, textBudgetReturned+budgetIncome(b.DepositReturned))
	}
	if b.AssetsSold != 0 {
		invested = append(invested, textBudgetSold+budgetIncome(b.AssetsSold))
	}
	if len(invested) > 0 {
		lines = append(append(lines, ""), invested...)
	}
	if b.Warning != "" {
		lines = append(lines, "", textWarning+b.Warning)
	}
	return strings.Join(lines, "\n")
}

// savedShare — какая доля дохода накоплена, в целых процентах: « (67%)», при перерасходе « (−3%)».
// Без дохода доли нет.
func savedShare(saved, income domain.Money) string {
	if income <= 0 {
		return ""
	}
	value, sign := int64(saved), ""
	if value < 0 {
		value, sign = -value, "−"
	}
	return fmt.Sprintf(" (%s%d%%)", sign, (value*200/int64(income)+1)/2)
}

// budgetMoney — сумма в рублях без «,00», если копеек нет, как в итоге дня.
func budgetMoney(m domain.Money) string {
	if m < 0 {
		return "−" + rubles(-m)
	}
	return rubles(m)
}

// budgetIncome — поступление со знаком «+», если оно не нулевое.
func budgetIncome(m domain.Money) string {
	if m > 0 {
		return "+" + budgetMoney(m)
	}
	return budgetMoney(m)
}

// formatNetWorth — капитал; если кроме основного есть другие счета, деньги на руках расписаны по ним.
func formatNetWorth(w domain.NetWorth, accounts []domain.AccountBalance) string {
	lines := []string{
		textWorthTitle + money(w.Total, "RUB"),
		"",
		textWorthCash + money(w.FreeCash, "RUB"),
	}
	shown := slices.DeleteFunc(slices.Clone(accounts), func(a domain.AccountBalance) bool { return a.Archived && a.Balance == 0 })
	if len(shown) > 1 {
		for _, account := range shown {
			line := textWorthAccount + account.Name + ": " + money(account.Balance, account.Currency)
			if account.Currency != "RUB" && account.ValueRUB != nil {
				line += " ≈ " + money(*account.ValueRUB, "RUB")
			}
			lines = append(lines, line)
		}
		// Пустая строка отделяет список счетов от крипты, акций и вкладов.
		lines = append(lines, "")
	}
	if w.CryptoValue != 0 {
		lines = append(lines, textWorthCrypto+money(w.CryptoValue, "RUB"))
	}
	if w.StocksValue != 0 {
		lines = append(lines, textWorthStocks+money(w.StocksValue, "RUB"))
	}
	lines = append(lines, textWorthDeposits+money(w.DepositsValue, "RUB"))
	if w.DebtsOwedToMe != 0 {
		lines = append(lines, textWorthOwedToMe+money(w.DebtsOwedToMe, "RUB"))
	}
	if w.DebtsIOwe != 0 {
		lines = append(lines, textWorthIOwe+money(-w.DebtsIOwe, "RUB"))
	}
	if w.Warning != "" {
		lines = append(lines, "", textWarning+w.Warning)
	}
	return strings.Join(lines, "\n")
}

func formatPortfolio(p domain.Portfolio, action menuAction, location *time.Location) string {
	types := []domain.AssetType{domain.CryptoAsset, domain.StockAsset}
	title, empty := textAssetsTitle, textAssetsEmpty
	switch action {
	case actionCrypto:
		types = types[:1]
		title, empty = textCryptoTitle, textCryptoEmpty
	case actionStocks:
		types = types[1:]
		title, empty = textStocksTitle, textStocksEmpty
	}
	type group struct {
		assetType domain.AssetType
		currency  domain.Currency
		positions []domain.Position
	}
	var groups []*group
	var oldest *time.Time
	var totalRUB domain.Money
	for _, assetType := range types {
		for _, position := range p.Positions {
			if position.AssetType != assetType {
				continue
			}
			var current *group
			for _, g := range groups {
				if g.assetType == assetType && g.currency == position.CostCurrency {
					current = g
				}
			}
			if current == nil {
				current = &group{assetType: assetType, currency: position.CostCurrency}
				groups = append(groups, current)
			}
			current.positions = append(current.positions, position)
			if position.ValueRUB != nil {
				totalRUB += *position.ValueRUB
			}
			if position.PriceUpdatedAt != nil && (oldest == nil || position.PriceUpdatedAt.Before(*oldest)) {
				oldest = position.PriceUpdatedAt
			}
		}
	}
	if len(groups) == 0 {
		return empty
	}
	lines := []string{title}
	for _, g := range groups {
		title, first := textCryptoGroup, textCryptoColumn
		if g.assetType == domain.StockAsset {
			title, first = textStocksGroup, textStocksColumn
		}
		sign := currencySigns[string(g.currency)]
		if sign == "" {
			sign = string(g.currency)
		}
		// У крипты количество монет без цены мало что говорит, поэтому колонки «Кол-во» нет: только сумма, прибыль и процент.
		crypto := g.assetType == domain.CryptoAsset
		rows := [][]string{{first, textAssetQuantity, textAssetValue + " " + sign, textAssetProfit + " " + sign, textAssetPercent}}
		var value, profit, cost domain.Money
		for _, position := range g.positions {
			row := []string{position.Ticker, shortQuantity(position.Quantity), "—", "—", "—"}
			if position.Value != nil {
				row[2] = tableMoney(*position.Value, false)
				value += *position.Value
			}
			if position.Profit != nil {
				row[3] = tableMoney(*position.Profit, true)
				row[4] = tablePercent(*position.Profit, position.Cost)
				profit += *position.Profit
				cost += position.Cost
			}
			rows = append(rows, row)
		}
		if len(g.positions) > 1 {
			rows = append(rows, []string{textTotal, "", tableMoney(value, false), tableMoney(profit, true), tablePercent(profit, cost)})
		}
		if crypto {
			for i, row := range rows {
				rows[i] = slices.Delete(row, 1, 2)
			}
		}
		// Заголовки по центру над значениями; справа от «%» остаётся место под кнопку копирования,
		// которую Telegram рисует в правом верхнем углу блока.
		centerColumns(rows)
		// Колонки через один пробел: на телефоне в блок влезает около 39 символов, шире — строки переносятся.
		renderedTable := tableWithSeparator(rows, len(g.positions) > 1, " ")
		if len(groups) == 1 {
			lines = append(lines, renderedTable)
			continue
		}
		lines = append(lines, "", "<b>"+title+"</b>", renderedTable)
	}
	lines = append(lines, "")
	if len(groups) > 1 || groups[0].currency != domain.RUB {
		lines = append(lines, textTotalRUB+"<b>"+html.EscapeString(money(totalRUB, "RUB"))+"</b>")
	}
	if oldest != nil {
		lines = append(lines, textPricesAt+oldest.In(location).Format("02.01 15:04"))
	}
	if p.Warning != "" {
		lines = append(lines, textWarning+html.EscapeString(p.Warning))
	}
	return strings.Join(lines, "\n")
}

// formatCredits показывает действующие графики по дате ближайшего платежа и отдельно — поставленные на паузу.
func formatCredits(credits []domain.Credit, today time.Time) string {
	var active []domain.Credit
	var paused []string
	for _, c := range credits {
		if c.Active {
			active = append(active, c)
		} else {
			paused = append(paused, c.Name)
		}
	}
	if len(active) == 0 && len(paused) == 0 {
		return textCreditsEmpty
	}
	slices.SortStableFunc(active, func(a, b domain.Credit) int { return a.NextDueAt(today).Compare(b.NextDueAt(today)) })
	lines := []string{textCreditsTitle}
	if len(active) > 0 {
		rows := [][]string{{textCreditName, textCreditAmount, textCreditNext}}
		var total domain.Money
		for _, c := range active {
			name := []rune(c.Name)
			if len(name) > 14 {
				name = append(name[:13], '…')
			}
			due := c.NextDueAt(today)
			when := due.Format("02.01")
			if due.Equal(today) {
				when = textCreditToday
			}
			rows = append(rows, []string{string(name), groupDigits(int64(c.Amount)/100) + " ₽", when})
			total += c.Amount
		}
		lines = append(lines, table(rows, false), textCreditsTotal+"<b>"+html.EscapeString(money(total, "RUB"))+"</b>")
	}
	if len(paused) > 0 {
		lines = append(lines, textCreditsPaused+html.EscapeString(strings.Join(paused, ", ")))
	}
	if len(active) > 0 {
		lines = append(lines, textCreditsHint)
	}
	return strings.Join(lines, "\n")
}

// formatDeposits — вклады таблицами по валютам, как крипта и акции: рубли первыми, валюта в шапке колонки
// суммы, а не в каждой строке, чтобы таблица влезала в экран телефона. Внутри таблицы вклады идут
// по дате окончания: ближайшие сверху, бессрочные внизу.
func formatDeposits(deposits []domain.DepositView) string {
	sorted := make([]domain.DepositView, 0, len(deposits))
	for _, deposit := range deposits {
		if deposit.ClosedAt == nil {
			sorted = append(sorted, deposit)
		}
	}
	if len(sorted) == 0 {
		return textDepositsEmpty
	}
	slices.SortStableFunc(sorted, func(a, b domain.DepositView) int {
		switch {
		case a.Currency != b.Currency && (a.Currency == "RUB" || b.Currency == "RUB"):
			if a.Currency == "RUB" {
				return -1
			}
			return 1
		case a.State.MaturityAt == nil || b.State.MaturityAt == nil:
			if a.State.MaturityAt != nil {
				return -1
			}
			if b.State.MaturityAt != nil {
				return 1
			}
			return 0
		}
		return a.State.MaturityAt.Compare(b.State.MaturityAt.Time)
	})
	var currencies []string
	groups := map[string][][]string{}
	var total domain.Money
	for _, d := range sorted {
		bank := []rune(d.Bank)
		if len(bank) == 0 {
			bank = []rune(textDepositUnnamed)
		}
		if len(bank) > 12 {
			bank = append(bank[:11], '…')
		}
		until := "—"
		if d.State.Matured {
			until = textDepositMatured
		} else if d.State.MaturityAt != nil {
			until = d.State.MaturityAt.Format("02.01.06")
		}
		if groups[d.Currency] == nil {
			sign := currencySigns[d.Currency]
			if sign == "" {
				sign = d.Currency
			}
			currencies = append(currencies, d.Currency)
			groups[d.Currency] = [][]string{{textDepositBank, textDepositAmount + " " + sign, textDepositRate, textDepositUntil}}
		}
		groups[d.Currency] = append(groups[d.Currency], []string{string(bank), groupDigits(int64(d.State.Balance+d.State.AccruedInterest) / 100), rate(d.CurrentRateBP()), until})
		if d.ValueRUB != nil {
			total += *d.ValueRUB
		}
	}
	lines := []string{textDepositsTitle}
	for i, currency := range currencies {
		rows := groups[currency]
		centerColumns(rows)
		// Прочерк у бессрочного вклада — по центру колонки, а не у правого края, как даты.
		last := len(rows[0]) - 1
		for _, row := range rows[1:] {
			if strings.TrimSpace(row[last]) == "—" {
				row[last] = center("—", utf8.RuneCountInString(row[last]), false)
			}
		}
		if i > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, tableWithSeparator(rows, false, " "))
	}
	lines = append(lines, "", textDepositsTotal+"<b>"+html.EscapeString(money(total, "RUB"))+"</b>")
	return strings.Join(lines, "\n")
}
