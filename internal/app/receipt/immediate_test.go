package receipt

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/debt"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestEqualPublicationRecordsEveryDebtWithoutRepliesOrPayerReview(t *testing.T) {
	ctx := context.Background()
	in := domain.ReceiptInput{Currency: "RUB", Total: 1001, Items: []domain.ReceiptItem{{ID: "a", Name: "Пицца", Quantity: 2, Amount: 1001}}}
	s, repo, view, _ := sharedWithDebts(t, "equal", in)
	if view.State != "committed" {
		t.Fatalf("state = %q", view.State)
	}
	var others domain.Money
	for _, user := range []int64{2, 3} {
		items := owed(t, repo, user)
		if len(items) != 1 || items[0].Status != domain.DebtConfirmed || items[0].Direction != domain.IOwe || !strings.Contains(items[0].Comment, "Пицца ×2") || !strings.Contains(items[0].Comment, "поровну") {
			t.Fatalf("user %d debts = %+v", user, items)
		}
		others += items[0].Amount
		if theirs, err := s.Collaboration(ctx, view.ReceiptID, user); err != nil || theirs.State != "committed" {
			t.Fatalf("participant view = %+v, err = %v", theirs, err)
		}
	}
	saved, err := s.Get(ctx, view.ReceiptID, 1)
	if err != nil || saved.Result == nil || saved.Result.Expense == nil || saved.Result.Expense.Amount != 334 || others+saved.Result.Expense.Amount != 1001 {
		t.Fatalf("saved = %+v, others = %v, err = %v", saved, others, err)
	}
	firstID := saved.Result.Debts[0].ID
	if repeated, err := s.SplitEqually(ctx, view.ReceiptID, 1, 1); err != nil || len(repeated.Debts) != 2 || repeated.Debts[0].ID != firstID {
		t.Fatalf("retry = %+v, err = %v", repeated, err)
	}
	if items, err := repo.ListDebts(ctx, domain.DebtFilter{UserID: 1}); err != nil || len(items) != 2 {
		t.Fatalf("duplicate debts = %+v, err = %v", items, err)
	}
}

func TestItemDebtAndItsAmountAreVisibleWhileOtherParticipantsHaveNotAnswered(t *testing.T) {
	ctx := context.Background()
	in := domain.ReceiptInput{Currency: "RUB", Total: 6000, Items: []domain.ReceiptItem{{ID: "a", Name: "Лахмаджун", Quantity: 4, Amount: 4800}, {ID: "b", Name: "Чай", Amount: 1200}}}
	s, repo, view, _ := sharedWithDebts(t, "items", in)
	mine, err := s.SubmitCollaboration(ctx, view.ReceiptID, 2, 1, []string{"a"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if mine.Participants[mine.SelfSlot].Amount == nil || *mine.Participants[mine.SelfSlot].Amount != 4800 {
		t.Fatalf("recorded share missing from view: %+v", mine)
	}
	owner, err := s.Collaboration(ctx, view.ReceiptID, 1)
	if err != nil || owner.Participants[0].Status != "pending" {
		t.Fatalf("owner = %+v, err = %v", owner, err)
	}
	items := owed(t, repo, 2)
	if len(items) != 1 || items[0].Amount != 4800 || !strings.Contains(items[0].Comment, "Лахмаджун ×4 48.00") || strings.Contains(items[0].Comment, "Чай") || len(owed(t, repo, 3)) != 0 {
		t.Fatalf("immediate debt = %+v", items)
	}
	if _, err := s.SubmitCollaboration(ctx, view.ReceiptID, 2, 1, []string{"a"}, nil); err != nil {
		t.Fatal(err)
	}
	if repeated := owed(t, repo, 2); len(repeated) != 1 || repeated[0].ID != items[0].ID {
		t.Fatalf("retry duplicated debt: %+v", repeated)
	}
	if snapshot, err := s.FinishCollaboration(ctx, view.ReceiptID, 1, owner.Revision); err != nil || snapshot.State != "collecting" {
		t.Fatalf("partial receipt blocked by pending replies: %+v, err = %v", snapshot, err)
	}
}

func TestExistingReviewIsSavedWhenParticipantOpensItWithoutPayerConfirmation(t *testing.T) {
	ctx := context.Background()
	s, repo, view := collaborativeFixture(t, "items")
	if _, err := s.SubmitCollaboration(ctx, view.ReceiptID, 2, 1, []string{"2"}, nil); err != nil {
		t.Fatal(err)
	}
	draft, err := s.Get(ctx, view.ReceiptID, 1)
	if err != nil {
		t.Fatal(err)
	}
	draft.Input, err = guestInput(draft, true)
	if err != nil {
		t.Fatal(err)
	}
	draft.Collaboration.State = "review"
	if _, err := repo.SaveCollaborationReceipt(ctx, draft, draft.Revision, time.Now()); err != nil {
		t.Fatal(err)
	}
	s.WithShareDebts(debt.New(repo, time.UTC))
	if _, err := s.Collaboration(ctx, view.ReceiptID, 99); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("stranger could open review: %v", err)
	}
	if entries, err := repo.ListDebts(ctx, domain.DebtFilter{UserID: 1}); err != nil || len(entries) != 0 {
		t.Fatalf("stranger changed money: %+v, err = %v", entries, err)
	}
	for i := 0; i < 2; i++ {
		if seen, err := s.Collaboration(ctx, view.ReceiptID, 2); err != nil || seen.State != "committed" {
			t.Fatalf("legacy review still waits for payer: %+v, err = %v", seen, err)
		}
	}
	if items := owed(t, repo, 2); len(items) != 1 || items[0].Amount != 2000 || !strings.Contains(items[0].Comment, "По чеку:") {
		t.Fatalf("saved legacy debt = %+v", items)
	}
}

func TestOwnAmountDebtIncludesReceiptItemsWhenPresent(t *testing.T) {
	ctx := context.Background()
	in := domain.ReceiptInput{Currency: "RUB", Total: 6000, Items: []domain.ReceiptItem{{ID: "a", Name: "Лахмаджун", Quantity: 4, Amount: 4800}, {ID: "b", Name: "Чай", Amount: 1200}}}
	s, repo, view, _ := sharedWithDebts(t, "amounts", in)
	amount := domain.Money(2000)
	if _, err := s.SubmitCollaboration(ctx, view.ReceiptID, 2, 1, nil, &amount); err != nil {
		t.Fatal(err)
	}
	items := owed(t, repo, 2)
	if len(items) != 1 || items[0].Amount != 2000 || !strings.Contains(items[0].Comment, "позиции чека: Лахмаджун ×4; Чай") {
		t.Fatalf("receipt context missing: %+v", items)
	}
}

func TestLateAnswerDoesNotRequirePayerReviewAfterAnotherShareWasRepaid(t *testing.T) {
	ctx := context.Background()
	s, repo, view, _ := sharedWithDebts(t, "amounts", domain.ReceiptInput{Currency: "RUB", Total: 5000})
	first := domain.Money(1500)
	if _, err := s.SubmitCollaboration(ctx, view.ReceiptID, 2, 1, nil, &first); err != nil {
		t.Fatal(err)
	}
	entry := owed(t, repo, 2)[0]
	if _, _, err := debt.New(repo, time.UTC).Repay(ctx, domain.CreateDebtPayment{DebtID: entry.ID, UserID: 1, Amount: 500}); err != nil {
		t.Fatal(err)
	}
	last := domain.Money(2000)
	if after, err := s.SubmitCollaboration(ctx, view.ReceiptID, 3, 1, nil, &last); err != nil || after.State != "committed" {
		t.Fatalf("late reply did not finish automatically: %+v, err = %v", after, err)
	}
	saved, err := s.Get(ctx, view.ReceiptID, 1)
	if err != nil || saved.Result == nil || saved.Result.Expense == nil || saved.Result.Expense.Amount != 1500 {
		t.Fatalf("payer share = %+v, err = %v", saved, err)
	}
	if again := owed(t, repo, 2); len(again) != 1 || again[0].ID != entry.ID || again[0].Amount != 1500 || len(again[0].Payments) != 1 {
		t.Fatalf("repayment overwritten: %+v", again)
	}
}
