package budget

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type fakeWeeklyNotifier struct {
	sent      []domain.WeeklyDigest
	reminders []int64
	entryErr  error
}

func (f *fakeWeeklyNotifier) NotifyWeeklyDigest(_ context.Context, d domain.WeeklyDigest) error {
	f.sent = append(f.sent, d)
	return nil
}

func (f *fakeWeeklyNotifier) NotifyEntryReminder(_ context.Context, userID int64) error {
	f.reminders = append(f.reminders, userID)
	return f.entryErr
}

func TestEntryReminderRetriesTransientDeliveryErrors(t *testing.T) {
	for _, tc := range []struct {
		name    string
		failure error
		retries int
	}{
		{"timeout", context.DeadlineExceeded, 1},
		{"blocked bot", domain.ErrUnreachable, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			repo := memory.New()
			notifier := &fakeWeeklyNotifier{entryErr: tc.failure}
			svc := New(repo, time.UTC).WithWeeklyDigest(repo, notifier, nil, nil)
			now := time.Date(2026, 11, 15, 20, 0, 0, 0, time.UTC)
			svc.now = func() time.Time { return now }
			if err := repo.UpsertUser(ctx, 1, "User"); err != nil {
				t.Fatal(err)
			}
			if err := svc.SetNotificationZone(ctx, 1, "UTC"); err != nil {
				t.Fatal(err)
			}
			_, err := svc.SendEntryReminders(ctx)
			if tc.retries > 0 && !errors.Is(err, tc.failure) || tc.retries == 0 && err != nil {
				t.Fatalf("delivery error = %v", err)
			}
			notifier.entryErr = nil
			now = now.Add(10 * time.Minute)
			if sent, err := svc.SendEntryReminders(ctx); err != nil || sent != tc.retries || len(notifier.reminders) != 1+tc.retries {
				t.Fatalf("retry = %d, attempts = %d, err = %v", sent, len(notifier.reminders), err)
			}
			if sent, err := svc.SendEntryReminders(ctx); err != nil || sent != 0 {
				t.Fatalf("another retry = %d, err = %v", sent, err)
			}
		})
	}
}

func TestEntryRemindersUseChosenTimezoneAndSkipUsersWithEntries(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	notifier := &fakeWeeklyNotifier{}
	svc := New(repo, time.UTC).WithWeeklyDigest(repo, notifier, nil, nil)
	now := time.Date(2026, 11, 14, 15, 59, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }
	for _, user := range []struct {
		id   int64
		zone string
	}{
		{1, "Asia/Tbilisi"},
		{2, "Europe/Moscow"},
		{3, "Asia/Tbilisi"},
		{4, "Asia/Tbilisi"},
		{5, ""},
	} {
		if err := repo.UpsertUser(ctx, user.id, "User"); err != nil {
			t.Fatal(err)
		}
		if err := svc.SetNotificationZone(ctx, user.id, user.zone); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.Create(ctx, domain.CreateExpense{UserID: 3, Amount: 100_00, Category: domain.Food, SpentAt: svc.Today()}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateIncome(ctx, domain.CreateIncome{UserID: 4, Amount: 100_00, Category: domain.Salary, ReceivedAt: svc.Today()}); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		advance time.Duration
		sent    int
	}{
		{0, 0},
		{time.Minute, 1},
		{10 * time.Minute, 0},
		{50 * time.Minute, 1},
	} {
		now = now.Add(step.advance)
		if sent, err := svc.SendEntryReminders(ctx); err != nil || sent != step.sent {
			t.Fatalf("at %v: sent=%d want=%d err=%v", now, sent, step.sent, err)
		}
	}
	if !slices.Equal(notifier.reminders, []int64{1, 2}) {
		t.Fatalf("unexpected reminder recipients: %v", notifier.reminders)
	}
}

type fakeWeeklyReceipts struct {
	byUser map[int64][]domain.ReceiptCollaborationView
}

func (f fakeWeeklyReceipts) ListCollaborations(_ context.Context, userID int64) ([]domain.ReceiptCollaborationView, error) {
	return f.byUser[userID], nil
}

type fakeWeeklyCredits struct {
	byUser map[int64][]domain.Credit
}

func (f fakeWeeklyCredits) List(_ context.Context, userID int64, _ bool) ([]domain.Credit, error) {
	return f.byUser[userID], nil
}

func TestWeeklyDigestRequiresOptInAndSkipsUsersWithoutExpenses(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	sunday := time.Date(2026, 11, 15, 18, 30, 0, 0, time.UTC)
	sundayDay := time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)
	notifier := &fakeWeeklyNotifier{}
	receipts := fakeWeeklyReceipts{
		byUser: map[int64][]domain.ReceiptCollaborationView{
			10: {{
				ReceiptID: "0123456789abcdef0123456789abcdef",
				State:     domain.ReceiptStateCollecting,
				Owner:     false,
				SelfSlot:  1,
				Input:     domain.ReceiptInput{Currency: "RUB", Date: domain.Date{Time: sundayDay}},
				Total:     3000,
				Participants: []domain.ReceiptParticipantView{
					{Name: "Плательщик", Status: domain.ReceiptParticipantSubmitted},
					{Name: "Гость", Status: domain.ReceiptParticipantPending},
				},
			}},
		},
	}
	credits := fakeWeeklyCredits{
		byUser: map[int64][]domain.Credit{
			10: {{ID: 1, UserID: 10, Name: "Ипотека", Amount: 35000_00, DueDay: 20, Active: true}},
			20: {{ID: 2, UserID: 20, Name: "Автокредит", Amount: 18000_00, DueDay: 18, Active: true}},
		},
	}

	svc := New(repo, time.UTC).WithWeeklyDigest(repo, notifier, receipts, credits)
	svc.now = func() time.Time { return sunday }

	for _, id := range []int64{10, 20, 30, 40} {
		if err := repo.UpsertUser(ctx, id, "User"); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := svc.Create(ctx, domain.CreateExpense{
		UserID: 10, Amount: 1200_00, Category: domain.Cafes, Comment: "ужин", SpentAt: sundayDay.AddDate(0, 0, -2),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, domain.CreateExpense{
		UserID: 10, Amount: 450_00, Category: domain.Food, Comment: "молоко", SpentAt: sundayDay.AddDate(0, 0, -1),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, domain.CreateExpense{
		UserID: 10, Amount: 2100_00, Category: domain.Food, Comment: "прошлая неделя", SpentAt: sundayDay.AddDate(0, 0, -9),
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := svc.Create(ctx, domain.CreateExpense{
		UserID: 20, Amount: 800_00, Category: domain.Transport, Comment: "такси", SpentAt: sundayDay,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, domain.CreateExpense{
		UserID: 20, Amount: 399_00, Category: domain.Subscriptions, Comment: "Яндекс Плюс", SpentAt: sundayDay.AddDate(0, 0, -14),
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := svc.Create(ctx, domain.CreateExpense{
		UserID: 30, Amount: 5000_00, Category: domain.Food, Comment: "давно", SpentAt: sundayDay.AddDate(0, 0, -10),
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := svc.Create(ctx, domain.CreateExpense{
		UserID: 40, Amount: 900_00, Category: domain.Food, Comment: "обед", SpentAt: sundayDay,
	}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{10, 20, 30} {
		if err := svc.SetNotificationZone(ctx, id, "UTC"); err != nil {
			t.Fatal(err)
		}
	}

	if _, ok, err := svc.WeeklyDigest(ctx, 30); err != nil || ok {
		t.Fatalf("user 30 with no weekly expenses should return ok=false, got ok=%v err=%v", ok, err)
	}

	sent, err := svc.SendWeeklyDigests(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if sent != 2 || len(notifier.sent) != 2 {
		t.Fatalf("expected 2 digests sent (users 10 and 20), got sent=%d len=%d: %+v", sent, len(notifier.sent), notifier.sent)
	}

	d10 := notifier.sent[0]
	if d10.UserID != 10 || d10.Spent != 1650_00 || d10.ExpenseCount != 2 || d10.DailyAverage != 1650_00/7 || d10.TopCategory != domain.Cafes || d10.TopAmount != 1200_00 || d10.PrevWeekSpent != 2100_00 {
		t.Fatalf("unexpected digest for user 10: %+v", d10)
	}
	if !slices.Equal(d10.Categories, []domain.CategoryAmount{
		{Category: string(domain.Cafes), Amount: 1200_00},
		{Category: string(domain.Food), Amount: 450_00},
	}) {
		t.Fatalf("unexpected categories for user 10: %+v", d10.Categories)
	}
	if d10.ActionKind != "receipt" || d10.ActionReceiptID != "0123456789abcdef0123456789abcdef" || !strings.HasPrefix(d10.ActionText, "Чек · 30 ₽ · 15.11.2026") {
		t.Fatalf("expected open receipt action for user 10, got %+v", d10)
	}

	d20 := notifier.sent[1]
	if d20.UserID != 20 || d20.Spent != 800_00 || d20.ExpenseCount != 1 || d20.PrevWeekSpent != 0 || d20.SubscriptionsSpent != 399_00 || d20.SubscriptionsCount != 1 {
		t.Fatalf("unexpected digest for user 20: %+v", d20)
	}
	if d20.ActionKind != "credit" || !strings.Contains(d20.ActionText, "Автокредит") || !strings.Contains(d20.ActionText, "через 3 дн.") {
		t.Fatalf("expected 3-day advance credit action for user 20, got %+v", d20)
	}

	sentAgain, err := svc.SendWeeklyDigests(ctx)
	if err != nil || sentAgain != 0 || len(notifier.sent) != 2 {
		t.Fatalf("expected idempotent second run, got sent=%d err=%v", sentAgain, err)
	}
}

func TestWeeklyDigestUsesInputCurrency(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	day := func(d int) time.Time { return time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC) }
	for _, in := range []domain.CreateExpense{
		{UserID: 1, Amount: 60_00, Category: domain.Food, SpentAt: day(9), Source: &domain.OperationSource{Amount: 3_00, Currency: "GEL"}},
		{UserID: 1, Amount: 30_00, Category: domain.Transport, SpentAt: day(10)},
		{UserID: 1, Amount: 80_00, Category: domain.Subscriptions, SpentAt: day(2)},
		{UserID: 2, Amount: 999_00, Category: domain.Food, SpentAt: day(10)},
	} {
		if _, err := repo.CreateExpense(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name, input, currency string
		rates                 Rates
		spent, prior, top     domain.Money
	}{
		{"лари", "GEL", "GEL", displayRates{}, 4_00, 2_00, 3_00},
		{"рубли", "RUB", "", nil, 90_00, 80_00, 60_00},
		{"нет курса", "GEL", "", nil, 90_00, 80_00, 60_00},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := New(repo, time.UTC).WithInputCurrency(fakeInputCurrencies{1: {Code: tc.input}})
			s.now = func() time.Time { return day(15) }
			if tc.rates != nil {
				s.WithRates(tc.rates)
			}
			digest, ok, err := s.WeeklyDigest(ctx, 1)
			if err != nil || !ok || digest.Currency != tc.currency || digest.Spent != tc.spent ||
				digest.PrevWeekSpent != tc.prior || digest.SubscriptionsSpent != tc.prior ||
				digest.TopAmount != tc.top || digest.TopCategory != domain.Food ||
				digest.ExpenseCount != 2 || digest.DailyAverage != tc.spent/7 {
				t.Fatalf("digest=%+v ok=%v err=%v", digest, ok, err)
			}
		})
	}
}

type entryWindowStore struct {
	*memory.Repository
	from, to time.Time
}

func (s *entryWindowStore) ClaimEntryReminder(ctx context.Context, userID int64, zone string, day, from, to time.Time) (bool, error) {
	s.from, s.to = from, to
	return s.Repository.ClaimEntryReminder(ctx, userID, zone, day, from, to)
}

func TestEntryReminderChecksRecordsMadeDuringLocalDay(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	store := &entryWindowStore{Repository: repo}
	svc := New(repo, time.UTC).WithWeeklyDigest(store, &fakeWeeklyNotifier{}, nil, nil)
	svc.now = func() time.Time { return time.Date(2026, 11, 15, 1, 0, 0, 0, time.UTC) }
	if err := repo.UpsertUser(ctx, 1, "User"); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetNotificationZone(ctx, 1, "America/New_York"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SendEntryReminders(ctx); err != nil {
		t.Fatal(err)
	}
	newYork, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	if from := time.Date(2026, 11, 14, 0, 0, 0, 0, newYork); !store.from.Equal(from) || !store.to.Equal(from.AddDate(0, 0, 1)) {
		t.Fatalf("local day window = %v..%v", store.from, store.to)
	}
}

func TestRememberAndPreserveNotificationZoneAcrossToggle(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	notifier := &fakeWeeklyNotifier{}
	moscow, err := time.LoadLocation("Europe/Moscow")
	if err != nil {
		t.Fatal(err)
	}
	svc := New(repo, moscow).WithWeeklyDigest(repo, notifier, nil, nil)
	svc.now = func() time.Time { return time.Date(2026, 11, 16, 13, 0, 0, 0, time.UTC) }
	if err := repo.UpsertUser(ctx, 1, "User"); err != nil {
		t.Fatal(err)
	}
	if got, err := svc.EffectiveNotificationZone(ctx, 1); err != nil || got != "Europe/Moscow" {
		t.Fatalf("fallback zone = %q, err = %v", got, err)
	}
	if err := svc.RememberNotificationZone(ctx, 1, "Asia/Tbilisi"); err != nil {
		t.Fatal(err)
	}
	if enabled, err := svc.NotificationsEnabled(ctx, 1); err != nil || enabled {
		t.Fatalf("remembering zone must not enable notifications: enabled=%v err=%v", enabled, err)
	}
	if sent, err := svc.SendEntryReminders(ctx); err != nil || sent != 0 {
		t.Fatalf("disabled user must not receive entry reminder: sent=%d err=%v", sent, err)
	}
	if err := svc.RememberNotificationZone(ctx, 1, "Europe/Berlin"); err != nil {
		t.Fatal(err)
	}
	if got, err := svc.NotificationZone(ctx, 1); err != nil || got != "Asia/Tbilisi" {
		t.Fatalf("existing zone overwritten: got=%q err=%v", got, err)
	}
	if err := svc.SetNotificationZone(ctx, 1, "UTC+7"); err != nil {
		t.Fatal(err)
	}
	if sent, err := svc.SendEntryReminders(ctx); err != nil || sent != 1 {
		t.Fatalf("expected reminder at 20:00 UTC+7, got sent=%d err=%v", sent, err)
	}
	if err := svc.SetNotificationZone(ctx, 1, ""); err != nil {
		t.Fatal(err)
	}
	if got, err := svc.NotificationZone(ctx, 1); err != nil || got != "UTC+7" {
		t.Fatalf("zone lost after disabling notifications: got=%q err=%v", got, err)
	}
}
