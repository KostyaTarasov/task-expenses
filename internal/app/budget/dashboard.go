package budget

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const (
	maxQuickExpenses   = 6
	quickHistoryWindow = 100
)

var quickCurrencySigns = map[string]string{"RUB": "₽", "USD": "$", "EUR": "€", "GEL": "₾"}

func (s *Service) DailyDashboard(ctx context.Context, userID int64, creditMonthly domain.Money) (domain.DailyDashboard, error) {
	if userID <= 0 {
		return domain.DailyDashboard{}, fmt.Errorf("%w: требуется user_id", domain.ErrValidation)
	}
	today := s.today()
	from := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, s.location)
	to := from.AddDate(0, 1, -1)
	daysLeft := max(1, to.Day()-today.Day()+1)

	monthSummary, err := s.repo.Summary(ctx, domain.SummaryFilter{UserID: &userID, From: &from, To: &to})
	if err != nil {
		return domain.DailyDashboard{}, err
	}
	todaySummary, err := s.repo.Summary(ctx, domain.SummaryFilter{UserID: &userID, From: &today, To: &today})
	if err != nil {
		return domain.DailyDashboard{}, err
	}
	statuses, err := s.CategoryLimitStatuses(ctx, userID)
	if err != nil {
		return domain.DailyDashboard{}, err
	}
	var limitsTotal domain.Money
	limits := make([]domain.DashboardLimit, 0, len(statuses.Items))
	for _, item := range statuses.Items {
		if item.Limit <= 0 {
			continue
		}
		limitsTotal += item.Limit
		pct := int(int64(item.Spent) * 100 / int64(item.Limit))
		limits = append(limits, domain.DashboardLimit{
			Category: item.Category,
			Spent:    item.Spent,
			Limit:    item.Limit,
			Percent:  pct,
		})
	}
	slices.SortStableFunc(limits, func(a, b domain.DashboardLimit) int {
		if c := cmp.Compare(b.Percent, a.Percent); c != 0 {
			return c
		}
		if c := cmp.Compare(b.Spent, a.Spent); c != 0 {
			return c
		}
		return cmp.Compare(string(a.Category), string(b.Category))
	})

	var monthBase domain.Money
	if limitsTotal > 0 {
		monthBase = limitsTotal
	} else if monthSummary.IncomeAmount > creditMonthly {
		monthBase = monthSummary.IncomeAmount - creditMonthly
	}

	result := domain.DailyDashboard{
		MonthBase:  monthBase,
		MonthSpent: monthSummary.ExpenseAmount,
		TodaySpent: todaySummary.ExpenseAmount,
		DaysLeft:   daysLeft,
		Limits:     limits,
	}
	if monthBase > 0 {
		result.HasBudgetBase = true
		result.MonthPercent = int(int64(monthSummary.ExpenseAmount) * 100 / int64(monthBase))
		if remaining := monthBase - monthSummary.ExpenseAmount; remaining > 0 {
			result.CanSpendToday = domain.Money(int64(remaining) / int64(daysLeft))
		}
	}

	streak, err := s.streakDays(ctx, userID, today)
	if err != nil {
		return domain.DailyDashboard{}, err
	}
	result.StreakDays = streak

	quick, err := s.QuickExpenses(ctx, userID)
	if err != nil {
		return domain.DailyDashboard{}, err
	}
	result.QuickExpenses = quick
	return result, nil
}

func (s *Service) streakDays(ctx context.Context, userID int64, today time.Time) (int, error) {
	since := today.AddDate(-1, 0, 0)
	filter := domain.SummaryFilter{UserID: &userID, From: &since, To: &today}
	expenses, err := s.repo.OperationTotals(ctx, filter, false)
	if err != nil {
		return 0, err
	}
	incomes, err := s.repo.OperationTotals(ctx, filter, true)
	if err != nil {
		return 0, err
	}
	active := make(map[string]bool, len(expenses)+len(incomes))
	for _, row := range expenses {
		active[DateOnly(row.Date, s.location).Format("2006-01-02")] = true
	}
	for _, row := range incomes {
		active[DateOnly(row.Date, s.location).Format("2006-01-02")] = true
	}
	cursor := today
	if !active[cursor.Format("2006-01-02")] {
		cursor = today.AddDate(0, 0, -1)
	}
	streak := 0
	for active[cursor.Format("2006-01-02")] {
		streak++
		cursor = cursor.AddDate(0, 0, -1)
	}
	return streak, nil
}

type quickCandidate struct {
	item   domain.QuickExpense
	key    string
	count  int
	latest time.Time
	lastID int64
}

func (s *Service) QuickExpenses(ctx context.Context, userID int64) ([]domain.QuickExpense, error) {
	if userID <= 0 {
		return nil, fmt.Errorf("%w: требуется user_id", domain.ErrValidation)
	}
	list, err := s.repo.ListExpenses(ctx, domain.ExpenseFilter{UserID: &userID, Order: "by_date", Limit: quickHistoryWindow})
	if err != nil {
		return nil, err
	}
	type candidateKey struct {
		title    string
		category domain.Category
		amount   domain.Money
		currency string
	}
	byExact := make(map[candidateKey]*quickCandidate)
	for _, e := range list.Items {
		if e.UserID != userID || e.Category == domain.TransferFees || e.Category == domain.AssetLoss || !e.Category.Valid() {
			continue
		}
		clean, noteAmount, noteCurrency := SplitRateNote(strings.TrimSpace(e.Comment))
		amount, currency := e.Amount, "RUB"
		if e.Source != nil && e.Source.Currency != "" && e.Source.Amount.Valid() {
			amount, currency = e.Source.Amount, e.Source.Currency
		} else if noteCurrency != "" && noteAmount.Valid() {
			amount, currency = noteAmount, noteCurrency
		}
		if !amount.Valid() {
			continue
		}
		title := strings.ToLower(clean)
		exact := candidateKey{title: title, category: e.Category, amount: amount, currency: currency}
		entry, ok := byExact[exact]
		if !ok {
			name := clean
			if name == "" {
				name = string(e.Category)
			}
			entry = &quickCandidate{
				item: domain.QuickExpense{
					Label:    formatQuickLabel(name, amount, currency),
					Category: e.Category,
					Comment:  clean,
					Amount:   amount,
					Currency: currency,
				},
				key:    title + "|" + string(e.Category),
				latest: e.SpentAt.Time,
				lastID: e.ID,
			}
			byExact[exact] = entry
		}
		entry.count++
		if e.SpentAt.Time.After(entry.latest) || (e.SpentAt.Time.Equal(entry.latest) && e.ID > entry.lastID) {
			entry.latest = e.SpentAt.Time
			entry.lastID = e.ID
		}
	}

	byTitle := make(map[string]*quickCandidate, len(byExact))
	titleCount := make(map[string]int, len(byExact))
	titleLatest := make(map[string]time.Time, len(byExact))
	titleLastID := make(map[string]int64, len(byExact))
	for _, c := range byExact {
		titleCount[c.key] += c.count
		if prevLatest, ok := titleLatest[c.key]; !ok || c.latest.After(prevLatest) || (c.latest.Equal(prevLatest) && c.lastID > titleLastID[c.key]) {
			titleLatest[c.key] = c.latest
			titleLastID[c.key] = c.lastID
		}
		if prev, ok := byTitle[c.key]; !ok || compareQuickCandidate(c, prev) < 0 {
			byTitle[c.key] = c
		}
	}
	deduped := make([]*quickCandidate, 0, len(byTitle))
	for _, c := range byTitle {
		c.count = titleCount[c.key]
		c.latest = titleLatest[c.key]
		c.lastID = titleLastID[c.key]
		deduped = append(deduped, c)
	}
	slices.SortFunc(deduped, compareQuickCandidate)
	if len(deduped) > maxQuickExpenses {
		deduped = deduped[:maxQuickExpenses]
	}
	out := make([]domain.QuickExpense, len(deduped))
	for i, c := range deduped {
		out[i] = c.item
	}
	return out, nil
}

func compareQuickCandidate(a, b *quickCandidate) int {
	if c := cmp.Compare(b.count, a.count); c != 0 {
		return c
	}
	if !a.latest.Equal(b.latest) {
		if a.latest.After(b.latest) {
			return -1
		}
		return 1
	}
	return cmp.Compare(b.lastID, a.lastID)
}

func QuickExpenseKey(expense domain.QuickExpense) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%q:%q:%d:%q", expense.Category, expense.Comment, int64(expense.Amount), expense.Currency))
	return hex.EncodeToString(sum[:16])
}

func (s *Service) QuickSpend(ctx context.Context, userID int64, key string) (domain.Expense, domain.QuickExpense, error) {
	return s.quickSpend(ctx, userID, key, false)
}

func (s *Service) RepeatQuickSpend(ctx context.Context, userID int64, key string) (domain.Expense, domain.QuickExpense, error) {
	return s.quickSpend(ctx, userID, key, true)
}

func (s *Service) quickSpend(ctx context.Context, userID int64, key string, allowDuplicate bool) (domain.Expense, domain.QuickExpense, error) {
	if userID <= 0 || key == "" {
		return domain.Expense{}, domain.QuickExpense{}, fmt.Errorf("%w: некорректная быстрая трата", domain.ErrValidation)
	}
	items, err := s.QuickExpenses(ctx, userID)
	if err != nil {
		return domain.Expense{}, domain.QuickExpense{}, fmt.Errorf("загрузить быстрые траты: %w", err)
	}
	index := slices.IndexFunc(items, func(item domain.QuickExpense) bool {
		return QuickExpenseKey(item) == key
	})
	if index < 0 {
		return domain.Expense{}, domain.QuickExpense{}, fmt.Errorf("быстрая трата больше недоступна: %w", domain.ErrNotFound)
	}
	chosen := items[index]
	created, err := s.Create(ctx, domain.CreateExpense{
		UserID:         userID,
		Amount:         chosen.Amount,
		Currency:       chosen.Currency,
		Category:       chosen.Category,
		Comment:        chosen.Comment,
		AllowDuplicate: allowDuplicate,
	})
	if err != nil {
		return domain.Expense{}, chosen, fmt.Errorf("записать быструю трату: %w", err)
	}
	return created, chosen, nil
}

func formatQuickLabel(name string, amount domain.Money, currency string) string {
	runes := []rune(strings.TrimSpace(name))
	if utf8.RuneCountInString(string(runes)) > 12 {
		runes = append(runes[:11], '…')
	}
	val := int64(amount)
	var num string
	if val%100 == 0 {
		num = strconv.FormatInt(val/100, 10)
	} else {
		num = fmt.Sprintf("%d,%02d", val/100, val%100)
	}
	sign := quickCurrencySigns[currency]
	if sign == "" {
		sign = currency
	}
	if currency == "RUB" {
		return fmt.Sprintf("%s %s ₽", string(runes), num)
	}
	return fmt.Sprintf("%s %s %s", string(runes), num, sign)
}

func (s *Service) RememberedCategory(ctx context.Context, userID int64, comment string) (domain.Category, bool) {
	best, _, found := s.rememberedExpense(ctx, userID, comment)
	return best.Category, found
}

func (s *Service) RememberedExpense(ctx context.Context, userID int64, comment, currency string) (domain.Category, string, bool) {
	best, matches, found := s.rememberedExpense(ctx, userID, comment)
	if !found {
		return "", "", false
	}
	corrected := best.UpdatedAt.After(best.CreatedAt)
	stated := currency
	for _, match := range matches {
		if stated == "" {
			_, _, code := SplitRateNote(match.Comment)
			if match.Source != nil && match.Source.Currency != "" {
				code = match.Source.Currency
			}
			if code == "" {
				code = "RUB"
			}
			if currency != "" && currency != code {
				return "", "", false
			}
			currency = code
		}
		if match.UpdatedAt.After(match.CreatedAt) == corrected && match.Category != best.Category {
			return "", "", false
		}
	}
	return best.Category, currency, true
}

func (s *Service) rememberedExpense(ctx context.Context, userID int64, comment string) (domain.Expense, []domain.Expense, bool) {
	if userID <= 0 {
		return domain.Expense{}, nil, false
	}
	clean, _, _ := SplitRateNote(strings.TrimSpace(comment))
	target := strings.ToLower(strings.Join(strings.Fields(clean), " "))
	if target == "" {
		return domain.Expense{}, nil, false
	}
	list, err := s.repo.ListExpenses(ctx, domain.ExpenseFilter{
		UserID: &userID,
		Query:  clean,
		Order:  "by_added",
		Limit:  quickHistoryWindow,
	})
	if err != nil {
		return domain.Expense{}, nil, false
	}
	var best domain.Expense
	var matches []domain.Expense
	var bestCorrected, found bool
	for _, e := range list.Items {
		if e.UserID != userID || !e.Category.Valid() || e.Category == domain.TransferFees || e.Category == domain.BalanceCorrection || e.Category == domain.AssetLoss {
			continue
		}
		itemClean, _, _ := SplitRateNote(strings.TrimSpace(e.Comment))
		if strings.ToLower(strings.Join(strings.Fields(itemClean), " ")) != target {
			continue
		}
		matches = append(matches, e)
		corrected := e.UpdatedAt.After(e.CreatedAt)
		if !found || (corrected && !bestCorrected) || (corrected == bestCorrected && newerRememberedExpense(e, best)) {
			best = e
			bestCorrected = corrected
			found = true
		}
	}
	return best, matches, found
}

func newerRememberedExpense(a, b domain.Expense) bool {
	if !a.UpdatedAt.Equal(b.UpdatedAt) {
		return a.UpdatedAt.After(b.UpdatedAt)
	}
	if !a.SpentAt.Time.Equal(b.SpentAt.Time) {
		return a.SpentAt.Time.After(b.SpentAt.Time)
	}
	return a.ID > b.ID
}
