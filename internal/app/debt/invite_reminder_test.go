package debt

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestReminderGoesOnlyToInviteeOfOwnPendingDebtAndNotTooOften(t *testing.T) {
	ctx := context.Background()
	s, notifier := linkedService(t)
	start := time.Now()
	s.now = func() time.Time { return start }
	d, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 22400})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.InviteUser(ctx, d.ID, lender, borrower); err != nil {
		t.Fatal(err)
	}
	notifier.sent = nil
	if _, next, err := s.RemindInvite(ctx, d.ID, lender); !errors.Is(err, ErrReminderTooSoon) || !next.Equal(start.Add(InviteReminderEvery)) {
		t.Fatalf("reminder right after sending: next = %v, err = %v", next, err)
	}
	if _, _, err := s.RemindInvite(ctx, d.ID, borrower); err == nil || len(notifier.sent) != 0 {
		t.Fatalf("invitee reminded himself: %v", err)
	}
	if _, _, err := s.RemindInvite(ctx, d.ID, stranger); err == nil {
		t.Fatal("stranger reminded someone else's debt")
	}
	s.now = func() time.Time { return start.Add(InviteReminderEvery + time.Minute) }
	if _, _, err := s.RemindInvite(ctx, d.ID, lender); err != nil {
		t.Fatal(err)
	}
	event := notifier.last(t, borrower, domain.DebtInvited)
	if len(notifier.sent) != 1 || event.Debt.ID != d.ID || event.Debt.Direction != domain.IOwe {
		t.Fatalf("reminder = %+v", notifier.sent)
	}
	if _, _, err := s.RemindInvite(ctx, d.ID, lender); !errors.Is(err, ErrReminderTooSoon) || len(notifier.sent) != 1 {
		t.Fatalf("second reminder in a row: %v, sent %d", err, len(notifier.sent))
	}
	if _, err := s.Accept(ctx, d.ID, borrower, false); err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return start.Add(3 * InviteReminderEvery) }
	if _, _, err := s.RemindInvite(ctx, d.ID, lender); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("confirmed debt was reminded: %v", err)
	}
}
