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

func formatBudget(month time.Time, b domain.Budget, lang string) string {
	lines := []string{
		fmt.Sprintf(langText(textBudgetTitle, textBudgetTitleEN, lang), months[month.Month()-1]) + " " + budgetIncome(b.Saved),
		langText(textBudgetEarned, textBudgetEarnedEN, lang) + budgetMoney(b.IncomeAmount),
		langText(textBudgetSpent, textBudgetSpentEN, lang) + budgetMoney(b.ExpenseAmount),
	}
	if b.Warning != "" {
		lines = append(lines, "", langText(textWarning, textWarningEN, lang)+b.Warning)
	}
	return strings.Join(lines, "\n")
}

func budgetMoney(m domain.Money) string {
	sign := ""
	if m < 0 {
		sign, m = "−", -m
	}
	return fmt.Sprintf("%s%s,%02d ₽", sign, groupDigits(int64(m)/100), int64(m)%100)
}

// budgetIncome — поступление со знаком «+», если оно не нулевое.
func budgetIncome(m domain.Money) string {
	if m > 0 {
		return "+" + budgetMoney(m)
	}
	return budgetMoney(m)
}

// formatNetWorth — капитал; если кроме основного есть другие счета, деньги на руках расписаны по ним.
func formatNetWorth(w domain.NetWorth, accounts []domain.AccountBalance, lang string) string {
	lines := []string{
		langText(textWorthTitle, textWorthTitleEN, lang) + money(w.Total, "RUB"),
		"",
		langText(textWorthCash, textWorthCashEN, lang) + money(w.FreeCash, "RUB"),
	}
	shown := slices.DeleteFunc(slices.Clone(accounts), func(a domain.AccountBalance) bool { return a.Archived && a.Balance == 0 })
	if len(shown) > 1 {
		for _, account := range shown {
			line := langText(textWorthAccount, textWorthAccountEN, lang) + account.Name + ": " + money(account.Balance, account.Currency)
			if account.Currency != "RUB" && account.ValueRUB != nil {
				line += " ≈ " + money(*account.ValueRUB, "RUB")
			}
			lines = append(lines, line)
		}
		lines = append(lines, "")
	}
	if w.CryptoValue != 0 {
		lines = append(lines, langText(textWorthCrypto, textWorthCryptoEN, lang)+money(w.CryptoValue, "RUB"))
	}
	if w.StocksValue != 0 {
		lines = append(lines, langText(textWorthStocks, textWorthStocksEN, lang)+money(w.StocksValue, "RUB"))
	}
	lines = append(lines, langText(textWorthDeposits, textWorthDepositsEN, lang)+money(w.DepositsValue, "RUB"))
	if w.DebtsOwedToMe != 0 {
		lines = append(lines, langText(textWorthOwedToMe, textWorthOwedToMeEN, lang)+money(w.DebtsOwedToMe, "RUB"))
	}
	if w.DebtsIOwe != 0 {
		lines = append(lines, langText(textWorthIOwe, textWorthIOweEN, lang)+money(-w.DebtsIOwe, "RUB"))
	}
	if w.CoinMarketCap {
		lines = append(lines, textCoinMarketCapAttribution)
	}
	if w.Warning != "" {
		lines = append(lines, "", langText(textWarning, textWarningEN, lang)+w.Warning)
	}
	return strings.Join(lines, "\n")
}

func formatPortfolio(p domain.Portfolio, action menuAction, location *time.Location, lang string) string {
	types := []domain.AssetType{domain.CryptoAsset, domain.StockAsset}
	title, empty := langText(textAssetsTitle, textAssetsTitleEN, lang), langText(textAssetsEmpty, textAssetsEmptyEN, lang)
	switch action {
	case actionCrypto:
		types = types[:1]
		title, empty = langText(textCryptoTitle, textCryptoTitleEN, lang), langText(textCryptoEmpty, textCryptoEmptyEN, lang)
	case actionStocks:
		types = types[1:]
		title, empty = langText(textStocksTitle, textStocksTitleEN, lang), langText(textStocksEmpty, textStocksEmptyEN, lang)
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
		title, first := langText(textCryptoGroup, textCryptoGroupEN, lang), langText(textCryptoColumn, textCryptoColumnEN, lang)
		if g.assetType == domain.StockAsset {
			title, first = langText(textStocksGroup, textStocksGroupEN, lang), langText(textStocksColumn, textStocksColumnEN, lang)
		}
		sign := currencySigns[string(g.currency)]
		if sign == "" {
			sign = string(g.currency)
		}
		crypto := g.assetType == domain.CryptoAsset
		rows := [][]string{{first, langText(textAssetPrice, textAssetPriceEN, lang), langText(textAssetValue, textAssetValueEN, lang) + " " + sign, langText(textAssetProfit, textAssetProfitEN, lang) + " " + sign, langText(textAssetPercent, textAssetPercentEN, lang)}}
		var value, profit, cost domain.Money
		for _, position := range g.positions {
			row := []string{position.Ticker, "—", "—", "—", "—"}
			if position.Price != nil {
				row[1] = tableMoney(domain.Value(domain.Quantity(100_000_000), *position.Price), false)
			}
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
			rows = append(rows, []string{langText(textTotal, textTotalEN, lang), "", tableMoney(value, false), tableMoney(profit, true), tablePercent(profit, cost)})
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
		lines = append(lines, langText(textTotalRUB, textTotalRUBEN, lang)+"<b>"+html.EscapeString(money(totalRUB, "RUB"))+"</b>")
	}
	if oldest != nil {
		lines = append(lines, langText(textPricesAt, textPricesAtEN, lang)+oldest.In(location).Format("02.01 15:04"))
	}
	if p.CoinMarketCap && slices.Contains(types, domain.CryptoAsset) {
		lines = append(lines, textCoinMarketCapAttribution)
	}
	if p.Warning != "" {
		lines = append(lines, langText(textWarning, textWarningEN, lang)+html.EscapeString(p.Warning))
	}
	return strings.Join(lines, "\n")
}

// formatCredits показывает действующие графики по дате ближайшего платежа и отдельно — поставленные на паузу.
func formatCredits(credits []domain.Credit, today time.Time, lang string) string {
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
		return langText(textCreditsEmpty, textCreditsEmptyEN, lang)
	}
	slices.SortStableFunc(active, func(a, b domain.Credit) int { return a.NextDueAt(today).Compare(b.NextDueAt(today)) })
	lines := []string{langText(textCreditsTitle, textCreditsTitleEN, lang)}
	if len(active) > 0 {
		rows := [][]string{{langText(textCreditName, textCreditNameEN, lang), langText(textCreditAmount, textCreditAmountEN, lang), langText(textCreditNext, textCreditNextEN, lang)}}
		var total domain.Money
		for _, c := range active {
			name := []rune(c.Name)
			if len(name) > 14 {
				name = append(name[:13], '…')
			}
			due := c.NextDueAt(today)
			when := due.Format("02.01")
			if due.Equal(today) {
				when = langText(textCreditToday, textCreditTodayEN, lang)
			}
			rows = append(rows, []string{string(name), groupDigits(int64(c.Amount)/100) + " ₽", when})
			total += c.Amount
		}
		lines = append(lines, table(rows, false), langText(textCreditsTotal, textCreditsTotalEN, lang)+"<b>"+html.EscapeString(money(total, "RUB"))+"</b>")
		first := active[0]
		firstDue := first.NextDueAt(today)
		if days := int(firstDue.Sub(today) / (24 * time.Hour)); days >= 1 && days <= 3 {
			forms := textDayForms
			if lang == domain.LanguageEnglish {
				forms = textDayFormsEN
			}
			lines = append(lines, fmt.Sprintf(langText(textCreditAdvanceWarning, textCreditAdvanceWarningEN, lang), plural(days, forms), html.EscapeString(first.Name), money(first.Amount, "RUB"), firstDue.Format("02.01")))
		}
	}
	if len(paused) > 0 {
		lines = append(lines, langText(textCreditsPaused, textCreditsPausedEN, lang)+html.EscapeString(strings.Join(paused, ", ")))
	}
	if len(active) > 0 {
		lines = append(lines, langText(textCreditsHint, textCreditsHintEN, lang))
	}
	return strings.Join(lines, "\n")
}

// formatDeposits — вклады таблицами по валютам, как крипта и акции: рубли первыми, валюта в шапке колонки
// суммы, а не в каждой строке, чтобы таблица влезала в экран телефона. Внутри таблицы вклады идут
// по дате окончания: ближайшие сверху, бессрочные внизу.
func formatDeposits(deposits []domain.DepositView, lang string) string {
	sorted := make([]domain.DepositView, 0, len(deposits))
	for _, deposit := range deposits {
		if deposit.ClosedAt == nil {
			sorted = append(sorted, deposit)
		}
	}
	if len(sorted) == 0 {
		return langText(textDepositsEmpty, textDepositsEmptyEN, lang)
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
			bank = []rune(langText(textDepositUnnamed, textDepositUnnamedEN, lang))
		}
		if len(bank) > 12 {
			bank = append(bank[:11], '…')
		}
		until := "—"
		if d.State.Matured {
			until = langText(textDepositMatured, textDepositMaturedEN, lang)
		} else if d.State.MaturityAt != nil {
			until = d.State.MaturityAt.Format("02.01.06")
		}
		if groups[d.Currency] == nil {
			sign := currencySigns[d.Currency]
			if sign == "" {
				sign = d.Currency
			}
			currencies = append(currencies, d.Currency)
			groups[d.Currency] = [][]string{{langText(textDepositBank, textDepositBankEN, lang), langText(textDepositAmount, textDepositAmountEN, lang) + " " + sign, langText(textDepositRate, textDepositRateEN, lang), langText(textDepositUntil, textDepositUntilEN, lang)}}
		}
		groups[d.Currency] = append(groups[d.Currency], []string{string(bank), groupDigits(int64(d.State.Balance+d.State.AccruedInterest) / 100), rate(d.CurrentRateBP()), until})
		if d.ValueRUB != nil {
			total += *d.ValueRUB
		}
	}
	lines := []string{langText(textDepositsTitle, textDepositsTitleEN, lang)}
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
	lines = append(lines, "", langText(textDepositsTotal, textDepositsTotalEN, lang)+"<b>"+html.EscapeString(money(total, "RUB"))+"</b>")
	return strings.Join(lines, "\n")
}
