package debt

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestSendingSeparateDebtToKnownPartner(t *testing.T) {
	for _, tc := range []struct {
		name       string
		directions []domain.DebtDirection
		currency   string
		accept     bool
	}{
		{"same_direction", []domain.DebtDirection{domain.OwedToMe}, "GEL", true},
		{"opposite_direction", []domain.DebtDirection{domain.IOwe}, "GEL", true},
		{"both_directions", []domain.DebtDirection{domain.OwedToMe, domain.IOwe}, "GEL", true},
		{"different_currencies", []domain.DebtDirection{domain.OwedToMe, domain.IOwe}, "RUB", true},
		{"rejected", []domain.DebtDirection{domain.OwedToMe, domain.IOwe}, "GEL", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			repo := memory.New()
			notifier := &recordingNotifier{}
			s := New(repo, time.UTC).WithRates(geLari{}).WithNotifier(notifier)
			s.WithAccounts(gelAccounts{lender: 10, borrower: 20})
			for id, name := range map[int64]string{lender: "Константин", borrower: "Гиорги"} {
				if err := repo.UpsertUser(ctx, id, name); err != nil {
					t.Fatal(err)
				}
			}
			var old []domain.Debt
			for i, direction := range tc.directions {
				d, err := s.Create(ctx, domain.CreateDebt{
					UserID: lender, Direction: direction, Counterparty: "Гиорги",
					Amount: 1000 + domain.Money(i), Currency: "GEL", Comment: "за чизкейк",
				})
				if err != nil {
					t.Fatal(err)
				}
				old = append(old, d)
			}
			share(t, s, borrower, old...)
			for i, d := range old {
				var err error
				old[i], err = repo.GetDebt(ctx, d.ID, lender)
				if err != nil {
					t.Fatal(err)
				}
			}
			notifier.sent = nil
			due := s.today().AddDate(0, 0, 7)
			in := domain.CreateDebt{
				UserID: lender, Direction: domain.OwedToMe, Counterparty: "Гиорги",
				Amount: 500, Currency: tc.currency, Comment: "за такси",
				LentAt: s.today(), DueAt: &due,
			}
			draft, err := s.Create(ctx, in)
			if err != nil || draft.Status != domain.DebtPersonal || len(notifier.sent) != 0 {
				t.Fatalf("before choosing the recipient: draft = %+v, err = %v, notifications = %+v", draft, err, notifier.sent)
			}
			_, created, _, err := s.SendToPartner(ctx, draft.ID, lender, borrower)
			if err != nil {
				t.Fatal(err)
			}
			if created.Status != domain.DebtPending || created.SettlementRequest != nil ||
				created.Amount != in.Amount || created.Currency != in.Currency || created.Comment != in.Comment ||
				created.DueAt == nil || !created.DueAt.Equal(*in.DueAt) ||
				created.InviteeID == nil || *created.InviteeID != borrower {
				t.Fatalf("new debt = %+v", created)
			}
			if _, err := s.Get(ctx, created.ID, stranger); !errors.Is(err, domain.ErrDebtNotFound) {
				t.Fatalf("stranger can read new debt: %v", err)
			}
			if _, err := s.Accept(ctx, created.ID, lender, false); !errors.Is(err, domain.ErrInviteNotFound) {
				t.Fatalf("creator can confirm own proposal: %v", err)
			}
			event := notifier.last(t, borrower, domain.DebtInvited)
			if len(notifier.sent) != 1 || event.Debt.ID != created.ID || event.Debt.Amount != 500 ||
				event.Debt.Direction != domain.IOwe || event.Settlement != nil {
				t.Fatalf("notification = %+v", event)
			}
			mine, err := s.List(ctx, domain.DebtFilter{UserID: lender})
			if err != nil || len(mine.Items) != len(old) || len(mine.Outgoing) != 1 ||
				mine.Outgoing[0].ID != created.ID || len(mine.SettlementRequests) != 0 {
				t.Fatalf("creator before confirmation = %+v, err = %v", mine, err)
			}
			theirs, err := s.List(ctx, domain.DebtFilter{UserID: borrower})
			if err != nil || len(theirs.Items) != len(old) || len(theirs.Invites) != 1 ||
				theirs.Invites[0].ID != created.ID || len(theirs.SettlementRequests) != 0 {
				t.Fatalf("recipient before confirmation = %+v, err = %v", theirs, err)
			}
			if _, err := s.Create(ctx, in); !errors.Is(err, domain.ErrDuplicate) || len(notifier.sent) != 1 {
				t.Fatalf("repeated creation: err = %v, notifications = %d", err, len(notifier.sent))
			}
			if tc.accept {
				accepted, err := s.Accept(ctx, created.ID, borrower, false)
				if err != nil || accepted.Status != domain.DebtConfirmed || accepted.Amount != 500 ||
					accepted.Currency != tc.currency || accepted.Direction != domain.IOwe {
					t.Fatalf("accepted = %+v, err = %v", accepted, err)
				}
				if tc.currency == "GEL" && (accepted.MoneyAccountID == nil || *accepted.MoneyAccountID != 20) {
					t.Fatalf("recipient account = %v", accepted.MoneyAccountID)
				}
			} else if _, err := s.Reject(ctx, created.ID, borrower); err != nil {
				t.Fatal(err)
			}
			net := domain.Money(500)
			opposite := false
			for i, direction := range tc.directions {
				if direction == domain.IOwe {
					opposite = true
					net -= old[i].Amount
				} else {
					net += old[i].Amount
				}
			}
			after, err := s.List(ctx, domain.DebtFilter{UserID: lender})
			if err != nil || len(after.Outgoing) != 0 || len(after.SettlementRequests) != 0 {
				t.Fatalf("after response = %+v, err = %v", after, err)
			}
			if tc.accept && opposite && tc.currency == "GEL" {
				if len(after.Items) != len(old)+1 {
					t.Fatalf("opposite debts must stay separate: %+v", after.Items)
				}
				var got domain.Debt
				for _, d := range after.Items {
					if d.Comment == "за такси" {
						got = d
					}
				}
				if got.ID == 0 || got.Amount != 500 || got.Direction != domain.OwedToMe || got.Remaining != 500 {
					t.Fatalf("new debt = %+v, items = %+v", got, after.Items)
				}
				for _, sent := range notifier.sent {
					if sent.event.Settlement != nil {
						t.Fatalf("automatic settlement must not run: %+v", notifier.sent)
					}
				}
				return
			}
			for _, before := range old {
				after, err := repo.GetDebt(ctx, before.ID, lender)
				if err != nil || !reflect.DeepEqual(after, before) {
					t.Fatalf("old debt changed: before = %+v, after = %+v, err = %v", before, after, err)
				}
			}
			wantCount := len(old)
			if tc.accept {
				wantCount++
			}
			if len(after.Items) != wantCount {
				t.Fatalf("after response = %+v", after.Items)
			}
		})
	}
}

func TestSendingSeparateDebtRespectsInviteLimits(t *testing.T) {
	for _, event := range []domain.InviteEvent{domain.InviteRejected, domain.InviteSent} {
		t.Run(string(event), func(t *testing.T) {
			ctx := context.Background()
			repo := memory.New()
			notifier := &recordingNotifier{}
			s := New(repo, time.UTC).WithNotifier(notifier)
			createLinkedDebt(t, ctx, s, repo, domain.OwedToMe, 10000, "RUB")
			limit := maxInvitesPerDay
			if event == domain.InviteRejected {
				limit = maxRejectionsBeforeCooldown
			}
			for i := 0; i < limit; i++ {
				if err := repo.AddDebtInviteEvent(ctx, lender, borrower, event); err != nil {
					t.Fatal(err)
				}
			}
			draft, err := s.Create(ctx, domain.CreateDebt{
				UserID: lender, Direction: domain.OwedToMe, Counterparty: "Гиорги", Amount: 500,
			})
			if err != nil {
				t.Fatal(err)
			}
			_, _, _, err = s.SendToPartner(ctx, draft.ID, lender, borrower)
			if !errors.Is(err, domain.ErrValidation) || len(notifier.sent) != 0 {
				t.Fatalf("limit not respected: err = %v, notifications = %+v", err, notifier.sent)
			}
			stored, err := s.Get(ctx, draft.ID, lender)
			if err != nil || stored.Status != domain.DebtPersonal || stored.InviteeID != nil {
				t.Fatalf("draft sent despite limit: %+v, err = %v", stored, err)
			}
		})
	}
}

func TestCreateSeparateDebtDoesNotNeedOldCurrencyRate(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	s := New(repo, time.UTC).WithRates(geLari{})
	createLinkedDebt(t, ctx, s, repo, domain.IOwe, 1000, "GEL")
	s.rates = nil
	created, err := s.Create(ctx, domain.CreateDebt{
		UserID: lender, Direction: domain.OwedToMe, Counterparty: "Гиорги",
		Amount: 500,
	})
	if err != nil || created.Status != domain.DebtPersonal || created.Amount != 500 || created.Currency != "RUB" {
		t.Fatalf("separate debt depended on old currency rate: %+v, err = %v", created, err)
	}
}

func TestNewDebtDoesNotMergeWithOppositeDebtsAfterConfirmation(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	s := New(repo, time.UTC)
	createSettlementDebts(t, ctx, s, repo)
	created, err := s.Create(ctx, domain.CreateDebt{
		UserID: lender, Direction: domain.OwedToMe, Counterparty: "Гиорги",
		Amount: 500, Comment: "за кофе",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.SendToPartner(ctx, created.ID, lender, borrower); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Accept(ctx, created.ID, borrower, false); err != nil {
		t.Fatal(err)
	}
	after, err := s.List(ctx, domain.DebtFilter{UserID: lender})
	if err != nil || len(after.Items) != 3 || after.OwedToMe != 10500 || after.IOwe != 5000 || len(after.SettlementRequests) != 0 {
		t.Fatalf("after confirmation = %+v, err = %v", after, err)
	}
	var coffee domain.Debt
	for _, d := range after.Items {
		if d.Comment == "за кофе" {
			coffee = d
		}
	}
	if coffee.ID == 0 || coffee.Remaining != 500 || coffee.Direction != domain.OwedToMe {
		t.Fatalf("coffee debt = %+v, items = %+v", coffee, after.Items)
	}
	other, err := s.List(ctx, domain.DebtFilter{UserID: borrower})
	if err != nil || len(other.Items) != 3 || other.OwedToMe != 5000 || other.IOwe != 10500 {
		t.Fatalf("other side = %+v, err = %v", other, err)
	}
}
