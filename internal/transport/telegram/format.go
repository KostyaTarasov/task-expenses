package telegram

import (
	"fmt"
	"html"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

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
	return tableWithSeparator(rows, footer, "  ", leftColumns...)
}

func tableWithSeparator(rows [][]string, footer bool, separator string, leftColumns ...int) string {
	widths := make([]int, len(rows[0]))
	for _, row := range rows {
		for i, cell := range row {
			widths[i] = max(widths[i], utf8.RuneCountInString(cell))
		}
	}
	width := utf8.RuneCountInString(separator) * (len(widths) - 1)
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
		out.WriteString(strings.TrimRight(strings.Join(cells, separator), " ") + "\n")
		if i == 0 {
			out.WriteString(strings.Repeat("-", width) + "\n")
		}
	}
	return "<pre>" + html.EscapeString(strings.TrimRight(out.String(), "\n")) + "</pre>"
}

// centerColumns ставит заголовки колонок, кроме первой, по центру над значениями, а сами значения
// прижимает вправо друг к другу и тоже центрует блоком под заголовком.
func centerColumns(rows [][]string) {
	for j := 1; j < len(rows[0]); j++ {
		values := 0
		for _, row := range rows[1:] {
			values = max(values, utf8.RuneCountInString(row[j]))
		}
		width := max(values, utf8.RuneCountInString(rows[0][j]))
		rows[0][j] = center(rows[0][j], width, true)
		for _, row := range rows[1:] {
			row[j] = center(pad(row[j], values, true), width, false)
		}
	}
}

// center при нечётном зазоре оставляет лишний пробел справа, а с leftExtra — слева: заголовок над
// прижатыми вправо значениями так ближе к их середине.
func center(text string, width int, leftExtra bool) string {
	gap := max(0, width-utf8.RuneCountInString(text))
	left := gap / 2
	if leftExtra {
		left = gap - gap/2
	}
	return strings.Repeat(" ", left) + text + strings.Repeat(" ", gap-left)
}

func pad(text string, width int, right bool) string {
	gap := strings.Repeat(" ", max(0, width-utf8.RuneCountInString(text)))
	if right {
		return gap + text
	}
	return text + gap
}
