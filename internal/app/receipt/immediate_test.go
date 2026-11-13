package receipt

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/debt"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestFinalCollaborationShowsEveryShareInReceiptCurrency(t *testing.T) {
	for _, currency := range []string{"RUB", "GEL"} {
		for _, mode := range []string{"items", "equal", "amounts"} {
			t.Run(currency+"/"+mode, func(t *testing.T) {
				ctx := context.Background()
				repo := memory.New()
				s := New(repo).WithRates(fixedRate{}).WithShareDebts(debt.New(repo, time.UTC))
				in := domain.ReceiptInput{
					Currency: currency, Total: 1001, Participants: []string{"Я"},
					Items:    []domain.ReceiptItem{{ID: "a", Name: "Пицца", Amount: 1001}},
					Service:  domain.ReceiptCharge{Amount: 9, Method: domain.ChargeEqual},
					Tip:      domain.ReceiptCharge{Amount: 5, Method: domain.ChargeProportional},
					Discount: domain.ReceiptDiscount{Amount: 3},
				}
				draft, err := s.Create(ctx, 1, in)
				if err != nil {
					t.Fatal(err)
				}
				view, err := s.StartCollaboration(ctx, draft.ID, 1, draft.Revision, mode)
				if err != nil {
					t.Fatal(err)
				}
				for user, name := range []string{"Вася", "Петя"} {
					view, err = s.AddCollaborationParticipant(ctx, draft.ID, 1, view.Revision, int64(user+2), name)
					if err != nil {
						t.Fatal(err)
					}
				}
				view, err = s.PublishCollaboration(ctx, draft.ID, 1, view.Revision)
				if err != nil {
					t.Fatal(err)
				}
				if mode != "equal" {
					for _, user := range []int64{1, 2, 3} {
						var amount *domain.Money
						ids := []string{"a"}
						if mode == "amounts" {
							value := domain.Money(333)
							amount, ids = &value, nil
						}
						if _, err := s.SubmitCollaboration(ctx, draft.ID, user, 1, ids, amount); err != nil {
							t.Fatal(err)
						}
					}
				} else {
					for _, user := range []int64{2, 3} {
						participant, err := s.Collaboration(ctx, draft.ID, user)
						if err != nil {
							t.Fatal(err)
						}
						view, err = s.RespondEqualCollaboration(ctx, draft.ID, user, participant.SelfVersion, true)
						if err != nil {
							t.Fatal(err)
						}
					}
				}
				for _, user := range []int64{1, 2, 3} {
					view, err = s.Collaboration(ctx, draft.ID, user)
					if err != nil || view.State != domain.ReceiptStateCommitted || view.Input.Currency != currency {
						t.Fatalf("view = %+v, err = %v", view, err)
					}
					var sum domain.Money
					for _, person := range view.Participants {
						if person.Amount == nil || person.Comment == "" {
							t.Fatalf("final share missing: %+v", person)
						}
						sum += *person.Amount
					}
					if sum != 1012 || sum != view.Total {
						t.Fatalf("sum = %v, total = %v", sum, view.Total)
					}
				}
				saved, err := s.Get(ctx, draft.ID, 1)
				if err != nil || saved.Result == nil || saved.Result.Expense == nil {
					t.Fatalf("saved = %+v, err = %v", saved, err)
				}
				rate := domain.Price(100_000_000)
				if currency == "GEL" {
					rate = 2_000_000_000
				}
				if want := domain.ConvertAt(*view.Participants[0].Amount, rate); saved.Result.Expense.Amount != want {
					t.Fatalf("payer expense = %v, want %v", saved.Result.Expense.Amount, want)
				}
			})
		}
	}
}

func TestEqualPublicationWaitsForParticipantConsent(t *testing.T) {
	ctx := context.Background()
	in := domain.ReceiptInput{Currency: "RUB", Total: 1001, Items: []domain.ReceiptItem{{ID: "a", Name: "Пицца", Quantity: 2, Amount: 1001}}}
	s, repo, view, _ := sharedWithDebts(t, "equal", in)
	if view.State != domain.ReceiptStateCollecting {
		t.Fatalf("state = %q", view.State)
	}
	if len(owed(t, repo, 2)) != 0 || len(owed(t, repo, 3)) != 0 {
		t.Fatal("equal publication created debts before participant consent")
	}
	for _, user := range []int64{2, 3} {
		participant, err := s.Collaboration(ctx, view.ReceiptID, user)
		if err != nil {
			t.Fatal(err)
		}
		view, err = s.RespondEqualCollaboration(ctx, view.ReceiptID, user, participant.SelfVersion, true)
		if err != nil {
			t.Fatal(err)
		}
	}
	saved, err := s.Get(ctx, view.ReceiptID, 1)
	if err != nil || saved.Result == nil || saved.Result.Expense == nil || saved.Result.Expense.Amount != 334 || saved.Result.Debts[0].Amount+saved.Result.Debts[1].Amount+saved.Result.Expense.Amount != 1001 {
		t.Fatalf("saved = %+v, err = %v", saved, err)
	}
	if repeated, err := s.SplitEqually(ctx, view.ReceiptID, 1, 1); err != nil || repeated.State != domain.ReceiptStateCommitted || repeated.ReceiptID != view.ReceiptID {
		t.Fatalf("retry = %+v, err = %v", repeated, err)
	}
	if items, err := repo.ListDebts(ctx, domain.DebtFilter{UserID: 1}); err != nil || len(items) != 2 {
		t.Fatalf("duplicate debts = %+v, err = %v", items, err)
	}
}

func TestEqualDeclineLeavesDebtUncreatedAndAssignsShareToPayer(t *testing.T) {
	ctx := context.Background()
	s, repo, view, _ := sharedWithDebts(t, "equal", domain.ReceiptInput{Currency: "RUB", Total: 1001})
	if len(owed(t, repo, 2)) != 0 || len(owed(t, repo, 3)) != 0 {
		t.Fatal("equal publication created debts before consent")
	}
	vasya, err := s.Collaboration(ctx, view.ReceiptID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RespondEqualCollaboration(ctx, view.ReceiptID, 2, vasya.SelfVersion, true); err != nil {
		t.Fatal(err)
	}
	petya, err := s.Collaboration(ctx, view.ReceiptID, 3)
	if err != nil {
		t.Fatal(err)
	}
	declined, err := s.RespondEqualCollaboration(ctx, view.ReceiptID, 3, petya.SelfVersion, false)
	if err != nil || declined.State != domain.ReceiptStateCommitted || declined.Participants[declined.SelfSlot].Status != domain.ReceiptParticipantDeclined {
		t.Fatalf("decline = %+v, err = %v", declined, err)
	}
	if items := owed(t, repo, 2); len(items) != 1 || items[0].Amount != 334 {
		t.Fatalf("accepted share = %+v", items)
	}
	if items := owed(t, repo, 3); len(items) != 0 {
		t.Fatalf("declined participant got a debt: %+v", items)
	}
	saved, err := s.Get(ctx, view.ReceiptID, 1)
	if err != nil || saved.Result == nil || saved.Result.Expense == nil || saved.Result.Expense.Amount != 667 {
		t.Fatalf("payer share = %+v, err = %v", saved.Result, err)
	}
	if saved.Result.Expense.Amount+saved.Result.Debts[0].Amount != 1001 {
		t.Fatalf("saved total does not match receipt: %+v", saved.Result)
	}
	if _, err := s.RespondEqualCollaboration(ctx, view.ReceiptID, 3, petya.SelfVersion, true); !errors.Is(err, domain.ErrReceiptStale) {
		t.Fatalf("participant changed a final refusal: %v", err)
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
