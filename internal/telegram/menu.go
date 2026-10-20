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
	buttonCapital   = "💰 Капитал"
	buttonPortfolio = "📈 Портфель"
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
	{Command: "capital", Description: "Капитал на сегодня"},
	{Command: "portfolio", Description: "Крипта и акции по текущим ценам"},
	{Command: "deposits", Description: "Вклады и начисленные проценты"},
	{Command: "panel", Description: "Открыть веб-панель"},
	{Command: "start", Description: "Показать кнопки и подсказку"},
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
	case buttonCapital:
		return actionCapital
	case buttonPortfolio:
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

const greeting = "Я веду семейный бюджет. Пишите обычным текстом: «кофе 350», «зарплата 150к», «купил 0,01 BTC», «открыл вклад 300к под 16% на полгода».\n\nКнопки внизу — быстрый доступ к бюджету, капиталу, портфелю и вкладам."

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
	if action == actionPortfolio {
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
	lines = append(lines, "Осталось деньгами: "+money(b.FreeCash, "RUB"))
	if b.Warning != "" {
		lines = append(lines, "", "⚠️ "+b.Warning)
	}
	return strings.Join(lines, "\n")
}

func formatNetWorth(w domain.NetWorth) string {
	lines := []string{
		"💰 Капитал на сегодня: " + money(w.Total, "RUB"),
		"",
		"Деньги на руках: " + money(w.FreeCash, "RUB"),
		"Акции и крипта: " + money(w.AssetsValue, "RUB"),
		"Вклады с процентами: " + money(w.DepositsValue, "RUB"),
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
	rows := [][3]string{{"Актив", "Стоимость", "Прибыль"}}
	var oldest *time.Time
	for _, position := range p.Positions {
		value, change := "—", "—"
		if position.Value != nil {
			value = amount(*position.Value, "-") + " " + string(position.CostCurrency)
		}
		if position.Profit != nil {
			change = strings.ReplaceAll(percent(*position.Profit, position.Cost), "−", "-")
		}
		rows = append(rows, [3]string{position.Ticker, value, change})
		if position.PriceUpdatedAt != nil && (oldest == nil || position.PriceUpdatedAt.Before(*oldest)) {
			oldest = position.PriceUpdatedAt
		}
	}
	widths := [3]int{}
	for _, row := range rows {
		for i, cell := range row {
			widths[i] = max(widths[i], utf8.RuneCountInString(cell))
		}
	}
	var table strings.Builder
	for i, row := range rows {
		table.WriteString(pad(row[0], widths[0], false) + "  " + pad(row[1], widths[1], true) + "  " + pad(row[2], widths[2], true) + "\n")
		if i == 0 {
			table.WriteString(strings.Repeat("-", widths[0]+widths[1]+widths[2]+4) + "\n")
		}
	}
	lines := []string{
		"📈 <b>Портфель</b>",
		"<pre>" + html.EscapeString(strings.TrimRight(table.String(), "\n")) + "</pre>",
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
	lines := []string{"🏦 Вклады"}
	var total domain.Money
	for _, d := range deposits {
		bank := d.Bank
		if bank == "" {
			bank = "Вклад"
		}
		head := bank + " — " + money(d.State.Balance, d.Currency)
		if d.Currency != "RUB" && d.ValueRUB != nil {
			head += " (≈ " + money(*d.ValueRUB, "RUB") + ")"
		}
		details := []string{rate(d.RateBP)}
		if d.State.MaturityAt != nil {
			details = append(details, "до "+d.State.MaturityAt.Format("02.01.2006"))
		} else {
			details = append(details, "без срока")
		}
		if d.State.AccruedInterest != 0 {
			details = append(details, "начислено "+money(d.State.AccruedInterest, d.Currency))
		}
		if d.State.Matured {
			details = append(details, "срок закончился")
		}
		lines = append(lines, "", head, "  "+strings.Join(details, ", "))
		if d.ValueRUB != nil {
			total += *d.ValueRUB
		}
	}
	lines = append(lines, "", "Всего с процентами: "+money(total, "RUB"))
	return strings.Join(lines, "\n")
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
