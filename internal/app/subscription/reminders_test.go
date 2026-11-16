package subscription

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type reminderRepo struct {
	saved    domain.SubscriptionReminder
	key      string
	due      []domain.SubscriptionReminder
	claimed  map[int64]bool
	stale    int64
	claimErr error
}

func (r *reminderRepo) SaveSubscriptionReminder(_ context.Context, key string, reminder domain.SubscriptionReminder) (domain.SubscriptionReminder, error) {
	r.key, r.saved = key, reminder
	return reminder, nil
}

func (*reminderRepo) ListSubscriptionReminders(context.Context, int64) ([]domain.SubscriptionReminder, error) {
	return nil, nil
}

func (*reminderRepo) DeleteSubscriptionReminder(context.Context, int64, int64, int64) (bool, error) {
	return false, nil
}

func (r *reminderRepo) DueSubscriptionReminders(context.Context, time.Time) ([]domain.SubscriptionReminder, error) {
	return r.due, nil
}

func (r *reminderRepo) ClaimSubscriptionReminder(_ context.Context, _, id, _ int64, _, _ time.Time) (bool, error) {
	if r.claimErr != nil {
		return false, r.claimErr
	}
	if id == r.stale || r.claimed[id] {
		return false, nil
	}
	r.claimed[id] = true
	return true, nil
}

func (r *reminderRepo) FinishSubscriptionReminder(_ context.Context, _, id int64, _ time.Time, done bool) error {
	if !done {
		delete(r.claimed, id)
	}
	return nil
}

type reminderNotifier struct {
	recipients []int64
	err        error
}

func (n *reminderNotifier) NotifySubscriptionReminder(_ context.Context, reminder domain.SubscriptionReminder) error {
	n.recipients = append(n.recipients, reminder.UserID)
	return n.err
}

func TestSaveSchedulesOnPreviousCalendarDay(t *testing.T) {
	now := time.Date(2026, 10, 31, 7, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name     string
		date     string
		zone     string
		wantTime string
	}{
		{"new month", "2026-11-01", "Asia/Tbilisi", "2026-10-31T06:00:00Z"},
		{"fixed utc offset", "2026-11-01", "UTC+7", "2026-10-31T03:00:00Z"},
		{"day before daylight-saving transition", "2026-11-02", "America/New_York", "2026-11-01T15:00:00Z"},
		{"day after daylight-saving transition", "2026-11-01", "America/New_York", "2026-10-31T14:00:00Z"},
		{"unknown zone", "2026-11-01", "Moon/Base", ""},
		{"server-local zone", "2026-11-01", "Local", ""},
		{"local date already started", "2026-10-31", "Asia/Tbilisi", ""},
		{"invalid date", "2026-11-31", "Asia/Tbilisi", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &reminderRepo{}
			service := New(repo)
			service.now = func() time.Time { return now }
			r, err := service.Save(t.Context(), 9, "  Видео   Плюс ", tc.date, tc.zone)
			if tc.wantTime == "" {
				if !errors.Is(err, domain.ErrValidation) || repo.key != "" {
					t.Fatalf("invalid input reached store: %v, %+v", err, repo.saved)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if r.Name != "Видео Плюс" || repo.key != "видео плюс" || r.DueOn.String() != tc.date ||
				r.NotifyAt.UTC().Format(time.RFC3339) != tc.wantTime || r.NotifyUntil.In(r.NotifyAt.Location()).Format(time.DateTime) != tc.date+" 00:00:00" {
				t.Fatalf("unexpected schedule: %+v (key %q)", r, repo.key)
			}
		})
	}
}

func TestSendReminderClaimsOnceAndSkipsStaleState(t *testing.T) {
	for _, tc := range []struct {
		name      string
		sendErr   error
		claimErr  error
		wantErr   error
		wantRetry error
		want      []int64
	}{
		{"success", nil, nil, nil, nil, []int64{7, 8}},
		{"telegram request failed is retried", context.DeadlineExceeded, nil, context.DeadlineExceeded, context.DeadlineExceeded, []int64{7, 8, 7, 8}},
		{"telegram user blocked bot", domain.ErrUnreachable, nil, nil, nil, []int64{7, 8}},
		{"claim failed", nil, context.DeadlineExceeded, context.DeadlineExceeded, context.DeadlineExceeded, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &reminderRepo{
				due:     []domain.SubscriptionReminder{{ID: 1, UserID: 7}, {ID: 2, UserID: 8}, {ID: 3, UserID: 9}},
				stale:   3,
				claimed: make(map[int64]bool),
			}
			repo.claimErr = tc.claimErr
			service := New(repo)
			notifier := &reminderNotifier{err: tc.sendErr}
			for i := 0; i < 2; i++ {
				wantErr := tc.wantErr
				if i > 0 {
					wantErr = tc.wantRetry
				}
				if err := service.SendReminders(t.Context(), notifier); !errors.Is(err, wantErr) {
					t.Fatalf("run %d: error %v, want %v", i, err, wantErr)
				}
			}
			if !reflect.DeepEqual(notifier.recipients, tc.want) {
				t.Fatalf("recipients %v, want %v", notifier.recipients, tc.want)
			}
		})
	}
}
