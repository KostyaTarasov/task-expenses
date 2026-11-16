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

func gelLimitService(t *testing.T) (*Service, *memory.Repository, *limitTestEvents, *limitTestNotifier) {
	t.Helper()
	ctx := context.Background()
	repo := memory.New()
	store := &limitTestEvents{repo: repo, sent: map[string]int{}}
	notifier := &limitTestNotifier{}
	now := time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
	s := New(repo, time.UTC).WithLimitNotifications(store, notifier).WithInputCurrency(fakeInputCurrencies{7: {Code: "GEL"}})
	s.now = func() time.Time { return now }
	s.WithRates(fakeRates{today: s.today()})
	for _, in := range []domain.CreateExpense{
		{UserID: 7, Amount: 1000, Category: domain.Food, Currency: "GEL", SpentAt: s.today()},
		{UserID: 7, Amount: 6600, Category: domain.Food, SpentAt: s.today()},
		{UserID: 7, Amount: 5000, Category: domain.Transport, Currency: "GEL", SpentAt: s.today()},
	} {
		if _, err := s.Create(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	return s, repo, store, notifier
}

func TestLimitInOwnCurrency(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name            string
		limit           domain.CategoryLimit
		currency        string
		spent, spentRUB domain.Money
		level           int
	}{
		{name: "по умолчанию валюта ввода", limit: domain.CategoryLimit{UserID: 7, Category: domain.Food, Amount: 1400}, currency: "GEL", spent: 1200, spentRUB: 39600, level: 80},
		{name: "явные рубли", limit: domain.CategoryLimit{UserID: 7, Category: domain.Food, Amount: 100000, Currency: "rub"}, currency: "RUB", spent: 39600, spentRUB: 39600},
		{name: "лари без пересчёта", limit: domain.CategoryLimit{UserID: 7, Category: domain.Transport, Amount: 5000, Currency: "GEL"}, currency: "GEL", spent: 5000, spentRUB: 165000, level: 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, store, notifier := gelLimitService(t)
			if err := s.SetCategoryLimit(ctx, tc.limit); err != nil {
				t.Fatal(err)
			}
			statuses, err := s.CategoryLimitStatuses(ctx, 7)
			if err != nil || len(statuses.Items) != 1 {
				t.Fatalf("statuses = %+v, %v", statuses, err)
			}
			got := statuses.Items[0]
			if got.Currency != tc.currency || got.Spent != tc.spent || got.SpentRUB != tc.spentRUB || got.Level != tc.level || got.Remaining != tc.limit.Amount-tc.spent {
				t.Fatalf("status = %+v", got)
			}
			from := s.limitMonth()
			to := from.AddDate(0, 1, -1)
			report, err := s.OperationsReport(ctx, domain.SummaryFilter{UserID: &tc.limit.UserID, From: &from, To: &to}, false, "")
			if err != nil || len(report.Limits) != 1 || report.Limits[0].Currency != tc.currency || report.Limits[0].Spent != tc.spent || report.Limits[0].SpentRUB != tc.spentRUB {
				t.Fatalf("report limits = %+v, %v", report.Limits, err)
			}
			dash, err := s.DailyDashboard(ctx, 7)
			if err != nil || len(dash.Limits) != 1 || dash.Limits[0].Currency != tc.currency || dash.Limits[0].Spent != tc.spent || dash.Limits[0].SpentRUB != tc.spentRUB {
				t.Fatalf("dashboard limits = %+v, %v", dash.Limits, err)
			}
			store.event = &domain.CategoryLimitEvent{UserID: 7, Category: tc.limit.Category, Month: domain.Date{Time: from}, Revision: 1}
			if err := s.RunLimitNotifications(ctx); err != nil {
				t.Fatal(err)
			}
			if tc.level == 0 {
				if len(notifier.messages) != 0 {
					t.Fatalf("messages = %+v", notifier.messages)
				}
				return
			}
			if len(notifier.messages) != 1 || notifier.messages[0].Currency != tc.currency || notifier.messages[0].Spent != tc.spent || notifier.messages[0].SpentRUB != tc.spentRUB || notifier.messages[0].Level != tc.level {
				t.Fatalf("messages = %+v", notifier.messages)
			}
		})
	}
}

func TestLimitKeepsCurrencyWhenEdited(t *testing.T) {
	ctx := context.Background()
	s, repo, _, _ := gelLimitService(t)
	if err := s.SetCategoryLimit(ctx, domain.CategoryLimit{UserID: 7, Category: domain.Food, Amount: 1400}); err != nil {
		t.Fatal(err)
	}
	s.WithInputCurrency(fakeInputCurrencies{7: {Code: "USD"}})
	if err := s.SetCategoryLimit(ctx, domain.CategoryLimit{UserID: 7, Category: domain.Food, Amount: 2000}); err != nil {
		t.Fatal(err)
	}
	user := int64(7)
	limits, err := repo.CategoryLimits(ctx, &user)
	if err != nil || len(limits) != 1 || limits[0].Currency != "GEL" || limits[0].Amount != 2000 {
		t.Fatalf("limits = %+v, %v", limits, err)
	}
	for _, currency := range []string{"ZZZ", "€"} {
		if err := s.SetCategoryLimit(ctx, domain.CategoryLimit{UserID: 7, Category: domain.Food, Amount: 2000, Currency: currency}); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("%s: %v", currency, err)
		}
	}
	if err := s.SetCategoryLimit(ctx, domain.CategoryLimit{UserID: 7, Category: domain.Cafes, Amount: 300, Currency: "USD"}); err != nil {
		t.Fatal(err)
	}
	from := s.limitMonth()
	to := from.AddDate(0, 1, -1)
	report, err := s.OperationsReport(ctx, domain.SummaryFilter{UserID: &user, From: &from, To: &to}, false, "")
	if err != nil || !slices.Contains(report.Currencies, "USD") {
		t.Fatalf("report currencies = %+v, %v", report.Currencies, err)
	}
}
