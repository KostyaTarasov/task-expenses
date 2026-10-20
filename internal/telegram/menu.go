package telegram

import (
	"context"
	"fmt"
	"html"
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
	buttonBudget    = "📊 Бюджет"
	buttonCapital   = "💰 Всего денег"
	buttonPortfolio = "📈 Крипта и акции"
	buttonDeposits  = "🏦 Вклады"
	buttonPanel     = "🔐 Веб-панель"
)

type menuAction string

const (
	actionNone      menuAction = ""
	actionStart     menuAction = "start"
	actionBudget    menuAction = "budget"
	actionCapital   menuAction = "capital"
	actionPortfolio menuAction = "portfolio"
	actionDeposits  menuAction = "deposits"
	actionPanel     menuAction = "panel"
)

var BotCommands = []models.BotCommand{
	{Command: "budget", Description: "Бюджет за текущий месяц"},
	{Command: "capital", Description: "Сколько всего денег на сегодня"},
	{Command: "portfolio", Description: "Крипта и акции по текущим ценам"},
	{Command: "deposits", Description: "Вклады и начисленные проценты"},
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
			{{Text: buttonBudget}, {Text: buttonCapital}},
			{{Text: buttonPortfolio}, {Text: buttonDeposits}},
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
	case buttonCapital, "💰 Капитал":
		return actionCapital
	case buttonPortfolio, "📈 Портфель":
		return actionPortfolio
	case buttonDeposits:
		return actionDeposits
	case buttonPanel:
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
📊 Бюджет — доходы и расходы за месяц
💰 Всего денег — всё, что есть, по текущим курсам
📈 Крипта и акции — стоимость и прибыль
🏦 Вклады — суммы, ставки и сроки
🔐 Веб-панель — таблицы и правка записей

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
	if action == actionPortfolio || action == actionDeposits || action == actionStart {
		mode = models.ParseModeHTML
	}
	h.sendMenuMessage(ctx, b, chatID, text, mode)
}

func (h *Handler) menuText(ctx context.Context, userID int64, action menuAction) (string, error) {
	if action == actionStart {
		return greeting, nil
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
	case actionPortfolio:
		portfolio, err := h.investments.Portfolio(ctx, &userID)
		if err != nil {
			return "", err
		}
		return formatPortfolio(portfolio, h.service.Today().Location()), nil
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
		"Акции и крипта: " + money(w.AssetsValue, "RUB"),
		"Вклады: " + money(w.DepositsValue, "RUB"),
	}
	if w.Warning != "" {
		lines = append(lines, "", "⚠️ "+w.Warning)
	}
	return strings.Join(lines, "\n")
}

func formatPortfolio(p domain.Portfolio, location *time.Location) string {
	if len(p.Positions) == 0 {
		return "📈 Крипты и акций пока нет. Напишите, например: «у меня 0,01 BTC, купил давно»."
	}
	rows := [][]string{{"Актив", "Стоимость", "Прибыль"}}
	var oldest *time.Time
	for _, position := range p.Positions {
		value, change := "—", "—"
		if position.Value != nil {
			value = amount(*position.Value, "-") + " " + string(position.CostCurrency)
		}
		if position.Profit != nil {
			change = strings.ReplaceAll(percent(*position.Profit, position.Cost), "−", "-")
		}
		rows = append(rows, []string{position.Ticker, value, change})
		if position.PriceUpdatedAt != nil && (oldest == nil || position.PriceUpdatedAt.Before(*oldest)) {
			oldest = position.PriceUpdatedAt
		}
	}
	lines := []string{
		"📈 <b>Крипта и акции</b>",
		table(rows),
		"Итого: <b>" + html.EscapeString(money(p.TotalValueRUB, "RUB")) + "</b>",
	}
	if oldest != nil {
		lines = append(lines, "Цены на "+oldest.In(location).Format("02.01 15:04"))
	}
	if p.Warning != "" {
		lines = append(lines, "⚠️ "+html.EscapeString(p.Warning))
	}
	return strings.Join(lines, "\n")
}

func table(rows [][]string) string {
	widths := make([]int, len(rows[0]))
	for _, row := range rows {
		for i, cell := range row {
			widths[i] = max(widths[i], utf8.RuneCountInString(cell))
		}
	}
	var out strings.Builder
	for i, row := range rows {
		cells := make([]string, len(row))
		for j, cell := range row {
			cells[j] = pad(cell, widths[j], j > 0)
		}
		out.WriteString(strings.Join(cells, "  ") + "\n")
		if i == 0 {
			total := 2 * (len(widths) - 1)
			for _, width := range widths {
				total += width
			}
			out.WriteString(strings.Repeat("-", total) + "\n")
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
	return strings.Join([]string{"🏦 <b>Вклады</b>", table(rows), "Всего с процентами: <b>" + html.EscapeString(money(total, "RUB")) + "</b>"}, "\n")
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
