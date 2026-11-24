package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/receipt"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestReceiptRemindersClaimOnlyEligibleMembersAndOwnerOnce(t *testing.T) {
	store := analyticsDatabase(t)
	ids := analyticsUsers(t, store, 5)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s := receipt.New(store)
	draft, err := s.Create(ctx, ids[0], domain.ReceiptInput{Total: 1000, Currency: "RUB"})
	if err != nil {
		t.Fatal(err)
	}
	view, err := s.StartCollaboration(ctx, draft.ID, ids[0], draft.Revision, domain.ReceiptModeAmounts)
	if err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"Молчит", "Ответил", "Без приглашения", "Недавнее приглашение"} {
		view, err = s.AddCollaborationParticipant(ctx, draft.ID, ids[0], view.Revision, ids[i+1], name)
		if err != nil {
			t.Fatal(err)
		}
	}
	view, err = s.PublishCollaboration(ctx, draft.ID, ids[0], view.Revision)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{ids[1], ids[2]} {
		if err := s.RecordInvitationDelivery(ctx, draft.ID, ids[0], id, true); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.SubmitCollaboration(ctx, draft.ID, ids[2], 1, nil, new(domain.Money)); err != nil {
		t.Fatal(err)
	}

	claim := func(now time.Time) map[int64]bool {
		t.Helper()
		result := map[int64]bool{}
		for {
			reminder, found, err := store.ClaimReceiptReminder(ctx, now, now.Add(-24*time.Hour), now.Add(24*time.Hour))
			if err != nil {
				t.Fatal(err)
			}
			if !found {
				return result
			}
			if reminder.ReceiptID != draft.ID || reminder.OwnerID != ids[0] || reminder.Generation != view.CallbackVersion || result[reminder.UserID] {
				t.Fatalf("неверное напоминание: %+v", reminder)
			}
			result[reminder.UserID] = true
		}
	}

	for _, id := range ids {
		if err := store.SetNotificationZone(ctx, id, "UTC"); err != nil {
			t.Fatal(err)
		}
	}
	if got := claim(time.Now()); len(got) != 0 {
		t.Fatalf("напоминание отправилось раньше срока: %v", got)
	}
	if err := store.SetNotificationZone(ctx, ids[1], ""); err != nil {
		t.Fatal(err)
	}
	if got := claim(time.Now().Add(25 * time.Hour)); len(got) != 0 {
		t.Fatalf("opted out: %v", got)
	}
	if err := store.SetNotificationZone(ctx, ids[1], "UTC"); err != nil {
		t.Fatal(err)
	}
	if got := claim(time.Now().Add(25 * time.Hour)); len(got) != 1 || !got[ids[1]] {
		t.Fatalf("напоминание ушло постороннему или не ушло молчащему: %v", got)
	}
	reminder := domain.ReceiptReminder{ReceiptID: draft.ID, OwnerID: ids[0], UserID: ids[4], Generation: view.CallbackVersion}
	if err := store.RecordReceiptReminderInvitation(ctx, reminder, view.ExpiresAt.Add(-13*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := claim(view.ExpiresAt.Add(-12 * time.Hour)); len(got) != 1 || !got[ids[0]] {
		t.Fatalf("напоминание за сутки должно уйти только плательщику: %v", got)
	}
	if got := claim(view.ExpiresAt.Add(-time.Hour)); len(got) != 0 {
		t.Fatalf("напоминание повторилось: %v", got)
	}
}
