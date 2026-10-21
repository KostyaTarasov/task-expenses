package telegram

import (
	"context"
	"fmt"
	"html"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/KostyaTarasov/task-expenses/internal/service"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const (
	buttonBudget   = "📊 Бюджет"
	buttonCapital  = "💰 Всего"
	buttonDeposits = "🏦 Вклады"
	buttonStocks   = "📈 Акции"
	buttonCrypto   = "💎 Крипта"
	buttonRecent   = "🕒 История"
	buttonPanel    = "🌐 Веб-панель"
)

type menuAction string

const (
	actionNone      menuAction = ""
	actionStart     menuAction = "start"
	actionBudget    menuAction = "budget"
	actionCapital   menuAction = "capital"
	actionPortfolio menuAction = "portfolio"
	actionStocks    menuAction = "stocks"
	actionCrypto    menuAction = "crypto"
	actionRecent    menuAction = "recent"
	actionDeposits  menuAction = "deposits"
	actionPanel     menuAction = "panel"
)

var BotCommands = []models.BotCommand{
	{Command: "recent", Description: "История операций"},
	{Command: "budget", Description: "Бюджет за текущий месяц"},
	{Command: "capital", Description: "Сколько всего денег на сегодня"},
	{Command: "deposits", Description: "Вклады и начисленные проценты"},
	{Command: "stocks", Description: "Акции по текущим ценам"},
	{Command: "crypto", Description: "Крипта по текущим ценам"},
	{Command: "panel", Description: "Открыть веб-панель"},
	{Command: "help", Description: "Шпаргалка: что и как писать"},
}

func (h *Handler) WithMenu(investments *service.Investments) *Handler {
	h.investments = investments
	return h
}

func menuKeyboard() models.ReplyKeyboardMarkup {
	return models.ReplyKeyboardMarkup{
		Keyboard: [][]models.KeyboardButton{
			{{Text: buttonRecent}, {Text: buttonBudget}, {Text: buttonCapital}},
			{{Text: buttonDeposits}, {Text: buttonStocks}, {Text: buttonCrypto}},
			{{Text: buttonPanel}},
		},
		ResizeKeyboard: true,
		IsPersistent:   true,
	}
}

func actionFor(text string) menuAction {
	switch strings.TrimSpace(text) {
	case buttonBudget:
		return actionBudget
	case buttonCapital, "💰 Всего денег", "💰 Капитал":
		return actionCapital
	case "📈 Крипта и акции", "📈 Портфель":
		return actionPortfolio
	case buttonDeposits:
		return actionDeposits
	case buttonStocks:
		return actionStocks
	case buttonCrypto, "₿ Крипта", "🪙 Крипта":
		return actionCrypto
	case buttonRecent, "🕒 Последние", "🧾 Последние":
		return actionRecent
	case buttonPanel, "🔐 Веб-панель":
		return actionPanel
	}
	fields := strings.Fields(strings.ToLower(text))
	if len(fields) == 0 || !strings.HasPrefix(fields[0], "/") {
		return actionNone
	}
	command := strings.TrimPrefix(strings.SplitN(fields[0], "@", 2)[0], "/")
	switch command {
	case "start", "help", "menu":
		return actionStart
	case "budget":
		return actionBudget
	case "capital":
		return actionCapital
	case "portfolio":
		return actionPortfolio
	case "stocks":
		return actionStocks
	case "crypto":
		return actionCrypto
	case "recent":
		return actionRecent
	case "deposits":
		return actionDeposits
	case "panel":
		return actionPanel
	}
	return actionNone
}

const greeting = `👋 Я веду семейный бюджет. Пишите обычным текстом, своими словами: ниже только примеры, повторять их дословно не нужно. Если чего-то не хватит, я переспрошу.

<b>С чего начать</b>
• стартовые накопления: 250к на картах и наличными
С этой суммы начнёт считаться «Всего денег».

<b>Расходы и доходы</b>
• кофе 350
• вчера такси 12$
• зарплата 150к
Валюту перевожу в рубли по курсу ЦБ на дату записи.

<b>Крипта и акции</b>
• купил 0,05 ETH за 580$
• у меня 0,01 BTC, купил давно
• 10 акций SBER по 300 ₽

<b>Вклады</b>
• сегодня открыл вклад в Сбере 300к под 16% на полгода, проценты ежемесячно

<b>Исправить или спросить</b>
• удали последнюю трату
• сколько потратил на еду в этом месяце?

<b>Кнопки внизу</b>
🕒 История — последние записи
📊 Бюджет — доходы и расходы за месяц
💰 Всего — все деньги по текущим курсам
🏦 Вклады — суммы, ставки и сроки
📈 Акции и 💎 Крипта — стоимость и прибыль
🌐 Веб-панель — таблицы и правка записей

Каждый член семьи пишет со своего аккаунта, записи у всех свои.
Шпаргалка снова: /help`

func (h *Handler) runMenu(ctx context.Context, b *bot.Bot, chatID, userID int64, action menuAction) {
	if action == actionPanel {
		text, link := h.panelLink(ctx, userID)
		h.sendPanel(ctx, b, chatID, text, link)
		return
	}
	text, err := h.menuText(ctx, userID, action)
	if err != nil {
		h.logger.Error("не удалось подготовить ответ меню", "error", err, "user_id", userID, "action", action)
		h.sendWithMenu(ctx, b, chatID, "Не удалось получить данные, попробуйте позже.")
		return
	}
	mode := models.ParseMode("")
	if action != actionBudget && action != actionCapital {
		mode = models.ParseModeHTML
	}
	h.sendMenuMessage(ctx, b, chatID, text, mode)
}

func (h *Handler) menuText(ctx context.Context, userID int64, action menuAction) (string, error) {
	if action == actionStart {
		return greeting, nil
	}
	if action == actionRecent {
		return h.recentText(ctx, userID)
	}
	if h.investments == nil {
		return "Раздел пока недоступен.", nil
	}
	switch action {
	case actionBudget:
		today := h.service.Today()
		from := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, today.Location())
		to := from.AddDate(0, 1, -1)
		summary, err := h.service.Summary(ctx, domain.SummaryFilter{UserID: &userID, From: &from, To: &to})
		if err != nil {
			return "", err
		}
		budget, err := h.investments.Budget(ctx, &userID, &from, &to, summary)
		if err != nil {
			return "", err
		}
		return formatBudget(from, budget), nil
	case actionCapital:
		summary, err := h.service.Summary(ctx, domain.SummaryFilter{UserID: &userID})
		if err != nil {
			return "", err
		}
		worth, err := h.investments.NetWorth(ctx, &userID, summary)
		if err != nil {
			return "", err
		}
		return formatNetWorth(worth), nil
	case actionPortfolio, actionStocks, actionCrypto:
		portfolio, err := h.investments.Portfolio(ctx, &userID)
		if err != nil {
			return "", err
		}
		return formatPortfolio(portfolio, action, h.service.Today().Location()), nil
	case actionDeposits:
		deposits, err := h.investments.ListDeposits(ctx, &userID)
		if err != nil {
			return "", err
		}
		return formatDeposits(deposits), nil
	}
	return greeting, nil
}

var months = []string{"январь", "февраль", "март", "апрель", "май", "июнь", "июль", "август", "сентябрь", "октябрь", "ноябрь", "декабрь"}

const (
	recentLimit    = 10
	recentWidth    = 38
	recentMinLabel = 10
)

type recentEntry struct {
	date     time.Time
	added    time.Time
	id       int64
	amount   domain.Money
	original string
	what     string
}

func (h *Handler) recentText(ctx context.Context, userID int64) (string, error) {
	expenses, err := h.service.List(ctx, domain.ExpenseFilter{UserID: &userID, Order: "by_added", Limit: recentLimit})
	if err != nil {
		return "", err
	}
	incomes, err := h.service.ListIncomes(ctx, domain.IncomeFilter{UserID: &userID, Order: "by_added", Limit: recentLimit})
	if err != nil {
		return "", err
	}
	var entries []recentEntry
	for _, e := range expenses.Items {
		what, original := entryParts(e.Comment, string(e.Category))
		entries = append(entries, recentEntry{date: e.SpentAt, added: e.CreatedAt, id: e.ID, amount: -e.Amount, original: original, what: what})
	}
	for _, i := range incomes.Items {
		what, original := entryParts(i.Comment, string(i.Category))
		entries = append(entries, recentEntry{date: i.ReceivedAt, added: i.CreatedAt, id: i.ID, amount: i.Amount, original: original, what: what})
	}
	return formatRecent(entries), nil
}

func entryParts(comment, category string) (string, string) {
	text, amount, currency := service.SplitRateNote(strings.TrimSpace(comment))
	if text == "" {
		text = category
	}
	if currency == "" {
		return text, ""
	}
	return text, strings.TrimPrefix(recentMoney(amount), "+") + " " + currency
}

func formatRecent(entries []recentEntry) string {
	if len(entries) == 0 {
		return "🕒 Записей пока нет. Напишите, например: «кофе 350»."
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if !entries[i].added.Equal(entries[j].added) {
			return entries[i].added.After(entries[j].added)
		}
		return entries[i].id > entries[j].id
	})
	if len(entries) > recentLimit {
		entries = entries[:recentLimit]
	}
	withCurrency := slices.ContainsFunc(entries, func(e recentEntry) bool { return e.original != "" })
	header := []string{"Дата", "Сумма ₽", "Что"}
	if withCurrency {
		header = []string{"Дата", "Сумма ₽", "В валюте", "Что"}
	}
	rows := [][]string{header}
	for _, entry := range entries {
		row := []string{entry.date.Format("02.01"), recentMoney(entry.amount)}
		if withCurrency {
			row = append(row, entry.original)
		}
		rows = append(rows, append(row, entry.what))
	}
	used := 0
	for column := range len(header) - 1 {
		width := 0
		for _, row := range rows {
			width = max(width, utf8.RuneCountInString(row[column]))
		}
		used += width + 2
	}
	limit := max(recentMinLabel, recentWidth-used)
	for _, row := range rows[1:] {
		if label := []rune(row[len(row)-1]); len(label) > limit {
			row[len(row)-1] = strings.TrimRight(string(label[:limit-1]), " ") + "…"
		}
	}
	return strings.Join([]string{
		"🕒 <b>Последние " + strconv.Itoa(recentLimit) + " записей</b>",
		table(rows, false, len(header)-1),
		"Исправить можно сообщением, например: «удали такси» или «кофе было не 350, а 400».",
	}, "\n")
}

func recentMoney(m domain.Money) string {
	value := int64(m)
	sign := "+"
	if value < 0 {
		sign, value = "-", -value
	}
	if value%100 == 0 {
		return sign + tableDigits(value/100)
	}
	return fmt.Sprintf("%s%s,%02d", sign, tableDigits(value/100), value%100)
}

func formatBudget(month time.Time, b domain.Budget) string {
	lines := []string{
		fmt.Sprintf("📊 Бюджет за %s %d", months[month.Month()-1], month.Year()),
		"",
		"Заработано: " + money(b.IncomeAmount, "RUB"),
		"Потрачено: " + money(b.ExpenseAmount, "RUB"),
		"Отложено: " + money(b.Saved, "RUB"),
	}
	if b.InvestedInAssets != 0 {
		lines = append(lines, "  — в акции и крипту: "+money(b.InvestedInAssets, "RUB"))
	}
	if b.InvestedInDeposits != 0 {
		lines = append(lines, "  — во вклады: "+money(b.InvestedInDeposits, "RUB"))
	}
	if b.DepositPaidOut != 0 {
		lines = append(lines, "Проценты по вкладам: +"+money(b.DepositPaidOut, "RUB"))
	}
	lines = append(lines, "Осталось: "+money(b.FreeCash, "RUB"))
	if b.Warning != "" {
		lines = append(lines, "", "⚠️ "+b.Warning)
	}
	return strings.Join(lines, "\n")
}

func formatNetWorth(w domain.NetWorth) string {
	lines := []string{
		"💰 Всего денег на сегодня: " + money(w.Total, "RUB"),
		"",
		"Деньги на руках: " + money(w.FreeCash, "RUB"),
	}
	if w.CryptoValue != 0 {
		lines = append(lines, "Крипта: "+money(w.CryptoValue, "RUB"))
	}
	if w.StocksValue != 0 {
		lines = append(lines, "Акции: "+money(w.StocksValue, "RUB"))
	}
	lines = append(lines, "Вклады: "+money(w.DepositsValue, "RUB"))
	if w.Warning != "" {
		lines = append(lines, "", "⚠️ "+w.Warning)
	}
	return strings.Join(lines, "\n")
}

func formatPortfolio(p domain.Portfolio, action menuAction, location *time.Location) string {
	types := []domain.AssetType{domain.CryptoAsset, domain.StockAsset}
	title, empty := "📈 <b>Крипта и акции</b>", "📈 Крипты и акций пока нет. Напишите, например: «у меня 0,01 BTC, купил давно»."
	switch action {
	case actionCrypto:
		types = types[:1]
		title, empty = "💎 <b>Крипта</b>", "💎 Крипты пока нет. Напишите, например: «у меня 0,01 BTC, купил давно»."
	case actionStocks:
		types = types[1:]
		title, empty = "📈 <b>Акции</b>", "📈 Акций пока нет. Напишите, например: «купил 10 акций Сбера по 300 ₽»."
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
		title, first := "Крипта", "Монета"
		if g.assetType == domain.StockAsset {
			title, first = "Акции", "Акция"
		}
		sign := currencySigns[string(g.currency)]
		if sign == "" {
			sign = string(g.currency)
		}
		rows := [][]string{{first, "Кол-во", "Сумма", "Прибыль", "%"}}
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
			rows = append(rows, []string{"Итого", "", tableMoney(value, false), tableMoney(profit, true), tablePercent(profit, cost)})
		}
		if len(groups) == 1 {
			lines[0] = strings.TrimSuffix(lines[0], "</b>") + ", " + html.EscapeString(sign) + "</b>"
			lines = append(lines, table(rows, len(g.positions) > 1))
			continue
		}
		lines = append(lines, "", "<b>"+title+", "+html.EscapeString(sign)+"</b>", table(rows, len(g.positions) > 1))
	}
	lines = append(lines, "")
	if len(groups) > 1 || groups[0].currency != domain.RUB {
		lines = append(lines, "Всего в рублях: <b>"+html.EscapeString(money(totalRUB, "RUB"))+"</b>")
	}
	if oldest != nil {
		lines = append(lines, "Цены на "+oldest.In(location).Format("02.01 15:04"))
	}
	if p.Warning != "" {
		lines = append(lines, "⚠️ "+html.EscapeString(p.Warning))
	}
	return strings.Join(lines, "\n")
}

func tableMoney(m domain.Money, signed bool) string {
	value := int64(m)
	sign := ""
	if value < 0 {
		sign, value = "-", -value
	} else if signed && value > 0 {
		sign = "+"
	}
	if value < 10000 {
		return fmt.Sprintf("%s%d,%02d", sign, value/100, value%100)
	}
	return sign + tableDigits((value+50)/100)
}

func tableDigits(n int64) string {
	if n < 10000 {
		return strconv.FormatInt(n, 10)
	}
	return groupDigits(n)
}

func tablePercent(profit, cost domain.Money) string {
	return strings.TrimSuffix(strings.ReplaceAll(percent(profit, cost), "−", "-"), "%")
}

func shortQuantity(q domain.Quantity) string {
	const scale = 100_000_000
	value := int64(q)
	if value <= 0 {
		return "0"
	}
	if value >= 1000*scale {
		return tableDigits((value + scale/2) / scale)
	}
	decimals := 2
	if value < scale {
		decimals = 3
		for limit := int64(scale / 10); value < limit && decimals < 8; limit /= 10 {
			decimals++
		}
	}
	unit := int64(1)
	for i := decimals; i < 8; i++ {
		unit *= 10
	}
	rounded := (value + unit/2) / unit
	divisor := scale / unit
	fraction := strings.TrimRight(fmt.Sprintf("%0*d", decimals, rounded%divisor), "0")
	if fraction == "" {
		return tableDigits(rounded / divisor)
	}
	return tableDigits(rounded/divisor) + "," + fraction
}

func table(rows [][]string, footer bool, leftColumns ...int) string {
	widths := make([]int, len(rows[0]))
	for _, row := range rows {
		for i, cell := range row {
			widths[i] = max(widths[i], utf8.RuneCountInString(cell))
		}
	}
	width := 2 * (len(widths) - 1)
	for _, w := range widths {
		width += w
	}
	var out strings.Builder
	for i, row := range rows {
		cells := make([]string, len(row))
		for j, cell := range row {
			cells[j] = pad(cell, widths[j], j > 0 && !slices.Contains(leftColumns, j))
		}
		if footer && i == len(rows)-1 {
			out.WriteString(strings.Repeat("-", width) + "\n")
		}
		out.WriteString(strings.TrimRight(strings.Join(cells, "  "), " ") + "\n")
		if i == 0 {
			out.WriteString(strings.Repeat("-", width) + "\n")
		}
	}
	return "<pre>" + html.EscapeString(strings.TrimRight(out.String(), "\n")) + "</pre>"
}

func pad(text string, width int, right bool) string {
	gap := strings.Repeat(" ", max(0, width-utf8.RuneCountInString(text)))
	if right {
		return gap + text
	}
	return text + gap
}

func formatDeposits(deposits []domain.DepositView) string {
	if len(deposits) == 0 {
		return "🏦 Вкладов пока нет. Напишите, например: «открыл вклад в Сбере 300к под 16% на полгода»."
	}
	rows := [][]string{{"Банк", "Сумма", "Ставка", "До"}}
	var total domain.Money
	for _, d := range deposits {
		bank := []rune(d.Bank)
		if len(bank) == 0 {
			bank = []rune("Вклад")
		}
		if len(bank) > 12 {
			bank = append(bank[:11], '…')
		}
		until := "—"
		if d.State.Matured {
			until = "закрыт"
		} else if d.State.MaturityAt != nil {
			until = d.State.MaturityAt.Format("02.01.06")
		}
		rows = append(rows, []string{string(bank), groupDigits(int64(d.State.Balance+d.State.AccruedInterest)/100) + " " + d.Currency, rate(d.RateBP), until})
		if d.ValueRUB != nil {
			total += *d.ValueRUB
		}
	}
	return strings.Join([]string{"🏦 <b>Вклады</b>", table(rows, false), "Всего с процентами: <b>" + html.EscapeString(money(total, "RUB")) + "</b>"}, "\n")
}

var currencySigns = map[string]string{"RUB": "₽", "USD": "$", "EUR": "€", "GEL": "₾"}

func money(m domain.Money, currency string) string {
	symbol := currencySigns[currency]
	if symbol == "" {
		symbol = currency
	}
	return amount(m, "−") + " " + symbol
}

func amount(m domain.Money, minus string) string {
	sign := ""
	value := int64(m)
	if value < 0 {
		sign, value = minus, -value
	}
	return fmt.Sprintf("%s%s,%02d", sign, groupDigits(value/100), value%100)
}

func signedMoney(m domain.Money, currency string) string {
	if m > 0 {
		return "+" + money(m, currency)
	}
	return money(m, currency)
}

func groupDigits(n int64) string {
	digits := strconv.FormatInt(n, 10)
	var out []string
	for len(digits) > 3 {
		out = append([]string{digits[len(digits)-3:]}, out...)
		digits = digits[:len(digits)-3]
	}
	return strings.Join(append([]string{digits}, out...), " ")
}

func quantity(q domain.Quantity) string {
	return strings.Replace(q.String(), ".", ",", 1)
}

func percent(profit, cost domain.Money) string {
	if cost <= 0 {
		return "—"
	}
	tenths := int64(profit) * 1000 / int64(cost)
	sign := ""
	if tenths > 0 {
		sign = "+"
	} else if tenths < 0 {
		sign, tenths = "−", -tenths
	}
	return fmt.Sprintf("%s%d,%d%%", sign, tenths/10, tenths%10)
}

func rate(bp int) string {
	if bp%100 == 0 {
		return fmt.Sprintf("%d%%", bp/100)
	}
	return strings.TrimRight(fmt.Sprintf("%d,%02d", bp/100, bp%100), "0") + "%"
}
