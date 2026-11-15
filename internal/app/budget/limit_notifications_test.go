package budget

import (
	"context"
	"errors"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type limitTestEvents struct {
	repo     *memory.Repository
	event    *domain.CategoryLimitEvent
	sent     map[string]int
	queries  []int64
	token    string
	retryAt  time.Time
	disabled bool
}

func (f *limitTestEvents) NotificationsEnabled(context.Context, int64) (bool, error) {
	return !f.disabled, nil
}

func limitEventKey(e domain.CategoryLimitEvent) string {
	return fmt.Sprintf("%d:%s:%s", e.UserID, e.Category, e.Month)
}
func (f *limitTestEvents) ClaimLimitEvent(_ context.Context, token string, now, _ time.Time) (domain.CategoryLimitEvent, bool, error) {
	if f.event == nil || f.retryAt.After(now) {
		return domain.CategoryLimitEvent{}, false, nil
	}
	f.token = token
	return *f.event, true, nil
}
func (f *limitTestEvents) FinishLimitEvent(_ context.Context, e domain.CategoryLimitEvent, token string, level int, retry time.Time) error {
	if token != f.token {
		return errors.New("wrong claim")
	}
	if level > 0 {
		f.sent[limitEventKey(e)] = level
	}
	f.retryAt = retry
	if retry.IsZero() {
		f.event = nil
	}
	return nil
}
func (f *limitTestEvents) SentLimitLevel(_ context.Context, e domain.CategoryLimitEvent) (int, error) {
	return f.sent[limitEventKey(e)], nil
}
func (f *limitTestEvents) CategoryLimitSpent(ctx context.Context, user int64, category domain.Category, from, to time.Time) (domain.Money, error) {
	f.queries = append(f.queries, user)
	rows, err := f.repo.OperationTotals(ctx, domain.SummaryFilter{UserID: &user, From: &from, To: &to}, false)
	var total domain.Money
	for _, row := range rows {
		if row.Category == string(category) {
			total += row.Amount
		}
	}
	return total, err
}
func (f *limitTestEvents) WatchLimitEvents(ctx context.Context, run func(context.Context) error) error {
	return run(ctx)
}

type limitTestNotifier struct {
	messages []domain.CategoryLimitNotification
	err      error
}

func (n *limitTestNotifier) NotifyCategoryLimit(_ context.Context, message domain.CategoryLimitNotification) error {
	if n.err != nil {
		return n.err
	}
	n.messages = append(n.messages, message)
	return nil
}

func TestLimitNotificationsArePersonalAndDeduplicatedAcrossRestarts(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	now := time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
	store := &limitTestEvents{repo: repo, sent: map[string]int{}}
	notifier := &limitTestNotifier{}
	s := New(repo, time.UTC).WithLimitNotifications(store, notifier)
	s.now = func() time.Time { return now }
	for _, user := range []int64{1, 2} {
		if err := s.SetCategoryLimit(ctx, domain.CategoryLimit{UserID: user, Category: domain.Food, Amount: 100000}); err != nil {
			t.Fatal(err)
		}
	}
	add := func(user int64, amount domain.Money, date time.Time) {
		t.Helper()
		if _, err := repo.CreateExpense(ctx, domain.CreateExpense{UserID: user, Amount: amount, Category: domain.Food, SpentAt: date}); err != nil {
			t.Fatal(err)
		}
	}
	add(1, 80000, now)
	add(2, 99999999, now)
	event := domain.CategoryLimitEvent{UserID: 1, Category: domain.Food, Month: domain.Date{Time: s.limitMonth()}, Revision: 1}
	process := func() {
		t.Helper()
		store.event = &event
		if err := s.RunLimitNotifications(ctx); err != nil {
			t.Fatal(err)
		}
	}
	process()
	process()
	if len(notifier.messages) != 1 || notifier.messages[0].UserID != 1 || notifier.messages[0].Spent != 80000 || notifier.messages[0].Level != 80 {
		t.Fatalf("messages=%+v", notifier.messages)
	}
	add(1, 20000, now)
	process()
	s = New(repo, time.UTC).WithLimitNotifications(store, notifier)
	s.now = func() time.Time { return now }
	process()
	if len(notifier.messages) != 2 || notifier.messages[1].Level != 100 || notifier.messages[1].UserID != 1 {
		t.Fatalf("messages=%+v", notifier.messages)
	}
	for _, user := range store.queries {
		if user != 1 {
			t.Fatalf("read unrelated user %d", user)
		}
	}
	now = now.AddDate(0, 1, 0)
	event.Month = domain.Date{Time: s.limitMonth()}
	add(1, 80000, now)
	process()
	if len(notifier.messages) != 3 || notifier.messages[2].Level != 80 {
		t.Fatalf("new month=%+v", notifier.messages)
	}
}

func TestDisabledLimitNotificationDoesNotMarkThresholdSent(t *testing.T) {
	ctx := t.Context()
	repo := memory.New()
	store := &limitTestEvents{repo: repo, sent: map[string]int{}, disabled: true}
	notifier := &limitTestNotifier{}
	s := New(repo, time.UTC).WithLimitNotifications(store, notifier)
	now := time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	if err := s.SetCategoryLimit(ctx, domain.CategoryLimit{UserID: 1, Category: domain.Food, Amount: 10000}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateExpense(ctx, domain.CreateExpense{UserID: 1, Category: domain.Food, Amount: 8000, SpentAt: now}); err != nil {
		t.Fatal(err)
	}
	event := domain.CategoryLimitEvent{UserID: 1, Category: domain.Food, Month: domain.Date{Time: s.limitMonth()}}
	for _, enabled := range []bool{false, true} {
		store.disabled, store.event = !enabled, &event
		if err := s.RunLimitNotifications(ctx); err != nil {
			t.Fatal(err)
		}
		if (len(notifier.messages) == 1) != enabled || (store.sent[limitEventKey(event)] == 80) != enabled {
			t.Fatalf("enabled = %v, messages = %v, sent = %v", enabled, notifier.messages, store.sent)
		}
	}
}

func TestLimitNotificationsIgnoreMissingZeroOldAndBelowThresholdLimits(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	now := time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC)
	store := &limitTestEvents{repo: repo, sent: map[string]int{}}
	notifier := &limitTestNotifier{}
	s := New(repo, time.UTC).WithLimitNotifications(store, notifier)
	s.now = func() time.Time { return now }
	for _, tc := range []struct {
		user         int64
		limit, spent domain.Money
		date         time.Time
	}{{1, 0, 1000000, now}, {2, 100000, 79999, now}, {3, 100000, 90000, now.AddDate(0, -1, 0)}, {-5, 100000, 90000, now}} {
		if tc.user > 0 {
			if err := s.SetCategoryLimit(ctx, domain.CategoryLimit{UserID: tc.user, Category: domain.Food, Amount: tc.limit}); err != nil {
				t.Fatal(err)
			}
			if _, err := repo.CreateExpense(ctx, domain.CreateExpense{UserID: tc.user, Amount: tc.spent, Category: domain.Food, SpentAt: tc.date}); err != nil {
				t.Fatal(err)
			}
		}
		month := time.Date(tc.date.Year(), tc.date.Month(), 1, 0, 0, 0, 0, time.UTC)
		store.event = &domain.CategoryLimitEvent{UserID: tc.user, Category: domain.Food, Month: domain.Date{Time: month}}
		if err := s.RunLimitNotifications(ctx); err != nil {
			t.Fatal(err)
		}
	}
	store.event = &domain.CategoryLimitEvent{UserID: 999, Category: domain.Food, Month: domain.Date{Time: s.limitMonth()}}
	if err := s.RunLimitNotifications(ctx); err != nil {
		t.Fatal(err)
	}
	if len(notifier.messages) != 0 || len(store.queries) != 1 || store.queries[0] != 2 {
		t.Fatalf("messages=%+v queried=%v", notifier.messages, store.queries)
	}
	for _, tc := range []struct {
		spent, limit domain.Money
		want         int
	}{{800, 1000, 80}, {799, 1000, 0}, {1000, 1000, 100}, {9999, 0, 0}, {domain.Money(math.MaxInt64), domain.Money(math.MaxInt64), 100}} {
		if got := limitLevel(tc.spent, tc.limit); got != tc.want {
			t.Fatalf("level=%d", got)
		}
	}
}

func TestLimitNotificationRetryOnlyReprocessesTheFailedEvent(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	now := time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
	store := &limitTestEvents{repo: repo, sent: map[string]int{}}
	notifier := &limitTestNotifier{err: errors.New("temporary delivery failure")}
	s := New(repo, time.UTC).WithLimitNotifications(store, notifier)
	s.now = func() time.Time { return now }
	if err := s.SetCategoryLimit(ctx, domain.CategoryLimit{UserID: 1, Category: domain.Food, Amount: 100000}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateExpense(ctx, domain.CreateExpense{UserID: 1, Amount: 80000, Category: domain.Food, SpentAt: now}); err != nil {
		t.Fatal(err)
	}
	store.event = &domain.CategoryLimitEvent{UserID: 1, Category: domain.Food, Month: domain.Date{Time: s.limitMonth()}}
	if err := s.RunLimitNotifications(ctx); err == nil || store.retryAt != now.Add(10*time.Minute) || len(store.sent) != 0 {
		t.Fatalf("retry=%v sent=%v err=%v", store.retryAt, store.sent, err)
	}
	queries := len(store.queries)
	if err := s.RunLimitNotifications(ctx); err != nil || len(store.queries) != queries {
		t.Fatalf("checked before retry: %v", err)
	}
	notifier.err = nil
	now = now.Add(10 * time.Minute)
	if err := s.RunLimitNotifications(ctx); err != nil || len(notifier.messages) != 1 || store.event != nil {
		t.Fatalf("delivery=%+v err=%v", notifier.messages, err)
	}
}

type mismatchedLimitOwner struct{ *memory.Repository }

func (r *mismatchedLimitOwner) CategoryLimits(context.Context, *int64) ([]domain.CategoryLimit, error) {
	return []domain.CategoryLimit{{UserID: 999, Category: domain.Food, Amount: 1000}}, nil
}
func TestLimitOwnerMismatchFailsClosedBeforeReadingOrSending(t *testing.T) {
	repo := memory.New()
	store := &limitTestEvents{repo: repo, sent: map[string]int{}}
	notifier := &limitTestNotifier{}
	s := New(&mismatchedLimitOwner{repo}, time.UTC).WithLimitNotifications(store, notifier)
	store.event = &domain.CategoryLimitEvent{UserID: 1, Category: domain.Food, Month: domain.Date{Time: s.limitMonth()}}
	if err := s.RunLimitNotifications(context.Background()); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("mismatched owner: %v", err)
	}
	if len(notifier.messages) != 0 || len(store.queries) != 0 {
		t.Fatal("another user's expenses were read or a notification was sent")
	}
}

func TestLimitStatusUsesApplicationTimezoneAndCanonicalRubles(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	location := time.FixedZone("UTC+4", 4*60*60)
	s := New(repo, location)
	s.now = func() time.Time { return time.Date(2026, 10, 31, 21, 0, 0, 0, time.UTC) }
	if err := s.SetCategoryLimit(ctx, domain.CategoryLimit{UserID: 1, Category: domain.Food, Amount: 100000}); err != nil {
		t.Fatal(err)
	}
	for _, input := range []domain.CreateExpense{{UserID: 1, Amount: 80000, Category: domain.Food, SpentAt: s.limitMonth(), Source: &domain.OperationSource{Amount: 2500, Currency: "GEL"}}, {UserID: 1, Amount: 999999, Category: domain.Food, SpentAt: s.limitMonth().AddDate(0, 0, -1)}} {
		if _, err := repo.CreateExpense(ctx, input); err != nil {
			t.Fatal(err)
		}
	}
	status, err := s.CategoryLimitStatuses(ctx, 1)
	if err != nil || status.Month.String() != "2026-11-01" || len(status.Items) != 1 || status.Items[0].Spent != 80000 || status.Items[0].Remaining != 20000 || status.Items[0].Level != 80 {
		t.Fatalf("status=%+v err=%v", status, err)
	}
}
