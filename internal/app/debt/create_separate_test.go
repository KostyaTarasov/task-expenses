package debt

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestCreateSamePersonAlwaysInvitesToSeparateDebt(t *testing.T) {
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
			_, err := s.Create(ctx, in)
			var match *domain.PersonMatchError
			if !errors.As(err, &match) || len(notifier.sent) != 0 {
				t.Fatalf("before matching person: err = %v, notifications = %+v", err, notifier.sent)
			}
			in.SamePerson = samePerson(true)
			created, err := s.Create(ctx, in)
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
				if len(after.Items) != 1 || after.Items[0].Currency != "GEL" || after.Items[0].Remaining != absDebtMoney(net) ||
					after.Items[0].Direction == domain.OwedToMe != (net > 0) || !strings.Contains(after.Items[0].Comment, "за такси") {
					t.Fatalf("opposite debts were not merged automatically: %+v", after.Items)
				}
				notified := map[int64]bool{}
				for _, sent := range notifier.sent {
					if sent.event.Kind == domain.SettlementAuto && sent.event.Settlement != nil && len(sent.event.Settlement.Debts) == len(old)+1 {
						notified[sent.to] = true
					}
				}
				if !notified[lender] || !notified[borrower] {
					t.Fatalf("both sides must get the merge notice: %+v", notifier.sent)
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

func TestCreateSamePersonChecksInviteLimitsBeforeWriting(t *testing.T) {
	for _, event := range []domain.InviteEvent{domain.InviteRejected, domain.InviteSent} {
		t.Run(string(event), func(t *testing.T) {
			ctx := context.Background()
			repo := memory.New()
			notifier := &recordingNotifier{}
			s := New(repo, time.UTC).WithNotifier(notifier)
			shared := createLinkedDebt(t, ctx, s, repo, domain.OwedToMe, 10000, "RUB")
			limit := maxInvitesPerDay
			if event == domain.InviteRejected {
				limit = maxRejectionsBeforeCooldown
			}
			for i := 0; i < limit; i++ {
				if err := repo.AddDebtInviteEvent(ctx, lender, borrower, event); err != nil {
					t.Fatal(err)
				}
			}
			_, err := s.Create(ctx, domain.CreateDebt{
				UserID: lender, Direction: domain.OwedToMe, Counterparty: "Гиорги", Amount: 500, SamePerson: samePerson(true),
			})
			if !errors.Is(err, domain.ErrValidation) || len(notifier.sent) != 0 {
				t.Fatalf("limit not respected: err = %v, notifications = %+v", err, notifier.sent)
			}
			all, err := repo.ListDebts(ctx, domain.DebtFilter{UserID: lender, IncludeClosed: true})
			if err != nil || len(all) != 1 || all[0].ID != shared.ID {
				t.Fatalf("debt created despite limit: %+v, err = %v", all, err)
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
		Amount: 500, SamePerson: samePerson(true),
	})
	if err != nil || created.Status != domain.DebtPending || created.Amount != 500 || created.Currency != "RUB" {
		t.Fatalf("separate debt depended on old currency rate: %+v, err = %v", created, err)
	}
}

func TestNewDebtMergesWithOppositeDebtsRightAfterConfirmation(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	s := New(repo, time.UTC)
	owed, _ := createSettlementDebts(t, ctx, s, repo)
	created, err := s.Create(ctx, domain.CreateDebt{
		UserID: lender, Direction: domain.OwedToMe, Counterparty: "Гиорги",
		Amount: 500, Comment: "за кофе", SamePerson: samePerson(true),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RequestSettlement(ctx, owed.ID, lender); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("unconfirmed new debt allowed merging: %v", err)
	}
	if _, err := s.Accept(ctx, created.ID, borrower, false); err != nil {
		t.Fatal(err)
	}
	after, err := s.List(ctx, domain.DebtFilter{UserID: lender})
	if err != nil || len(after.Items) != 1 || after.Items[0].Remaining != 5500 || after.Items[0].Direction != domain.OwedToMe ||
		len(after.SettlementRequests) != 0 || !strings.Contains(after.Items[0].Comment, "за кофе") {
		t.Fatalf("automatic settlement = %+v, err = %v", after, err)
	}
	other, err := s.List(ctx, domain.DebtFilter{UserID: borrower})
	if err != nil || len(other.Items) != 1 || other.Items[0].Remaining != 5500 || other.Items[0].Direction != domain.IOwe {
		t.Fatalf("other side = %+v, err = %v", other.Items, err)
	}
}
