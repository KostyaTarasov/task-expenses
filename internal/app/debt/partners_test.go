package debt

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func shareWith(t *testing.T, s *Service, partner int64, name string) domain.Debt {
	t.Helper()
	ctx := context.Background()
	if err := s.repo.(*memory.Repository).UpsertUser(ctx, partner, name); err != nil {
		t.Fatal(err)
	}
	d, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: name, Amount: 1000, AllowDuplicate: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.InviteUser(ctx, d.ID, lender, partner); err != nil {
		t.Fatal(err)
	}
	if d, err = s.Accept(ctx, d.ID, partner, false); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	return d
}

func quickIDs(t *testing.T, s *Service, debtID int64) []int64 {
	t.Helper()
	partners, _, err := s.QuickPartners(context.Background(), debtID, lender)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]int64, 0, len(partners))
	for _, partner := range partners {
		ids = append(ids, partner.UserID)
	}
	return ids
}

func TestQuickPartnersAreTheFiveMostRecent(t *testing.T) {
	ctx := context.Background()
	s, _ := linkedService(t)
	first := shareWith(t, s, 10, "Аня")
	for id := int64(11); id <= 16; id++ {
		shareWith(t, s, id, fmt.Sprintf("Друг %d", id))
	}
	draft, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.IOwe, Counterparty: "аня", Amount: 500})
	if err != nil {
		t.Fatal(err)
	}
	partners, suggested, err := s.QuickPartners(ctx, draft.ID, lender)
	if err != nil || !suggested || len(partners) != 5 || partners[0].UserID != 10 {
		t.Fatalf("older match not promoted: partners = %+v, suggested = %v, err = %v", partners, suggested, err)
	}
	if _, _, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: lender, DebtID: first.ID, Amount: 100}); err != nil {
		t.Fatal(err)
	}
	own, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.IOwe, Counterparty: "Новый", Amount: 500})
	if err != nil {
		t.Fatal(err)
	}
	got := quickIDs(t, s, own.ID)
	want := []int64{10, 16, 15, 14, 13}
	if len(got) != len(want) {
		t.Fatalf("quick = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("quick = %v, want %v", got, want)
		}
	}
	partners, suggested, err = s.QuickPartners(ctx, own.ID, lender)
	if err != nil || suggested || partners[0].Name != "Аня" || partners[0].Label != "Аня" {
		t.Fatalf("first partner = %+v, err = %v", partners, err)
	}
}

func TestQuickPartnersLeavesNamesakesForManualSelection(t *testing.T) {
	ctx := context.Background()
	s, _ := linkedService(t)
	shareWith(t, s, 10, "Имран")
	shareWith(t, s, 11, "Имран")
	draft, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.IOwe, Counterparty: "Имран", Amount: 500})
	if err != nil {
		t.Fatal(err)
	}
	partners, suggested, err := s.QuickPartners(ctx, draft.ID, lender)
	if err != nil || suggested || len(partners) != 2 || partners[0].UserID != 11 || partners[1].UserID != 10 {
		t.Fatalf("namesakes: partners = %+v, suggested = %v, err = %v", partners, suggested, err)
	}
}

func TestRecentPartnersDoesNotRequireCreatingDebt(t *testing.T) {
	s, _ := linkedService(t)
	for id := int64(10); id <= 19; id++ {
		shareWith(t, s, id, fmt.Sprintf("Друг %d", id))
	}
	partners, err := s.RecentPartners(context.Background(), lender)
	if err != nil || len(partners) != 8 || partners[0].UserID != 19 || partners[7].UserID != 12 {
		t.Fatalf("recent partners=%+v err=%v", partners, err)
	}
	outsider, err := s.RecentPartners(context.Background(), 123456)
	if err != nil || len(outsider) != 0 {
		t.Fatalf("leaked someone else's contacts: %+v %v", outsider, err)
	}
	if _, err := s.RecentPartners(context.Background(), 0); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("unscoped contacts: %v", err)
	}
}

func TestRecentPartnersIncludesPendingInvitee(t *testing.T) {
	s, _ := linkedService(t)
	ctx := context.Background()
	if err := s.repo.(*memory.Repository).UpsertUser(ctx, 10, "Новый"); err != nil {
		t.Fatal(err)
	}
	d, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: "Новый", Amount: 700, AllowDuplicate: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.InviteUser(ctx, d.ID, lender, 10); err != nil {
		t.Fatal(err)
	}
	// не принимаем — долг остаётся pending, дебитор не назначен
	partners, err := s.RecentPartners(ctx, lender)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range partners {
		if p.UserID == 10 {
			found = true
		}
	}
	if !found {
		t.Fatalf("pending invitee 10 не в списке недавних: %+v", partners)
	}
}

func TestQuickPartnersSkipPendingInviteeAndBlocked(t *testing.T) {
	ctx := context.Background()
	s, _ := linkedService(t)
	for id := int64(10); id <= 12; id++ {
		shareWith(t, s, id, fmt.Sprintf("Друг %d", id))
	}
	pending, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: "Новый", Amount: 700})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.InviteUser(ctx, pending.ID, lender, 12); err != nil {
		t.Fatal(err)
	}
	for range maxRejectionsBeforeCooldown {
		if err := s.repo.AddDebtInviteEvent(ctx, lender, 11, domain.InviteRejected); err != nil {
			t.Fatal(err)
		}
	}
	if got := quickIDs(t, s, pending.ID); len(got) != 1 || got[0] != 10 {
		t.Fatalf("quick = %v, want [10]", got)
	}
	if partners, _, err := s.QuickPartners(ctx, pending.ID, borrower); !errors.Is(err, domain.ErrDebtNotFound) || partners != nil {
		t.Fatalf("someone else's debt: %v, err = %v", partners, err)
	}
}

func TestSendToPartnerOnlyToKnownPeopleAndOnce(t *testing.T) {
	ctx := context.Background()
	s, notifier := linkedService(t)
	shareWith(t, s, 10, "Аня")
	own, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.IOwe, Counterparty: "Аня", Amount: 500})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.SendToPartner(ctx, own.ID, lender, stranger); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("unknown partner: %v", err)
	}
	if _, _, _, err := s.SendToPartner(ctx, own.ID, lender, lender); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("self: %v", err)
	}
	notifier.sent = nil
	_, sent, delivered, err := s.SendToPartner(ctx, own.ID, lender, 10)
	if err != nil || !delivered || sent.Status != domain.DebtPending || sent.Account != "Аня" {
		t.Fatalf("sent = %+v, delivered = %v, err = %v", sent, delivered, err)
	}
	notifier.last(t, 10, domain.DebtInvited)
	if _, _, _, err := s.SendToPartner(ctx, own.ID, lender, 10); !errors.Is(err, domain.ErrAlreadyInvited) {
		t.Fatalf("second tap: %v", err)
	}
	if len(notifier.sent) != 1 {
		t.Fatalf("cards sent = %d, want 1", len(notifier.sent))
	}
	if _, _, _, err := s.InviteUser(ctx, own.ID, lender, 10); err != nil {
		t.Fatalf("resend from contacts still allowed: %v", err)
	}
	others, err := s.Create(ctx, domain.CreateDebt{UserID: borrower, Direction: domain.IOwe, Counterparty: "Кто-то", Amount: 500})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.SendToPartner(ctx, others.ID, borrower, 10); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("partner of someone else used: %v", err)
	}
	if _, _, _, err := s.SendToPartner(ctx, own.ID, borrower, 10); !errors.Is(err, domain.ErrValidation) && !errors.Is(err, domain.ErrDebtNotFound) {
		t.Fatalf("someone else's debt sent: %v", err)
	}
}

func TestSendToPartnerNamesShareByMostUsedLabel(t *testing.T) {
	ctx := context.Background()
	s, _ := linkedService(t)
	partner := int64(20)
	if err := s.repo.(*memory.Repository).UpsertUser(ctx, partner, "Saribekyan"); err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"Сарибекян", "Сарибекян", "Сыр Пикен"} {
		d, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: label, Amount: 1000, AllowDuplicate: true})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := s.InviteUser(ctx, d.ID, lender, partner); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Accept(ctx, d.ID, partner, false); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond)
	}
	share, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: domain.SplitPlaceholder(1), Amount: 500, AllowDuplicate: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, sent, _, err := s.SendToPartner(ctx, share.ID, lender, partner); err != nil || sent.Counterparty != "Сарибекян" {
		t.Fatalf("share named %q, err = %v; want the most used name", sent.Counterparty, err)
	}
}
