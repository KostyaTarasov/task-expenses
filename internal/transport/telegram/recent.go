package telegram

import (
	"context"
	"fmt"
	"html"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const (
	recentLimit    = 10
	recentMax      = 50
	recentWidth    = 38
	recentMinLabel = 10
)

var textMoveLabels = map[domain.CapitalMoveKind]string{
	domain.MoveStocks:   "📈 покупка",
	domain.MoveCrypto:   "💎 покупка",
	domain.MoveSold:     "💱 продажа",
	domain.MoveDeposit:  "🏦 во вклад",
	domain.MoveInterest: "💹 проценты",
	domain.MoveReturned: "↩️ со вклада",
}

type recentEntry struct {
	date     time.Time
	added    time.Time
	id       int64
	amount   domain.Money
	original string
	what     string
	capital  bool
}

func (h *Handler) recentText(ctx context.Context, userID int64, table bool) (string, error) {
	today := h.service.Today()
	summary, err := h.service.Summary(ctx, domain.SummaryFilter{UserID: &userID, From: &today, To: &today})
	if err != nil {
		return "", err
	}
	expenses, err := h.service.List(ctx, domain.ExpenseFilter{UserID: &userID, Order: "by_date", Limit: recentMax})
	if err != nil {
		return "", err
	}
	incomes, err := h.service.ListIncomes(ctx, domain.IncomeFilter{UserID: &userID, Order: "by_date", Limit: recentMax})
	if err != nil {
		return "", err
	}
	var entries []recentEntry
	for _, e := range expenses.Items {
		what, original := entryParts(e.Comment, string(e.Category))
		entries = append(entries, recentEntry{date: e.SpentAt.Time, added: e.CreatedAt, id: e.ID, amount: -e.Amount, original: original, what: what})
	}
	for _, i := range incomes.Items {
		what, original := entryParts(i.Comment, string(i.Category))
		entries = append(entries, recentEntry{date: i.ReceivedAt.Time, added: i.CreatedAt, id: i.ID, amount: i.Amount, original: original, what: what})
	}
	moves, err := h.capitalMoves(ctx, userID)
	if err != nil {
		return "", err
	}
	for _, m := range moves {
		entries = append(entries, moveEntry(m))
	}
	entries = pickRecent(entries, today)
	more := 0
	if len(entries) > 0 {
		last := entries[len(entries)-1].date
		day := budget.DateOnly(last, today.Location())
		dayExpenses, err := h.service.List(ctx, domain.ExpenseFilter{UserID: &userID, From: &day, To: &day, Limit: 1})
		if err != nil {
			return "", err
		}
		dayIncomes, err := h.service.ListIncomes(ctx, domain.IncomeFilter{UserID: &userID, From: &day, To: &day, Limit: 1})
		if err != nil {
			return "", err
		}
		total := dayExpenses.TotalCount + dayIncomes.TotalCount
		for _, m := range moves {
			if dayKey(m.Date) == dayKey(last) {
				total++
			}
		}
		for _, e := range entries {
			if dayKey(e.date) == dayKey(last) {
				total--
			}
		}
		more = max(0, total)
	}
	return formatRecent(entries, today, summary, more, table), nil
}

func (h *Handler) capitalMoves(ctx context.Context, userID int64) ([]domain.CapitalMove, error) {
	if h.investments == nil {
		return nil, nil
	}
	all, err := h.investments.Budget(ctx, &userID, nil, nil, domain.Summary{})
	return all.Moves, err
}

func moveEntry(m domain.CapitalMove) recentEntry {
	amount := m.Amount
	if m.Kind == domain.MoveStocks || m.Kind == domain.MoveCrypto || m.Kind == domain.MoveDeposit {
		amount = -amount
	}
	return recentEntry{date: m.Date, amount: amount, what: strings.TrimSpace(textMoveLabels[m.Kind] + " " + m.Title), capital: true}
}

func entryParts(comment, category string) (string, string) {
	text, amount, currency := budget.SplitRateNote(strings.TrimSpace(comment))
	if text == "" {
		text = category
	}
	if currency == "" {
		return text, ""
	}
	displayCurrency := currencySigns[currency]
	if displayCurrency == "" {
		displayCurrency = currency
	}
	displayAmount := strings.TrimPrefix(recentMoney(amount), "+")
	if !strings.Contains(displayAmount, ",") {
		displayAmount += ",00"
	}
	return text, displayAmount + " " + displayCurrency
}

func pickRecent(entries []recentEntry, today time.Time) []recentEntry {
	sort.SliceStable(entries, func(i, j int) bool {
		if a, b := dayKey(entries[i].date), dayKey(entries[j].date); a != b {
			return a > b
		}
		if !entries[i].added.Equal(entries[j].added) {
			return entries[i].added.After(entries[j].added)
		}
		return entries[i].id > entries[j].id
	})
	count := recentLimit
	for i, entry := range entries {
		if dayKey(entry.date) >= dayKey(today) {
			count = max(count, i+1)
		}
	}
	return entries[:min(len(entries), count, recentMax)]
}

func formatRecent(entries []recentEntry, today time.Time, summary domain.Summary, more int, withTable bool) string {
	if len(entries) == 0 {
		return textRecentEmpty
	}
	// Итог дня в том же порядке и с теми же значками, что бюджет месяца выше: сначала доходы, потом траты.
	lines := []string{textRecentTitle}
	lines = append(lines, textRecentReceived+rubles(summary.IncomeAmount))
	spent := rubles(summary.ExpenseAmount)
	if summary.ExpenseAmount > 0 {
		spent = "−" + spent
	}
	lines = append(lines, textRecentSpent+spent)
	if !withTable {
		return strings.Join(lines, "\n")
	}
	withCurrency := slices.ContainsFunc(entries, func(e recentEntry) bool { return e.original != "" })
	rows := make([][]string, len(entries))
	for i, entry := range entries {
		rows[i] = []string{recentMoney(entry.amount)}
		if withCurrency {
			rows[i] = append(rows[i], entry.original)
		}
		rows[i] = append(rows[i], entry.what)
	}
	columns := len(rows[0]) - 1
	for column := range columns {
		alignDecimals(rows, column, column > 0)
	}
	widths := make([]int, columns)
	used := 0
	for column := range columns {
		for _, row := range rows {
			widths[column] = max(widths[column], utf8.RuneCountInString(row[column]))
		}
		used += widths[column] + 2
	}
	limit := max(recentMinLabel, recentWidth-used)
	var table []string
	for i, row := range rows {
		if i == 0 || dayKey(entries[i].date) != dayKey(entries[i-1].date) {
			if i > 0 {
				table = append(table, "")
			}
			title, _ := dayName(entries[i].date, today)
			table = append(table, title)
		}
		label := []rune(row[columns])
		if len(label) > limit {
			label = []rune(strings.TrimRight(string(label[:limit-1]), " ") + "…")
		}
		cells := make([]string, 0, len(row))
		for column := range columns {
			cells = append(cells, pad(row[column], widths[column], column == 0))
		}
		line := strings.Join(append(cells, string(label)), "  ")
		if entries[i].amount > 0 && !entries[i].capital {
			line += textRecentIncomeMark
		}
		table = append(table, strings.TrimRight(line, " "))
	}
	if more > 0 {
		table = append(table, "…")
	}
	lines = append(lines, "<pre>"+html.EscapeString(strings.Join(table, "\n"))+"</pre>")
	return strings.Join(lines, "\n")
}

func alignDecimals(rows [][]string, column int, withCurrency bool) {
	if !slices.ContainsFunc(rows, func(row []string) bool { return strings.Contains(row[column], ",") }) {
		return
	}
	if withCurrency {
		integerWidth := 0
		for _, row := range rows {
			cell := row[column]
			if cell == "" {
				continue
			}
			cut := strings.LastIndex(cell, " ")
			number := cell[:cut]
			if comma := strings.IndexByte(number, ','); comma >= 0 {
				number = number[:comma]
			}
			integerWidth = max(integerWidth, utf8.RuneCountInString(number))
		}
		for _, row := range rows {
			cell := row[column]
			if cell == "" {
				continue
			}
			cut := strings.LastIndex(cell, " ")
			number := cell[:cut]
			if comma := strings.IndexByte(number, ','); comma >= 0 {
				number = number[:comma]
			}
			padding := strings.Repeat(" ", integerWidth-utf8.RuneCountInString(number))
			row[column] = padding + cell
		}
		return
	}
	for _, row := range rows {
		cell := row[column]
		if cell == "" || strings.Contains(cell, ",") {
			continue
		}
		row[column] = cell + "   "
	}
}

func dayKey(t time.Time) string {
	return t.Format("2006-01-02")
}

func dayName(date, today time.Time) (string, string) {
	switch dayKey(date) {
	case dayKey(today):
		return textRecentToday, strings.ToLower(textRecentToday)
	case dayKey(today.AddDate(0, 0, -1)):
		return textRecentYesterday, strings.ToLower(textRecentYesterday)
	}
	day := fmt.Sprintf("%d %s", date.Day(), monthsGenitive[date.Month()-1])
	if date.Year() != today.Year() {
		day += fmt.Sprintf(" %d", date.Year())
	}
	return weekdays[date.Weekday()] + ", " + day, day
}

func rubles(m domain.Money) string {
	value := int64(m)
	if value%100 == 0 {
		return groupDigits(value/100) + " ₽"
	}
	return fmt.Sprintf("%s,%02d ₽", groupDigits(value/100), value%100)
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
