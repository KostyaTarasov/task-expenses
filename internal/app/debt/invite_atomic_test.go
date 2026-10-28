package debt

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type interceptInviteRepo struct {
	Repository
	before func()
}

func (r *interceptInviteRepo) SetDebtInvite(ctx context.Context, id, userID int64, in domain.DebtInvite) (domain.Debt, error) {
	r.before()
	return r.Repository.SetDebtInvite(ctx, id, userID, in)
}

func TestReceiptInviteRejectsChangesAtAtomicWriteBoundary(t *testing.T) {
	ctx := context.Background()
	for _, kind := range []string{"amount", "name", "comment", "recipient"} {
		t.Run(kind, func(t *testing.T) {
			s, notifier := linkedService(t)
			d, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: "Самвел", Amount: 1000})
			if err != nil {
				t.Fatal(err)
			}
			base := s.repo
			s.repo = &interceptInviteRepo{Repository: base, before: func() {
				switch kind {
				case "recipient":
					target := stranger
					_, err = base.SetDebtInvite(ctx, d.ID, lender, domain.DebtInvite{InviteeID: &target})
				default:
					update := domain.UpdateDebt{}
					amount := domain.Money(2000)
					name, comment := "Володя", "Новые условия"
					if kind == "amount" {
						update.Amount = &amount
					}
					if kind == "name" {
						update.Counterparty = &name
					}
					if kind == "comment" {
						update.Comment = &comment
					}
					_, err = base.UpdateDebt(ctx, d.ID, lender, update)
				}
				if err != nil {
					t.Fatal(err)
				}
			}}
			if _, _, _, err = s.InviteReceiptDebt(ctx, d, lender, borrower); !errors.Is(err, domain.ErrDebtChanged) {
				t.Fatalf("stale invitation accepted: %v", err)
			}
			if len(notifier.sent) != 0 {
				t.Fatal("stale receipt produced notification")
			}
		})
	}
}

func TestParallelInvitesHaveOneRecipient(t *testing.T) {
	s, notifier := linkedService(t)
	ctx := context.Background()
	d, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: "Самвел", Amount: 1000})
	if err != nil {
		t.Fatal(err)
	}
	var ready sync.WaitGroup
	ready.Add(2)
	s.repo = &interceptInviteRepo{Repository: s.repo, before: func() { ready.Done(); ready.Wait() }}
	results := make(chan error, 2)
	var done sync.WaitGroup
	for _, target := range []int64{borrower, stranger} {
		done.Add(1)
		go func(target int64) {
			defer done.Done()
			_, _, _, err := s.InviteReceiptDebt(ctx, d, lender, target)
			results <- err
		}(target)
	}
	done.Wait()
	close(results)
	successes, stale := 0, 0
	for err := range results {
		if err == nil {
			successes++
		} else if errors.Is(err, domain.ErrDebtChanged) {
			stale++
		} else {
			t.Fatal(err)
		}
	}
	if successes != 1 || stale != 1 || len(notifier.sent) != 1 {
		t.Fatalf("inconsistent recipients: successes=%d stale=%d notifications=%d", successes, stale, len(notifier.sent))
	}
	current, err := s.Get(ctx, d.ID, lender)
	if err != nil {
		t.Fatal(err)
	}
	if current.InviteeID == nil || *current.InviteeID != notifier.sent[0].to {
		t.Fatal("notification differs from stored recipient")
	}
}

type interceptUpdateRepo struct {
	Repository
	before func()
}

func (r *interceptUpdateRepo) UpdateDebt(ctx context.Context, id, user int64, in domain.UpdateDebt) (domain.Debt, error) {
	r.before()
	return r.Repository.UpdateDebt(ctx, id, user, in)
}

func TestCurrencyUpdateCannotRaceRepaymentOrAcceptance(t *testing.T) {
	ctx := context.Background()
	for _, race := range []string{"payment", "accept"} {
		t.Run(race, func(t *testing.T) {
			s, _ := linkedService(t)
			d, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: "Иван", Amount: 500})
			if err != nil {
				t.Fatal(err)
			}
			base := s.repo
			if race == "accept" {
				if _, err = base.SetDebtInvite(ctx, d.ID, lender, domain.DebtInvite{InviteeID: func() *int64 { user := int64(borrower); return &user }()}); err != nil {
					t.Fatal(err)
				}
			}
			s.repo = &interceptUpdateRepo{Repository: base, before: func() {
				if race == "payment" {
					_, err = base.AddDebtPayment(ctx, domain.CreateDebtPayment{UserID: lender, DebtID: d.ID, Amount: 100, Confirmed: true})
				} else {
					_, err = base.AcceptDebtInvite(ctx, d.ID, borrower, false)
				}
				if err != nil {
					t.Fatal(err)
				}
			}}
			if _, err = s.Update(ctx, d.ID, lender, domain.UpdateDebt{Currency: "GEL"}); !errors.Is(err, domain.ErrDebtChanged) {
				t.Fatalf("race allowed: %v", err)
			}
			current, err := base.GetDebt(ctx, d.ID, lender)
			if err != nil || current.Currency != "RUB" {
				t.Fatalf("changed historical currency: %+v %v", current, err)
			}
		})
	}
}

func TestMaterialDebtEditInvalidatesPendingInviteInsideUpdate(t *testing.T) {
	ctx := context.Background()
	s, notifier := linkedService(t)
	d, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: "Иван", Amount: 500})
	if err != nil {
		t.Fatal(err)
	}
	target := int64(borrower)
	if _, err = s.repo.SetDebtInvite(ctx, d.ID, lender, domain.DebtInvite{InviteeID: &target}); err != nil {
		t.Fatal(err)
	}
	s.repo = &interceptInviteRepo{Repository: s.repo, before: func() { t.Fatal("separate invite cancellation called") }}
	changed, err := s.Update(ctx, d.ID, lender, domain.UpdateDebt{Currency: "GEL"})
	if err != nil || changed.Currency != "GEL" || changed.Status != domain.DebtPersonal || changed.InviteeID != nil {
		t.Fatalf("debt=%+v error=%v", changed, err)
	}
	if _, err = s.repo.AcceptDebtInvite(ctx, d.ID, borrower, false); err == nil {
		t.Fatal("old invite accepted new terms")
	}
	if len(notifier.sent) != 0 {
		t.Fatal("unexpected notification")
	}
}
