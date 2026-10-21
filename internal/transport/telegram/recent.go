package telegram

import (
	"context"
	"fmt"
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
		entries = append(entries, recentEntry{date: e.SpentAt.Time, added: e.CreatedAt, id: e.ID, amount: -e.Amount, original: original, what: what})
	}
	for _, i := range incomes.Items {
		what, original := entryParts(i.Comment, string(i.Category))
		entries = append(entries, recentEntry{date: i.ReceivedAt.Time, added: i.CreatedAt, id: i.ID, amount: i.Amount, original: original, what: what})
	}
	return formatRecent(entries), nil
}

func entryParts(comment, category string) (string, string) {
	text, amount, currency := budget.SplitRateNote(strings.TrimSpace(comment))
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
		return textRecentEmpty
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
	header := []string{textRecentDate, textRecentAmount, textRecentWhat}
	if withCurrency {
		header = []string{textRecentDate, textRecentAmount, textRecentOriginal, textRecentWhat}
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
		fmt.Sprintf(textRecentTitle, recentLimit),
		table(rows, false, len(header)-1),
		textRecentHint,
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
