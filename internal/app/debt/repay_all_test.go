package debt

import (
	"context"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

// sharedDebt — подтверждённый долг: debtor должен creditor, записал его creditor.
func sharedDebt(t *testing.T, ctx context.Context, s *Service, repo *memory.Repository, creditor, debtor int64, amount domain.Money, day int) domain.Debt {
	t.Helper()
	d, err := s.Create(ctx, domain.CreateDebt{UserID: creditor, Direction: domain.OwedToMe, Counterparty: "Володя", Amount: amount, LentAt: time.Date(2026, 10, day, 0, 0, 0, 0, time.UTC), SamePerson: samePerson(false), AllowDuplicate: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.SetDebtInvite(ctx, d.ID, creditor, domain.DebtInvite{InviteeID: &debtor}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.AcceptDebtInvite(ctx, d.ID, debtor, false); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestRepayAllGoesFromOldestDebt(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	notifier := &recordingNotifier{}
	s := New(repo, time.UTC).WithNotifier(notifier)
	newest := sharedDebt(t, ctx, s, repo, 1, 2, 900, 20)
	oldest := sharedDebt(t, ctx, s, repo, 1, 2, 645, 10)
	middle := sharedDebt(t, ctx, s, repo, 1, 2, 1110, 15)
	other := sharedDebt(t, ctx, s, repo, 1, 3, 500, 1)

	if _, err := s.RepayAll(ctx, domain.RepayAll{UserID: 1, DebtID: newest.ID, Amount: 2656}); err == nil {
		t.Fatal("overpayment accepted")
	}
	result, err := s.RepayAll(ctx, domain.RepayAll{UserID: 1, DebtID: newest.ID, Amount: 2000})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Payments) != 3 || result.Left != 655 || result.AwaitingConfirmation {
		t.Fatalf("result = %+v", result)
	}
	want := map[int64]domain.Money{oldest.ID: 645, middle.ID: 1110, newest.ID: 245}
	for _, payment := range result.Payments {
		if want[payment.DebtID] != payment.Amount || !payment.Confirmed {
			t.Fatalf("payment %+v; want %d on debt %d", payment, want[payment.DebtID], payment.DebtID)
		}
	}
	event := notifier.last(t, 2, domain.PaymentAdded)
	if len(event.Parts) != 3 || len(notifier.sent) != 1 {
		t.Fatalf("debtor got %d messages, parts %d", len(notifier.sent), len(event.Parts))
	}
	if left, err := s.Get(ctx, other.ID, 1); err != nil || left.Remaining != 500 {
		t.Fatalf("another person's debt changed: %+v, err = %v", left, err)
	}
	rest, err := s.RepayAll(ctx, domain.RepayAll{UserID: 1, DebtID: oldest.ID})
	if err != nil || rest.Amount != 655 || rest.Left != 0 || len(rest.Payments) != 1 {
		t.Fatalf("rest = %+v, err = %v", rest, err)
	}
}

func TestDebtorRepaysAllAndCreditorConfirmsOnce(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	notifier := &recordingNotifier{}
	s := New(repo, time.UTC).WithNotifier(notifier)
	first := sharedDebt(t, ctx, s, repo, 1, 2, 645, 10)
	sharedDebt(t, ctx, s, repo, 1, 2, 1110, 15)
	sharedDebt(t, ctx, s, repo, 1, 3, 500, 12)

	result, err := s.RepayAll(ctx, domain.RepayAll{UserID: 2, DebtID: first.ID, Amount: 1755})
	if err != nil {
		t.Fatal(err)
	}
	if !result.AwaitingConfirmation || len(result.Payments) != 2 {
		t.Fatalf("result = %+v", result)
	}
	if event := notifier.last(t, 1, domain.PaymentProposed); len(event.Parts) != 2 {
		t.Fatalf("creditor card parts = %d", len(event.Parts))
	}
	ids := []int64{result.Payments[0].ID, result.Payments[1].ID}
	if _, err := s.ConfirmPayments(ctx, ids, 2); err == nil {
		t.Fatal("debtor confirmed own payments")
	}
	sent := len(notifier.sent)
	confirmed, err := s.ConfirmPayments(ctx, ids, 1)
	if err != nil || len(confirmed) != 2 {
		t.Fatalf("confirmed = %+v, err = %v", confirmed, err)
	}
	if len(notifier.sent) != sent+1 || len(notifier.last(t, 2, domain.PaymentConfirmed).Parts) != 2 {
		t.Fatal("debtor must get one message about both payments")
	}
	list, err := s.List(ctx, domain.DebtFilter{UserID: 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range list.Items {
		if d.Other(1) == 2 && d.Remaining != 0 {
			t.Fatalf("debt not closed: %+v", d)
		}
	}
	if _, err := s.ConfirmPayments(ctx, ids, 1); err == nil {
		t.Fatal("payments confirmed twice")
	}
}

func TestRejectPaymentsKeepsDebts(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	s := New(repo, time.UTC).WithNotifier(&recordingNotifier{})
	first := sharedDebt(t, ctx, s, repo, 1, 2, 645, 10)
	sharedDebt(t, ctx, s, repo, 1, 2, 1110, 15)
	result, err := s.RepayAll(ctx, domain.RepayAll{UserID: 2, DebtID: first.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RejectPayments(ctx, []int64{result.Payments[0].ID, result.Payments[1].ID}, 1); err != nil {
		t.Fatal(err)
	}
	if again, err := s.RepayAll(ctx, domain.RepayAll{UserID: 2, DebtID: first.ID}); err != nil || again.Amount != 1755 {
		t.Fatalf("after reject = %+v, err = %v", again, err)
	}
}

func TestBatchPaymentsMustBeFromOnePerson(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	s := New(repo, time.UTC)
	a := sharedDebt(t, ctx, s, repo, 1, 2, 645, 10)
	b := sharedDebt(t, ctx, s, repo, 1, 3, 500, 12)
	pa, err := s.RepayAll(ctx, domain.RepayAll{UserID: 2, DebtID: a.ID})
	if err != nil {
		t.Fatal(err)
	}
	pb, err := s.RepayAll(ctx, domain.RepayAll{UserID: 3, DebtID: b.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConfirmPayments(ctx, []int64{pa.Payments[0].ID, pb.Payments[0].ID}, 1); err == nil {
		t.Fatal("payments from two people confirmed with one button")
	}
	if _, err := s.ConfirmPayments(ctx, nil, 1); err == nil {
		t.Fatal("empty batch accepted")
	}
}
