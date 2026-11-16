package budget

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestDailyDashboardShowsRecordedSpendingAndCategoryLimits(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	now := time.Date(2026, 11, 21, 15, 0, 0, 0, time.UTC)
	svc := New(repo, time.UTC)
	svc.now = func() time.Time { return now }

	if _, err := svc.CreateIncome(ctx, domain.CreateIncome{
		UserID: 7, Amount: 120000_00, Category: domain.Salary, ReceivedAt: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatal(err)
	}
	for _, day := range []int{18, 19, 20} {
		if _, err := svc.Create(ctx, domain.CreateExpense{
			UserID: 7, Amount: 1000_00, Category: domain.Food, Comment: "кофе", SpentAt: time.Date(2026, 11, day, 0, 0, 0, 0, time.UTC),
		}); err != nil {
			t.Fatal(err)
		}
	}

	dash, err := svc.DailyDashboard(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if dash.MonthSpent != 3000_00 || dash.TodaySpent != 0 || len(dash.Limits) != 0 {
		t.Fatalf("dashboard before category limits: %+v", dash)
	}
	if dash.StreakDays != 3 {
		t.Fatalf("streak up to yesterday: got %d, want 3", dash.StreakDays)
	}

	if err := svc.SetCategoryLimit(ctx, domain.CategoryLimit{UserID: 7, Category: domain.Food, Amount: 20000_00}); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetCategoryLimit(ctx, domain.CategoryLimit{UserID: 7, Category: domain.Transport, Amount: 10000_00}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, domain.CreateExpense{
		UserID: 7, Amount: 3000_00, Category: domain.Food, Comment: "обед",
	}); err != nil {
		t.Fatal(err)
	}

	dash, err = svc.DailyDashboard(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if dash.MonthSpent != 6000_00 || dash.TodaySpent != 3000_00 {
		t.Fatalf("dashboard with category limits: %+v", dash)
	}
	if dash.StreakDays != 4 {
		t.Fatalf("streak including today: got %d, want 4", dash.StreakDays)
	}
	if len(dash.Limits) != 2 || dash.Limits[0].Category != domain.Food || dash.Limits[0].Percent != 30 {
		t.Fatalf("limits order: %+v", dash.Limits)
	}
}

func TestQuickExpensesDeduplicatesAndQuickSpendPreventsDuplicates(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	now := time.Now().UTC()
	svc := New(repo, time.UTC)
	svc.now = func() time.Time { return now }

	entries := []struct {
		comment  string
		category domain.Category
		amount   domain.Money
		day      int
	}{
		{"кофе", domain.Food, 200_00, 1},
		{"кофе", domain.Food, 250_00, 2},
		{"кофе", domain.Food, 250_00, 3},
		{"метро", domain.Transport, 64_00, 4},
		{"метро", domain.Transport, 64_00, 5},
		{"обед", domain.Food, 550_00, 6},
		{"аптека", domain.Health, 400_00, 7},
		{"такси", domain.Transport, 890_00, 8},
		{"кино", domain.Entertainment, 700_00, 9},
		{"книга", domain.Other, 950_00, 10},
		{"сверка", domain.BalanceCorrection, 137_00, 11},
		{"сверка", domain.BalanceCorrection, 137_00, 12},
		{"сверка", domain.BalanceCorrection, 137_00, 13},
	}
	for _, item := range entries {
		if _, err := repo.CreateExpense(ctx, domain.CreateExpense{
			UserID:   7,
			Amount:   item.amount,
			Category: item.category,
			Comment:  item.comment,
			SpentAt:  time.Date(2026, 11, item.day, 12, 0, 0, 0, time.UTC),
		}); err != nil {
			t.Fatal(err)
		}
	}

	quick, err := svc.QuickExpenses(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(quick) != 2 {
		t.Fatalf("expected only 2 repeated quick expenses, got %d: %+v", len(quick), quick)
	}
	if quick[0].Label != "кофе 250 ₽" || quick[1].Label != "метро 64 ₽" {
		t.Fatalf("unexpected top quick expenses: %+v", quick)
	}

	key := QuickExpenseKey(quick[0])
	first, chosen, err := svc.QuickSpend(ctx, 7, key)
	if err != nil {
		t.Fatal(err)
	}
	if chosen.Label != "кофе 250 ₽" || first.Amount != 250_00 || first.Comment != "кофе" {
		t.Fatalf("first quick spend: %+v (%+v)", first, chosen)
	}
	if _, _, err := svc.QuickSpend(ctx, 7, key); !errors.Is(err, domain.ErrDuplicate) {
		t.Fatalf("duplicate quick spend: %v", err)
	}
	for name, changed := range map[string]domain.QuickExpense{
		"category": {Label: chosen.Label, Category: domain.Cafes, Comment: chosen.Comment, Amount: chosen.Amount, Currency: chosen.Currency},
		"comment":  {Label: chosen.Label, Category: chosen.Category, Comment: "кофе с молоком", Amount: chosen.Amount, Currency: chosen.Currency},
		"amount":   {Label: chosen.Label, Category: chosen.Category, Comment: chosen.Comment, Amount: chosen.Amount + 1, Currency: chosen.Currency},
		"currency": {Label: chosen.Label, Category: chosen.Category, Comment: chosen.Comment, Amount: chosen.Amount, Currency: "GEL"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := svc.QuickSpend(ctx, 7, QuickExpenseKey(changed)); !errors.Is(err, domain.ErrNotFound) {
				t.Fatalf("stale quick spend: %v", err)
			}
		})
	}
}

func TestQuickExpensesFiltersOneOffsMergesSynonymsAndExcludesReceiptShares(t *testing.T) {
	type record struct {
		comment  string
		category domain.Category
		amount   domain.Money
		currency string
		day      int
	}
	cases := []struct {
		name  string
		items []record
		want  []string
	}{
		{
			name: "one_off_and_variable_basket_excluded",
			items: []record{
				{"магнит", domain.Food, 412_00, "RUB", 1},
				{"магнит", domain.Food, 1830_00, "RUB", 2},
				{"магнит", domain.Food, 920_00, "RUB", 3},
				{"аптека", domain.Health, 400_00, "RUB", 4},
				{"книга", domain.Other, 950_00, "RUB", 5},
			},
			want: []string{},
		},
		{
			name: "proezd_and_transport_merged_same_amount",
			items: []record{
				{"Транспорт", domain.Transport, 1_00, "GEL", 1},
				{"Проезд", domain.Transport, 1_00, "GEL", 2},
				{"на проезд", domain.Transport, 1_00, "GEL", 3},
				{"", domain.Transport, 1_00, "GEL", 4},
			},
			want: []string{"Проезд 1 ₾"},
		},
		{
			name: "proezd_and_transport_merged_different_amounts",
			items: []record{
				{"Проезд", domain.Transport, 50_00, "RUB", 1},
				{"Проезд", domain.Transport, 50_00, "RUB", 2},
				{"Проезд", domain.Transport, 50_00, "RUB", 3},
				{"Транспорт", domain.Transport, 60_00, "RUB", 4},
				{"Транспорт", domain.Transport, 60_00, "RUB", 5},
			},
			want: []string{"Проезд 50 ₽"},
		},
		{
			name: "generic_transport_folded_into_specific_same_fare_while_distinct_items_kept",
			items: []record{
				{"метро", domain.Transport, 64_00, "RUB", 1},
				{"метро", domain.Transport, 64_00, "RUB", 2},
				{"метро", domain.Transport, 64_00, "RUB", 3},
				{"проезд", domain.Transport, 64_00, "RUB", 4},
				{"транспорт", domain.Transport, 64_00, "RUB", 5},
				{"вода", domain.Food, 2_00, "GEL", 6},
				{"вода", domain.Food, 2_00, "GEL", 7},
				{"хлеб", domain.Food, 2_00, "GEL", 8},
				{"хлеб", domain.Food, 2_00, "GEL", 9},
			},
			want: []string{"метро 64 ₽", "хлеб 2 ₾", "вода 2 ₾"},
		},
		{
			name: "same_item_across_categories_deduplicated",
			items: []record{
				{"кофе", domain.FastFood, 250_00, "RUB", 1},
				{"Кофе", domain.Cafes, 250_00, "RUB", 2},
			},
			want: []string{"Кофе 250 ₽"},
		},
		{
			name: "receipt_shares_and_credit_payments_excluded_even_when_repeated",
			items: []record{
				{"Доля по чеку (сервис, чаевые и скидки включены)", domain.Cafes, 1200_00, "RUB", 1},
				{"Доля по чеку (сервис, чаевые и скидки включены)", domain.Cafes, 1200_00, "RUB", 2},
				{"Доля по чеку (сервис, чаевые и скидки включены); 25.00 GEL по курсу ЦБ 31.6760", domain.Cafes, 25_00, "GEL", 3},
				{"Доля по чеку (сервис, чаевые и скидки включены); 25.00 GEL по курсу ЦБ 31.6760", domain.Cafes, 25_00, "GEL", 4},
				{"По чеку: Хинкали 20.00", domain.Cafes, 20_00, "GEL", 5},
				{"По чеку: Хинкали 20.00", domain.Cafes, 20_00, "GEL", 6},
				{"🧾 Чек №abcdef от 2026-11-15: поровну по чеку", domain.Cafes, 15_00, "GEL", 7},
				{"🧾 Чек №abcdef от 2026-11-15: поровну по чеку", domain.Cafes, 15_00, "GEL", 8},
				{"Платёж по кредиту: Ипотека", domain.CreditCategory, 35000_00, "RUB", 9},
				{"Платёж по кредиту: Ипотека", domain.CreditCategory, 35000_00, "RUB", 10},
				{"шаурма", domain.FastFood, 16_00, "GEL", 11},
				{"шаурма", domain.FastFood, 16_00, "GEL", 12},
			},
			want: []string{"шаурма 16 ₾"},
		},
		{
			name: "capped_at_six_repeated_items",
			items: []record{
				{"п1", domain.Food, 100_00, "RUB", 1}, {"п1", domain.Food, 100_00, "RUB", 2},
				{"п2", domain.Food, 200_00, "RUB", 3}, {"п2", domain.Food, 200_00, "RUB", 4},
				{"п3", domain.Food, 300_00, "RUB", 5}, {"п3", domain.Food, 300_00, "RUB", 6},
				{"п4", domain.Food, 400_00, "RUB", 7}, {"п4", domain.Food, 400_00, "RUB", 8},
				{"п5", domain.Food, 500_00, "RUB", 9}, {"п5", domain.Food, 500_00, "RUB", 10},
				{"п6", domain.Food, 600_00, "RUB", 11}, {"п6", domain.Food, 600_00, "RUB", 12},
				{"п7", domain.Food, 700_00, "RUB", 13}, {"п7", domain.Food, 700_00, "RUB", 14},
			},
			want: []string{"п7 700 ₽", "п6 600 ₽", "п5 500 ₽", "п4 400 ₽", "п3 300 ₽", "п2 200 ₽"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			repo := memory.New()
			svc := New(repo, time.UTC)
			for _, item := range tc.items {
				var source *domain.OperationSource
				rubles := item.amount
				if item.currency != "" && item.currency != "RUB" {
					source = &domain.OperationSource{
						Amount:   item.amount,
						Currency: item.currency,
						Rate:     30_00000000,
						Date:     domain.Date{Time: time.Date(2026, 11, item.day, 0, 0, 0, 0, time.UTC)},
					}
					rubles = item.amount * 30
				}
				if _, err := repo.CreateExpense(ctx, domain.CreateExpense{
					UserID:   7,
					Amount:   rubles,
					Category: item.category,
					Comment:  item.comment,
					SpentAt:  time.Date(2026, 11, item.day, 12, 0, 0, 0, time.UTC),
					Source:   source,
				}); err != nil {
					t.Fatal(err)
				}
			}
			got, err := svc.QuickExpenses(ctx, 7)
			if err != nil {
				t.Fatal(err)
			}
			labels := make([]string, len(got))
			for i, q := range got {
				labels[i] = q.Label
			}
			if !slices.Equal(labels, tc.want) {
				t.Fatalf("QuickExpenses() = %v, want %v", labels, tc.want)
			}
		})
	}
}

func TestRememberedCategoryPrefersCorrectionAndIsolatesByUser(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	svc := New(repo, time.UTC)

	first, err := svc.Create(ctx, domain.CreateExpense{
		UserID:   7,
		Amount:   1200_00,
		Category: domain.Cafes,
		Comment:  "ВкусВилл",
		SpentAt:  time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, domain.CreateExpense{
		UserID:   8,
		Amount:   5000_00,
		Category: domain.BusinessGoods,
		Comment:  "ВкусВилл",
		SpentAt:  time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatal(err)
	}

	cat, ok := svc.RememberedCategory(ctx, 7, "  вкусвилл ")
	if !ok || cat != domain.Cafes {
		t.Fatalf("initial remembered category: ok=%v cat=%q", ok, cat)
	}

	food := domain.Food
	if _, err := svc.Update(ctx, first.ID, &first.UserID, domain.UpdateExpense{Category: &food}); err != nil {
		t.Fatal(err)
	}

	cat, ok = svc.RememberedCategory(ctx, 7, "ВкусВилл")
	if !ok || cat != domain.Food {
		t.Fatalf("corrected remembered category: ok=%v cat=%q", ok, cat)
	}

	otherCat, ok := svc.RememberedCategory(ctx, 8, "ВкусВилл")
	if !ok || otherCat != domain.BusinessGoods {
		t.Fatalf("other user category must stay isolated: ok=%v cat=%q", ok, otherCat)
	}
	if _, ok := svc.RememberedCategory(ctx, 9, "ВкусВилл"); ok {
		t.Fatal("user 9 must not inherit foreign user categories")
	}
}
