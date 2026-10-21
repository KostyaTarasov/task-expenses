package telegram

import (
	"fmt"
	"html"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func formatDebts(list domain.DebtList, today time.Time) string {
	if len(list.Items) == 0 {
		return textDebtsEmpty
	}
	lines := []string{textDebtsTitle}
	for _, group := range []struct {
		direction domain.DebtDirection
		title     string
		total     domain.Money
	}{
		{domain.OwedToMe, textDebtsOwedToMe, list.OwedToMe},
		{domain.IOwe, textDebtsIOwe, list.IOwe},
	} {
		var rows []string
		for _, d := range list.Items {
			if d.Direction == group.direction {
				rows = append(rows, debtLine(d, today))
			}
		}
		if len(rows) == 0 {
			continue
		}
		lines = append(lines, "", "<b>"+group.title+rubles(group.total)+"</b>")
		lines = append(lines, rows...)
	}
	return strings.Join(append(lines, "", textDebtsHint), "\n")
}

func debtLine(d domain.Debt, today time.Time) string {
	line := "• " + html.EscapeString(d.Counterparty) + " — " + rubles(d.Remaining)
	if d.Repaid > 0 {
		line += fmt.Sprintf(textDebtsOf, rubles(d.Amount))
	}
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
	if d.Comment != "" {
		line += " · " + html.EscapeString(d.Comment)
	}
	return line
}
