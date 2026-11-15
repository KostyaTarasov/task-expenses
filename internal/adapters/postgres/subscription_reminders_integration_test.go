//go:build integration

package postgres

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestSubscriptionReminderPersistence(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	store, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	owner := time.Now().UnixNano()
	other := owner + 1
	for _, userID := range []int64{owner, other} {
		if err := store.UpsertUser(ctx, userID, "Тест подписок"); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if _, err := store.pool.Exec(ctx, "DELETE FROM users WHERE telegram_id=$1", userID); err != nil {
				t.Error(err)
			}
		}()
	}
	when := time.Date(2026, 11, 13, 6, 0, 0, 0, time.UTC)
	due := time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC)
	input := domain.SubscriptionReminder{
		UserID: owner, Name: "Видео", Zone: "Asia/Tbilisi", DueOn: domain.Date{Time: due},
		NotifyAt: when, NotifyUntil: when.Add(14 * time.Hour),
	}
	save := func(key string, input domain.SubscriptionReminder) domain.SubscriptionReminder {
		t.Helper()
		got, err := store.SaveSubscriptionReminder(ctx, key, input)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	video := save("видео", input)
	input.Name = "Музыка"
	music := save("музыка", input)
	input.Name, input.UserID = "Видео", other
	otherVideo := save("видео", input)
	listed, err := store.ListSubscriptionReminders(ctx, owner)
	if err != nil || len(listed) != 2 || listed[0].ID != video.ID || listed[1].ID != music.ID {
		t.Fatalf("unexpected owner list: %+v, %v", listed, err)
	}
	claim := func(userID int64, r domain.SubscriptionReminder, at time.Time, want bool) {
		t.Helper()
		got, err := store.ClaimSubscriptionReminder(ctx, userID, r.ID, r.Version, at, at.Add(time.Minute))
		if err != nil || got != want {
			t.Fatalf("claim %d at %s = %v, %v; want %v", r.ID, at, got, err, want)
		}
	}
	claim(owner, video, when.Add(-time.Second), false)
	claim(owner, video, video.NotifyUntil, false)
	claim(other, video, when, false)
	claim(owner, video, when, false)
	if due, err := store.DueSubscriptionReminders(ctx, when); err != nil || len(due) != 0 {
		t.Fatalf("opted out: reminders=%+v err=%v", due, err)
	}
	if err := store.SetNotificationZone(ctx, owner, "UTC"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetNotificationZone(ctx, other, "UTC"); err != nil {
		t.Fatal(err)
	}
	claim(owner, video, when, true)
	claim(owner, video, when, false)
	if err := store.FinishSubscriptionReminder(ctx, other, video.ID, when.Add(time.Minute), false); err != nil {
		t.Fatal(err)
	}
	claim(owner, video, when, false)
	input.UserID = owner
	editedInput := input
	editedInput.Name = "ВИДЕО"
	edited := save("видео", editedInput)
	if edited.Sent || edited.Version != video.Version+1 {
		t.Fatalf("editing during delivery changed its result: %+v", edited)
	}
	claim(owner, edited, when, false)
	if err := store.FinishSubscriptionReminder(ctx, owner, video.ID, when.Add(time.Minute), false); err != nil {
		t.Fatal(err)
	}
	claim(owner, video, when, false)
	video = save("видео", input)
	retry := when.Add(time.Second)
	claim(owner, video, retry, true)
	if err := store.FinishSubscriptionReminder(ctx, owner, video.ID, retry.Add(time.Minute), true); err != nil {
		t.Fatal(err)
	}
	reminders, err := store.DueSubscriptionReminders(ctx, when)
	if err != nil {
		t.Fatal(err)
	}
	seen := make(map[int64]bool)
	for _, r := range reminders {
		seen[r.ID] = true
	}
	if seen[video.ID] || !seen[music.ID] || !seen[otherVideo.ID] {
		t.Fatalf("unexpected due reminders: %+v", reminders)
	}
	claim(owner, music, when, true)
	claim(owner, music, when.Add(time.Second), false)
	resumed := when.Add(time.Minute)
	claim(owner, music, resumed, true)
	if err := store.FinishSubscriptionReminder(ctx, owner, music.ID, resumed, false); err != nil {
		t.Fatal(err)
	}
	claim(owner, music, resumed, false)
	same := save("видео", input)
	if !same.Sent || same.Version != video.Version {
		t.Fatalf("repeat changed reminder: %+v", same)
	}
	next := input
	next.DueOn.Time, next.NotifyAt, next.NotifyUntil = due.AddDate(0, 0, 1), when.Add(24*time.Hour), input.NotifyUntil.Add(24*time.Hour)
	changed := save("видео", next)
	if changed.ID != video.ID || changed.Version != video.Version+1 || changed.Sent {
		t.Fatalf("new next date did not rearm reminder: %+v", changed)
	}
	restored := save("видео", input)
	if !restored.Sent {
		t.Fatalf("editing back to already sent date rearmed reminder: %+v", restored)
	}
	claim(owner, restored, when, false)
	deletes := []struct {
		userID int64
		r      domain.SubscriptionReminder
		want   bool
	}{
		{other, restored, false},
		{owner, video, false},
		{owner, restored, true},
	}
	for _, attempt := range deletes {
		got, err := store.DeleteSubscriptionReminder(ctx, attempt.userID, attempt.r.ID, attempt.r.Version)
		if err != nil || got != attempt.want {
			t.Fatalf("delete %d = %v, %v; want %v", attempt.r.ID, got, err, attempt.want)
		}
	}
	if _, err := store.pool.Exec(ctx, "DELETE FROM users WHERE telegram_id=$1", owner); err != nil {
		t.Fatal(err)
	}
	listed, err = store.ListSubscriptionReminders(ctx, owner)
	if err != nil || len(listed) != 0 {
		t.Fatalf("owner data remained after deletion: %+v, %v", listed, err)
	}
}
