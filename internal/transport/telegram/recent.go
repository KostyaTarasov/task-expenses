package telegram

import (
	"context"
	"fmt"
	"html"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const (
	recentLimit       = 10
	budgetRecentLimit = 15
	recentMax         = 50
	recentWidth       = 31
	recentMinLabel    = 12
	recentMaxLines    = 3
)

var textMoveLabels = map[domain.CapitalMoveKind]string{
	domain.MoveStocks:   "📈 покупка",
	domain.MoveCrypto:   "💎 покупка",
	domain.MoveSold:     "💱 продажа",
	domain.MoveDeposit:  "🏦 во вклад",
	domain.MoveInterest: "💹 проценты",
	domain.MoveReturned: "↩️ со вклада",
	domain.MoveProfit:   "💰 прибыль",
	domain.MoveLoss:     "📉 убыток",
}

var textMoveLabelsEN = map[domain.CapitalMoveKind]string{
	domain.MoveStocks:   "📈 buy",
	domain.MoveCrypto:   "💎 buy",
	domain.MoveSold:     "💱 sale",
	domain.MoveDeposit:  "🏦 deposit",
	domain.MoveInterest: "💹 interest",
	domain.MoveReturned: "↩️ returned",
	domain.MoveProfit:   "💰 profit",
	domain.MoveLoss:     "📉 loss",
}

type recentEntry struct {
	date          time.Time
	added         time.Time
	id            int64
	amount        domain.Money
	original      string
	originalFirst bool
	what          string
	capital       bool
	plain         bool
}

func (h *Handler) recentText(ctx context.Context, userID int64, table bool) (string, error) {
	lang := h.language(ctx, userID)
	entries, summary, today, more, _, err := h.loadRecent(ctx, userID, recentLimit, true, lang)
	if err != nil {
		return "", err
	}
	return formatRecent(entries, today, summary, more, table, lang), nil
}

func (h *Handler) recentQuote(ctx context.Context, userID int64, limit int) (string, int, error) {
	lang := h.language(ctx, userID)
	entries, _, today, more, totalEntries, err := h.loadRecent(ctx, userID, limit, false, lang)
	if err != nil {
		return "", 0, err
	}
	return formatRecentQuote(entries, today, more, lang), totalEntries, nil
}

func (h *Handler) loadRecent(ctx context.Context, userID int64, limit int, keepWholeToday bool, lang string) ([]recentEntry, domain.Summary, time.Time, int, int, error) {
	today := h.service.Today()
	summary, err := h.service.Summary(ctx, domain.SummaryFilter{UserID: &userID, From: &today, To: &today})
	if err != nil {
		return nil, domain.Summary{}, time.Time{}, 0, 0, err
	}
	expenses, err := h.service.List(ctx, domain.ExpenseFilter{UserID: &userID, Order: "by_date", Limit: recentMax})
	if err != nil {
		return nil, domain.Summary{}, time.Time{}, 0, 0, err
	}
	incomes, err := h.service.ListIncomes(ctx, domain.IncomeFilter{UserID: &userID, Order: "by_date", Limit: recentMax})
	if err != nil {
		return nil, domain.Summary{}, time.Time{}, 0, 0, err
	}
	setting, err := h.service.InputCurrency(ctx, userID)
	if err != nil {
		h.logger.Warn("не удалось прочитать валюту для истории", "error", err, "user_id", userID)
	}
	var entries []recentEntry
	for _, e := range expenses.Items {
		what, original, currency := recentOperationParts(e.Comment, string(e.Category), e.Source)
		if label, ok := transferLabel(e.Comment, false, lang); ok && e.Category == domain.TransferFees {
			what = label
		}
		entries = append(entries, recentEntry{date: e.SpentAt.Time, added: e.CreatedAt, id: e.ID, amount: -e.Amount, original: original, originalFirst: original != "" && currency == setting.Code, what: what})
	}
	for _, i := range incomes.Items {
		what, original, currency := recentOperationParts(i.Comment, string(i.Category), i.Source)
		if label, ok := transferLabel(i.Comment, true, lang); ok {
			what = label
		}
		entries = append(entries, recentEntry{date: i.ReceivedAt.Time, added: i.CreatedAt, id: i.ID, amount: i.Amount, original: original, originalFirst: original != "" && currency == setting.Code, what: what})
	}
	moves, err := h.capitalMoves(ctx, userID)
	if err != nil {
		return nil, domain.Summary{}, time.Time{}, 0, 0, err
	}
	for _, m := range moves {
		entry := moveEntry(m, lang)
		entry.originalFirst = entry.original != "" && string(m.OriginalCurrency) == setting.Code
		entries = append(entries, entry)
	}
	sortRecentEntries(entries)
	totalEntries := len(entries)
	if keepWholeToday {
		entries = pickRecent(entries, today)
	} else {
		entries = entries[:min(len(entries), limit, recentMax)]
	}
	more := 0
	if len(entries) > 0 {
		last := entries[len(entries)-1].date
		day := budget.DateOnly(last, today.Location())
		dayExpenses, err := h.service.List(ctx, domain.ExpenseFilter{UserID: &userID, From: &day, To: &day, Limit: 1})
		if err != nil {
			return nil, domain.Summary{}, time.Time{}, 0, 0, err
		}
		dayIncomes, err := h.service.ListIncomes(ctx, domain.IncomeFilter{UserID: &userID, From: &day, To: &day, Limit: 1})
		if err != nil {
			return nil, domain.Summary{}, time.Time{}, 0, 0, err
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
		if !keepWholeToday && totalEntries > len(entries) {
			more = max(more, totalEntries-len(entries))
		}
	}
	return entries, summary, today, more, totalEntries, nil
}

func (h *Handler) capitalMoves(ctx context.Context, userID int64) ([]domain.CapitalMove, error) {
	if h.investments == nil {
		return nil, nil
	}
	all, err := h.investments.Budget(ctx, &userID, nil, nil, domain.Summary{})
	return all.Moves, err
}

func moveEntry(m domain.CapitalMove, lang string) recentEntry {
	labels := textMoveLabels
	if lang == domain.LanguageEnglish {
		labels = textMoveLabelsEN
	}
	amount := m.Amount
	if m.Kind == domain.MoveStocks || m.Kind == domain.MoveCrypto || m.Kind == domain.MoveDeposit || m.Kind == domain.MoveLoss {
		amount = -amount
	}
	original := ""
	if m.OriginalCurrency != "" && m.OriginalCurrency != domain.RUB && m.OriginalAmount > 0 {
		original = formatOriginalCurrency(m.OriginalAmount, string(m.OriginalCurrency))
	}
	return recentEntry{
		date:     m.Date,
		amount:   amount,
		original: original,
		what:     strings.TrimSpace(labels[m.Kind] + " " + strings.ReplaceAll(m.Title, " ", "\u00a0")),
		capital:  true,
		plain:    m.Kind != domain.MoveInterest && m.Kind != domain.MoveProfit && m.Kind != domain.MoveLoss,
	}
}

func entryParts(comment, category string) (string, string) {
	text, original, _ := recentOperationParts(comment, category, nil)
	return text, original
}

func recentOperationParts(comment, category string, source *domain.OperationSource) (string, string, string) {
	text, amount, currency := budget.SplitRateNote(strings.TrimSpace(comment))
	if source != nil {
		amount, currency = source.Amount, source.Currency
	}
	if text == "" {
		text = category
	}
	if currency == "RUB" {
		currency = ""
	}
	return text, formatOriginalCurrency(amount, currency), currency
}

func formatOriginalCurrency(amount domain.Money, currency string) string {
	if currency == "" {
		return ""
	}
	displayCurrency := currencySigns[currency]
	if displayCurrency == "" {
		displayCurrency = " " + currency
	}
	return strings.TrimPrefix(recentMoney(amount), "+") + displayCurrency
}

func sortRecentEntries(entries []recentEntry) {
	sort.SliceStable(entries, func(i, j int) bool {
		if a, b := dayKey(entries[i].date), dayKey(entries[j].date); a != b {
			return a > b
		}
		if !entries[i].added.Equal(entries[j].added) {
			return entries[i].added.After(entries[j].added)
		}
		return entries[i].id > entries[j].id
	})
}

func pickRecent(entries []recentEntry, today time.Time) []recentEntry {
	sortRecentEntries(entries)
	count := recentLimit
	for i, entry := range entries {
		if dayKey(entry.date) >= dayKey(today) {
			count = max(count, i+1)
		}
	}
	return entries[:min(len(entries), count, recentMax)]
}

func formatRecent(entries []recentEntry, today time.Time, summary domain.Summary, more int, withTable bool, lang string) string {
	if len(entries) == 0 {
		return langText(textRecentEmpty, textRecentEmptyEN, lang)
	}
	lines := []string{langText(textRecentTitle, textRecentTitleEN, lang)}
	lines = append(lines, langText(textRecentReceived, textRecentReceivedEN, lang)+rubles(summary.IncomeAmount))
	spent := rubles(summary.ExpenseAmount)
	if summary.ExpenseAmount > 0 {
		spent = "−" + spent
	}
	lines = append(lines, langText(textRecentSpent, textRecentSpentEN, lang)+spent)
	if !withTable {
		return strings.Join(lines, "\n")
	}
	amounts, equivalents := make([]string, len(entries)), make([]string, len(entries))
	amountWidth, currency := 0, 0
	for i, entry := range entries {
		amounts[i], equivalents[i] = entry.amountColumns("")
		amountWidth = max(amountWidth, utf8.RuneCountInString(amounts[i]))
		currency = max(currency, utf8.RuneCountInString(equivalents[i]))
	}
	gap := "  "
	if currency > 0 && recentWidth-amountWidth-currency-2*len(gap) < recentMinLabel {
		gap = " "
	}
	below := currency > 0 && recentWidth-amountWidth-currency-2*len(gap) < recentMinLabel
	width := amountWidth
	switch {
	case below:
		gap = "  "
		amountWidth = max(amountWidth, currency)
		width = amountWidth
	case currency > 0:
		width += len(gap) + currency
	}
	room := max(recentMinLabel, recentWidth-width-len(gap))
	var table []string
	for i, entry := range entries {
		if i == 0 || dayKey(entry.date) != dayKey(entries[i-1].date) {
			if i > 0 {
				table = append(table, "")
			}
			title := dayName(entry.date, today, lang)
			table = append(table, title)
		}
		mark := ""
		if entry.amount > 0 && !entry.capital {
			mark = langText(textRecentIncomeMark, textRecentIncomeMarkEN, lang)
		}
		lines := wrapCells(entry.what, room)
		if last := lines[len(lines)-1]; cells(last)+cells(mark) > room {
			lines = append(lines[:len(lines)-1], wrapCells(last, room-cells(mark))...)
		}
		lines[len(lines)-1] += mark
		if below && equivalents[i] != "" && len(lines) == 1 {
			lines = append(lines, "")
		}
		for j, line := range lines {
			head := ""
			switch {
			case j == 0 && currency > 0 && !below:
				head = pad(amounts[i], amountWidth, true) + gap + pad(equivalents[i], currency, true)
			case j == 0:
				head = amounts[i]
			case j == 1 && below:
				head = equivalents[i]
			}
			table = append(table, strings.TrimRight(pad(head, width, true)+gap+strings.ReplaceAll(line, "\u00a0", " "), " "))
		}
	}
	if more > 0 {
		table = append(table, "…")
	}
	lines = append(lines, "<pre>"+html.EscapeString(strings.Join(table, "\n"))+"</pre>")
	return strings.Join(lines, "\n")
}

func formatRecentQuote(entries []recentEntry, today time.Time, more int, lang string) string {
	if len(entries) == 0 {
		return ""
	}
	var lines []string
	for i, entry := range entries {
		if i == 0 || dayKey(entry.date) != dayKey(entries[i-1].date) {
			if i > 0 {
				lines = append(lines, "")
			}
			title := dayName(entry.date, today, lang)
			lines = append(lines, "<b>"+html.EscapeString(title)+"</b>")
		}
		amount, equivalent := entry.amountColumns(" ₽")
		amount = html.EscapeString(strings.Replace(amount, "-", "−", 1))
		if equivalent != "" {
			amount += " (" + html.EscapeString(equivalent) + ")"
		}
		mark := ""
		if entry.amount > 0 && !entry.capital {
			mark = langText(textRecentIncomeMark, textRecentIncomeMarkEN, lang)
		}
		lines = append(lines, amount+" · "+html.EscapeString(strings.ReplaceAll(entry.what, "\u00a0", " "))+mark)
	}
	if more > 0 {
		lines = append(lines, "…")
	}
	return strings.Join(lines, "\n")
}

func (entry recentEntry) amountColumns(rubleSuffix string) (string, string) {
	rubles := recentMoney(entry.amount)
	sign := rubles[:1]
	if entry.plain {
		sign, rubles = "", rubles[1:]
	}
	if entry.originalFirst {
		return sign + entry.original, rubles[len(sign):] + " ₽"
	}
	return rubles + rubleSuffix, entry.original
}

func cells(text string) int {
	n := 0
	for _, r := range text {
		switch {
		case r == 0xFE0F:
			n++
		case r >= 0x1F000:
			n += 2
		default:
			n++
		}
	}
	return n
}

func wrapCells(text string, room int) []string {
	room = max(room, 1)
	var lines []string
	line := ""
	for _, word := range strings.FieldsFunc(text, func(r rune) bool { return r == ' ' }) {
		for cells(word) > room {
			if line != "" {
				lines, line = append(lines, line), ""
			}
			runes := []rune(word)
			cut := len(runes)
			for cut > 1 && cells(string(runes[:cut])) > room {
				cut--
			}
			lines, word = append(lines, string(runes[:cut])), string(runes[cut:])
		}
		switch {
		case line == "":
			line = word
		case cells(line)+1+cells(word) <= room:
			line += " " + word
		default:
			lines, line = append(lines, line), word
		}
	}
	lines = append(lines, line)
	if len(lines) <= recentMaxLines {
		return lines
	}
	last := []rune(lines[recentMaxLines-1])
	for len(last) > 0 && cells(string(last))+1 > room {
		last = last[:len(last)-1]
	}
	return append(lines[:recentMaxLines-1], strings.TrimRight(string(last), " ")+"…")
}

func transferLabel(comment string, income bool, lang string) (string, bool) {
	kind, rest, ok := strings.Cut(comment, " ")
	if !ok || !strings.Contains(rest, " → ") || !strings.Contains(rest, ": ") {
		return "", false
	}
	switch {
	case kind == "Обмен" && income:
		return langText(textRecentExchangeGain, textRecentExchangeGainEN, lang), true
	case kind == "Обмен":
		return langText(textRecentExchangeFee, textRecentExchangeFeeEN, lang), true
	case kind == "Перевод" && !income:
		return langText(textRecentTransferFee, textRecentTransferFeeEN, lang), true
	}
	return "", false
}

func dayKey(t time.Time) string {
	return t.Format("2006-01-02")
}

func dayName(date, today time.Time, lang string) string {
	switch dayKey(date) {
	case dayKey(today):
		return langText(textRecentToday, textRecentTodayEN, lang)
	case dayKey(today.AddDate(0, 0, -1)):
		return langText(textRecentYesterday, textRecentYesterdayEN, lang)
	}
	day, names := fmt.Sprintf("%d %s", date.Day(), monthsGenitive[date.Month()-1]), weekdays
	if lang == domain.LanguageEnglish {
		day, names = fmt.Sprintf("%s %d", monthsGenitiveEN[date.Month()-1], date.Day()), weekdaysEN
	}
	if date.Year() != today.Year() {
		day += fmt.Sprintf(" %d", date.Year())
	}
	return names[date.Weekday()] + ", " + day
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
	return fmt.Sprintf("%s%s,%02d", sign, tableDigits(value/100), value%100)
}
