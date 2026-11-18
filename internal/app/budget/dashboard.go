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
	"unicode"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const (
	maxQuickExpenses       = 6
	minQuickExpenseRepeats = 2
	quickHistoryWindow     = 100
)

var quickCurrencySigns = map[string]string{"RUB": "₽", "USD": "$", "EUR": "€", "GEL": "₾"}

func (s *Service) DailyDashboard(ctx context.Context, userID int64) (domain.DailyDashboard, error) {
	if userID <= 0 {
		return domain.DailyDashboard{}, fmt.Errorf("%w: требуется user_id", domain.ErrValidation)
	}
	today := s.today()
	from := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, s.location)
	to := from.AddDate(0, 1, -1)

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
	limits := make([]domain.DashboardLimit, 0, len(statuses.Items))
	for _, item := range statuses.Items {
		if item.Limit <= 0 {
			continue
		}
		pct := int(int64(item.Spent) * 100 / int64(item.Limit))
		limits = append(limits, domain.DashboardLimit{
			Category: item.Category,
			Spent:    item.Spent,
			SpentRUB: item.SpentRUB,
			Limit:    item.Limit,
			Currency: item.Currency,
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

	result := domain.DailyDashboard{
		MonthSpent: monthSummary.ExpenseAmount,
		TodaySpent: todaySummary.ExpenseAmount,
		Limits:     limits,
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

type quickVariantKey struct {
	normComment string
	category    domain.Category
}

type quickVariant struct {
	comment   string
	category  domain.Category
	count     int
	hadPrep   bool
	corrected bool
	latest    time.Time
	lastID    int64
}

type quickCandidate struct {
	item         domain.QuickExpense
	concept      string
	genericCat   domain.Category
	isGeneric    bool
	count        int
	conceptCount int
	latest       time.Time
	lastID       int64
	variants     map[quickVariantKey]*quickVariant
}

var genericQuickCategories = buildGenericQuickCategories()

func buildGenericQuickCategories() map[string]domain.Category {
	m := map[string]domain.Category{
		"проезд": domain.Transport,
		"общественный транспорт": domain.Transport,
		"дорога":              domain.Transport,
		"еда":                 domain.Food,
		"продуктовый":         domain.Food,
		"продукты питания":    domain.Food,
		"фастфуд":             domain.FastFood,
		"фаст фуд":            domain.FastFood,
		"перекус":             domain.FastFood,
		"перекусы":            domain.FastFood,
		"кафе":                domain.Cafes,
		"ресторан":            domain.Cafes,
		"рестораны":           domain.Cafes,
		"здоровье":            domain.Health,
		"аптека":              domain.Health,
		"лекарства":           domain.Health,
		"лекарство":           domain.Health,
		"личные расходы":      domain.Personal,
		"развлечение":         domain.Entertainment,
		"досуг":               domain.Entertainment,
		"сигарета":            domain.Cigarettes,
		"пачка сигарет":       domain.Cigarettes,
		"табак":               domain.Cigarettes,
		"красота":             domain.Beauty,
		"уход":                domain.Beauty,
		"подписка":            domain.Subscriptions,
		"подарок":             domain.Gifts,
		"прочее":              domain.Other,
		"разное":              domain.Other,
		"другое":              domain.Other,
		"непредвиденное":      domain.Other,
		"жилье":               domain.Housing,
		"жкх":                 domain.Housing,
		"коммуналка":          domain.Housing,
		"коммунальные":        domain.Housing,
		"коммунальные услуги": domain.Housing,
		"квартплата":          domain.Housing,
		"покупки":             domain.Shopping,
		"покупка":             domain.Shopping,
		"хотелки":             domain.Shopping,
		"шопинг":              domain.Shopping,
		"налог":               domain.Taxes,
		"электроника":         domain.Electronics,
		"путешествие":         domain.Travel,
		"авто":                domain.Car,
		"машина":              domain.Car,
	}
	for _, cat := range domain.Categories {
		m[normalizeQuickTitle(string(cat))] = cat
	}
	return m
}

var quickItemAliases = map[string]string{
	"бензин":            "бензин",
	"топливо":           "бензин",
	"заправка":          "бензин",
	"азс":               "бензин",
	"парковка":          "парковка",
	"стоянка":           "парковка",
	"бизнес ланч":       "обед",
	"ланч":              "обед",
	"обед":              "обед",
	"мобильная связь":   "связь",
	"сотовая связь":     "связь",
	"домашний интернет": "интернет",
	"стрижка":           "стрижка",
	"барбершоп":         "стрижка",
	"парикмахерская":    "стрижка",
}

func normalizeQuickTitle(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range strings.ToLower(raw) {
		if r == 'ё' {
			r = 'е'
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			b.WriteByte(' ')
		}
	}
	norm := strings.Join(strings.Fields(b.String()), " ")
	for _, prefix := range []string{"на ", "за "} {
		if rest, ok := strings.CutPrefix(norm, prefix); ok && rest != "" {
			norm = rest
			break
		}
	}
	return norm
}

func quickConcept(clean string, category domain.Category) (string, domain.Category, bool) {
	norm := normalizeQuickTitle(clean)
	if norm == "" {
		return "cat:" + string(category), category, true
	}
	if genericCat, ok := genericQuickCategories[norm]; ok {
		return "cat:" + string(genericCat), genericCat, true
	}
	if alias, ok := quickItemAliases[norm]; ok {
		norm = alias
	}
	return "item:" + norm, category, false
}

func isGeneratedQuickComment(clean string) bool {
	lower := strings.ToLower(clean)
	for _, prefix := range []string{domain.ReceiptSharePrefix, domain.ReceiptItemsCommentPrefix, domain.ReceiptMarker} {
		if strings.HasPrefix(lower, strings.ToLower(prefix)) {
			return true
		}
	}
	return false
}

func eligibleQuickExpense(e domain.Expense, userID int64, clean string) bool {
	if !ownSpending(e, userID) || e.TransferID != nil || e.Category == domain.CreditCategory {
		return false
	}
	return !isGeneratedQuickComment(clean)
}

func trimQuickPreposition(clean string) (string, bool) {
	lower := strings.ToLower(clean)
	for _, prefix := range []string{"на ", "за "} {
		if strings.HasPrefix(lower, prefix) {
			rest := strings.TrimSpace(clean[len(prefix):])
			if rest != "" {
				return rest, true
			}
		}
	}
	return clean, false
}

func newerQuickSlot(spentAt time.Time, id int64, prevSpentAt time.Time, prevID int64) bool {
	return spentAt.After(prevSpentAt) || (spentAt.Equal(prevSpentAt) && id > prevID)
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
		concept  string
		amount   domain.Money
		currency string
	}
	byExact := make(map[candidateKey]*quickCandidate)
	conceptTotals := make(map[string]int)
	for _, e := range list.Items {
		clean, noteAmount, noteCurrency := SplitRateNote(strings.TrimSpace(e.Comment))
		clean = strings.Join(strings.Fields(clean), " ")
		if !eligibleQuickExpense(e, userID, clean) {
			continue
		}
		amount, currency := e.Amount, "RUB"
		if e.Source != nil && e.Source.Currency != "" && e.Source.Amount.Valid() {
			amount, currency = e.Source.Amount, e.Source.Currency
		} else if noteCurrency != "" && noteAmount.Valid() {
			amount, currency = noteAmount, noteCurrency
		}
		if !amount.Valid() {
			continue
		}
		concept, genericCat, isGeneric := quickConcept(clean, e.Category)
		conceptTotals[concept]++
		exact := candidateKey{concept: concept, amount: amount, currency: currency}
		entry, ok := byExact[exact]
		if !ok {
			entry = &quickCandidate{
				item: domain.QuickExpense{
					Amount:   amount,
					Currency: currency,
				},
				concept:    concept,
				genericCat: genericCat,
				isGeneric:  isGeneric,
				latest:     e.SpentAt.Time,
				lastID:     e.ID,
				variants:   make(map[quickVariantKey]*quickVariant),
			}
			byExact[exact] = entry
		}
		entry.count++
		if newerQuickSlot(e.SpentAt.Time, e.ID, entry.latest, entry.lastID) {
			entry.latest = e.SpentAt.Time
			entry.lastID = e.ID
		}
		trimmed, hadPrep := trimQuickPreposition(clean)
		vKey := quickVariantKey{normComment: normalizeQuickTitle(clean), category: e.Category}
		v, ok := entry.variants[vKey]
		if !ok {
			v = &quickVariant{
				comment:  trimmed,
				category: e.Category,
				hadPrep:  hadPrep,
				latest:   e.SpentAt.Time,
				lastID:   e.ID,
			}
			entry.variants[vKey] = v
		} else {
			if v.hadPrep && !hadPrep {
				v.comment = trimmed
				v.hadPrep = false
			} else if newerQuickSlot(e.SpentAt.Time, e.ID, v.latest, v.lastID) && (!hadPrep || v.hadPrep) {
				v.comment = trimmed
				v.hadPrep = hadPrep
			}
		}
		v.count++
		if e.UpdatedAt.After(e.CreatedAt) {
			v.corrected = true
		}
		if newerQuickSlot(e.SpentAt.Time, e.ID, v.latest, v.lastID) {
			v.latest = e.SpentAt.Time
			v.lastID = e.ID
		}
	}

	byConcept := make(map[string]*quickCandidate, len(byExact))
	for _, c := range byExact {
		if c.count < minQuickExpenseRepeats {
			continue
		}
		c.conceptCount = conceptTotals[c.concept]
		best := bestQuickVariant(c.variants, c.genericCat, c.isGeneric)
		name := best.comment
		if name == "" {
			name = string(best.category)
		}
		c.item.Label = formatQuickLabel(name, c.item.Amount, c.item.Currency)
		c.item.Category = best.category
		c.item.Comment = best.comment
		if prev, ok := byConcept[c.concept]; !ok || compareQuickCandidate(c, prev) < 0 {
			byConcept[c.concept] = c
		}
	}

	type priceSlot struct {
		category domain.Category
		amount   domain.Money
		currency string
	}
	specificBySlot := make(map[priceSlot]*quickCandidate, len(byConcept))
	for _, c := range byConcept {
		if c.isGeneric {
			continue
		}
		slot := priceSlot{category: c.item.Category, amount: c.item.Amount, currency: c.item.Currency}
		if prev, ok := specificBySlot[slot]; !ok || compareQuickCandidate(c, prev) < 0 {
			specificBySlot[slot] = c
		}
	}
	deduped := make([]*quickCandidate, 0, len(byConcept))
	for _, c := range byConcept {
		if c.isGeneric {
			slot := priceSlot{category: c.item.Category, amount: c.item.Amount, currency: c.item.Currency}
			if specific, ok := specificBySlot[slot]; ok {
				if compareQuickCandidate(c, specific) < 0 {
					specific.item = c.item
				}
				specific.count += c.count
				specific.conceptCount += c.conceptCount
				if newerQuickSlot(c.latest, c.lastID, specific.latest, specific.lastID) {
					specific.latest = c.latest
					specific.lastID = c.lastID
				}
				continue
			}
		}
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

func bestQuickVariant(variants map[quickVariantKey]*quickVariant, genericCat domain.Category, isGeneric bool) *quickVariant {
	var best *quickVariant
	for _, v := range variants {
		if best == nil || compareQuickVariant(v, best, genericCat, isGeneric) < 0 {
			best = v
		}
	}
	return best
}

func compareQuickVariant(a, b *quickVariant, genericCat domain.Category, isGeneric bool) int {
	if c := cmp.Compare(b.count, a.count); c != 0 {
		return c
	}
	if (a.comment != "") != (b.comment != "") {
		if a.comment != "" {
			return -1
		}
		return 1
	}
	if a.corrected != b.corrected {
		if a.corrected {
			return -1
		}
		return 1
	}
	if isGeneric && (a.category == genericCat) != (b.category == genericCat) {
		if a.category == genericCat {
			return -1
		}
		return 1
	}
	if !a.latest.Equal(b.latest) {
		if a.latest.After(b.latest) {
			return -1
		}
		return 1
	}
	return cmp.Compare(b.lastID, a.lastID)
}

func compareQuickCandidate(a, b *quickCandidate) int {
	if c := cmp.Compare(b.count, a.count); c != 0 {
		return c
	}
	if c := cmp.Compare(b.conceptCount, a.conceptCount); c != 0 {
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
	var accountID *int64
	if setting, err := s.InputCurrency(ctx, userID); err == nil && setting.Code == effectiveInputCurrency(chosen.Currency) && setting.AccountID != nil {
		accountID = setting.AccountID
	}
	created, err := s.Create(ctx, domain.CreateExpense{
		UserID:         userID,
		AccountID:      accountID,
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
		if !ownSpending(e, userID) {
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
	if !a.SpentAt.Equal(b.SpentAt.Time) {
		return a.SpentAt.After(b.SpentAt.Time)
	}
	return a.ID > b.ID
}
