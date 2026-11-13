package budget

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestDailyDashboardUsesCategoryLimitsOrIncomeMinusCreditsAndTracksStreak(t *testing.T) {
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

	dash, err := svc.DailyDashboard(ctx, 7, 20000_00)
	if err != nil {
		t.Fatal(err)
	}
	if !dash.HasBudgetBase || dash.MonthBase != 100000_00 || dash.MonthSpent != 3000_00 || dash.MonthPercent != 3 || dash.DaysLeft != 10 || dash.CanSpendToday != 9700_00 {
		t.Fatalf("income base dashboard: %+v", dash)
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

	dash, err = svc.DailyDashboard(ctx, 7, 20000_00)
	if err != nil {
		t.Fatal(err)
	}
	if !dash.HasBudgetBase || dash.MonthBase != 30000_00 || dash.MonthSpent != 6000_00 || dash.TodaySpent != 3000_00 || dash.MonthPercent != 20 || dash.CanSpendToday != 2400_00 {
		t.Fatalf("limits base dashboard: %+v", dash)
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
	if len(quick) != 6 {
		t.Fatalf("expected 6 quick expenses, got %d: %+v", len(quick), quick)
	}
	if quick[0].Label != "кофе 250 ₽" || quick[1].Label != "метро 64 ₽" {
		t.Fatalf("unexpected top quick expenses: %+v", quick[:2])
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
