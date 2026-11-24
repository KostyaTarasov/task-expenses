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

type sent struct {
	to    int64
	event domain.DebtEvent
}

type digest struct {
	to     int64
	events []domain.DebtEvent
}

type recordingNotifier struct {
	sent        []sent
	digests     []digest
	fail        map[int64]bool
	unreachable map[int64]bool
}

func (n *recordingNotifier) NotifyReminders(_ context.Context, to int64, events []domain.DebtEvent) error {
	if n.unreachable[to] {
		return fmt.Errorf("%w: blocked", domain.ErrUnreachable)
	}
	if n.fail[to] {
		return errors.New("telegram is down")
	}
	n.digests = append(n.digests, digest{to: to, events: events})
	return nil
}

func (n *recordingNotifier) NotifyDebt(_ context.Context, to int64, event domain.DebtEvent) error {
	if n.fail[to] {
		return errors.New("forbidden")
	}
	n.sent = append(n.sent, sent{to: to, event: event})
	return nil
}

func (n *recordingNotifier) last(t *testing.T, to int64, kind domain.DebtEventKind) domain.DebtEvent {
	t.Helper()
	if len(n.sent) == 0 {
		t.Fatalf("no notification, want %s to %d", kind, to)
	}
	got := n.sent[len(n.sent)-1]
	if got.to != to || got.event.Kind != kind {
		t.Fatalf("last notification = %s to %d; want %s to %d", got.event.Kind, got.to, kind, to)
	}
	return got.event
}

type geLari struct{}

func (geLari) Rate(_ context.Context, currency string, _ time.Time) (domain.Price, error) {
	if currency != "GEL" {
		return 0, errors.New("unknown currency")
	}
	return 3_450_000_000, nil
}

const (
	lender   int64 = 1
	borrower int64 = 2
	stranger int64 = 3
)

func linkedService(t *testing.T) (*Service, *recordingNotifier) {
	t.Helper()
	store := memory.New()
	for id, name := range map[int64]string{lender: "Константин", borrower: "Вася Петров", stranger: "Петя"} {
		if err := store.UpsertUser(context.Background(), id, name); err != nil {
			t.Fatal(err)
		}
	}
	notifier := &recordingNotifier{fail: map[int64]bool{}, unreachable: map[int64]bool{}}
	return New(store, time.UTC).WithRates(geLari{}).WithNotifier(notifier), notifier
}

func confirmedDebt(t *testing.T, s *Service) domain.Debt {
	t.Helper()
	ctx := context.Background()
	d, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000, LentAt: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), AllowDuplicate: true})
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := s.CreateInvite(ctx, d.ID, lender)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Claim(ctx, token, borrower); err != nil {
		t.Fatal(err)
	}
	if d, err = s.Accept(ctx, d.ID, borrower, false); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestNotificationFailureReportsSavedChange(t *testing.T) {
	s, notifier := linkedService(t)
	d := confirmedDebt(t, s)
	notifier.fail[borrower] = true
	amount := domain.Money(400000)
	_, err := s.Update(context.Background(), d.ID, lender, domain.UpdateDebt{Amount: &amount})
	if !errors.Is(err, domain.ErrSavedButUndelivered) {
		t.Fatalf("notification failure = %v", err)
	}
	updated, getErr := s.Get(context.Background(), d.ID, lender)
	if getErr != nil || updated.Amount != amount {
		t.Fatalf("saved debt = %+v, err = %v", updated, getErr)
	}
}

// share подтверждает долги от имени второй стороны: в списки и суммы попадают только подтверждённые.
func share(t *testing.T, s *Service, partner int64, debts ...domain.Debt) {
	t.Helper()
	ctx := context.Background()
	for _, d := range debts {
		if _, err := s.repo.SetDebtInvite(ctx, d.ID, d.CreatedBy, domain.DebtInvite{InviteeID: &partner}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.repo.AcceptDebtInvite(ctx, d.ID, partner, false); err != nil {
			t.Fatal(err)
		}
	}
}

func TestForeignCurrencyDebtShowsRubles(t *testing.T) {
	ctx := context.Background()
	s, _ := linkedService(t)
	lari, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: "Гиорги", Amount: 50000, Currency: "gel"})
	if err != nil {
		t.Fatal(err)
	}
	if lari.Currency != "GEL" || lari.RemainingRUB == nil || *lari.RemainingRUB != 1725000 {
		t.Fatalf("lari = %+v", lari)
	}
	petya, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: "Петя", Amount: 100000})
	if err != nil {
		t.Fatal(err)
	}
	share(t, s, stranger, lari, petya)
	if _, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.IOwe, Counterparty: "Тамара", Amount: 100, Currency: "XYZ"}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("unknown currency err = %v", err)
	}
	list, err := s.List(ctx, domain.DebtFilter{UserID: lender})
	if err != nil || list.OwedToMe != 1825000 || list.Warning != "" {
		t.Fatalf("list = %+v, err = %v", list, err)
	}
	if _, _, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: lender, DebtID: lari.ID, Amount: 20000, Currency: "RUB"}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("repay in rubles err = %v", err)
	}
	payment, updated, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: lender, DebtID: lari.ID, Amount: 20000})
	if err != nil {
		t.Fatal(err)
	}
	if payment.Currency != "GEL" || updated.Remaining != 30000 || *updated.RemainingRUB != 1035000 {
		t.Fatalf("payment = %+v, debt = %+v", payment, updated)
	}
}

type changingDebtRates struct{}

func (changingDebtRates) Rate(_ context.Context, _ string, date time.Time) (domain.Price, error) {
	return domain.Price(date.Day()) * 100_000_000, nil
}

func TestDebtEstimateChangesWithoutChangingDebt(t *testing.T) {
	ctx := t.Context()
	s, _ := linkedService(t)
	day := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return day }
	s.WithRates(changingDebtRates{})
	d, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: "Гиорги", Amount: 500, Currency: "GEL"})
	if err != nil {
		t.Fatal(err)
	}
	if d.RUBEstimateDate == nil || d.RUBEstimateDate.String() != "2026-11-10" || d.RemainingRUB == nil || *d.RemainingRUB != 5000 {
		t.Fatalf("оценка первого дня: %+v", d)
	}
	share(t, s, stranger, d)
	day = day.AddDate(0, 0, 1)
	list, err := s.List(ctx, domain.DebtFilter{UserID: lender})
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 {
		t.Fatalf("ожидался один долг: %+v", list)
	}
	next := list.Items[0]
	if next.Amount != 500 || next.Remaining != 500 || next.Currency != "GEL" ||
		next.RUBEstimateDate == nil || next.RUBEstimateDate.String() != "2026-11-11" ||
		next.RemainingRUB == nil || *next.RemainingRUB != 5500 {
		t.Fatalf("долг и оценка второго дня: %+v", next)
	}
}

func TestInviteLinkMakesDebtVisibleToBoth(t *testing.T) {
	ctx := context.Background()
	s, notifier := linkedService(t)
	d, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000})
	if err != nil {
		t.Fatal(err)
	}
	token, invited, err := s.CreateInvite(ctx, d.ID, lender)
	if err != nil || token == "" || invited.Status != domain.DebtPersonal {
		t.Fatalf("invite = %+v, token = %q, err = %v", invited, token, err)
	}
	if _, _, err := s.CreateInvite(ctx, d.ID, borrower); !errors.Is(err, domain.ErrDebtNotFound) {
		t.Fatalf("stranger invited: %v", err)
	}
	if _, err := s.Claim(ctx, token, lender); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("own claim err = %v", err)
	}
	if _, err := s.Claim(ctx, "wrong", borrower); !errors.Is(err, domain.ErrInviteNotFound) {
		t.Fatalf("wrong token err = %v", err)
	}
	claimed, err := s.Claim(ctx, token, borrower)
	if err != nil {
		t.Fatal(err)
	}
	if claimed.Status != domain.DebtPending || claimed.Direction != domain.IOwe || claimed.Counterparty != "Константин" {
		t.Fatalf("claimed = %+v", claimed)
	}
	if _, err := s.Claim(ctx, token, stranger); !errors.Is(err, domain.ErrInviteNotFound) {
		t.Fatalf("second claimant err = %v", err)
	}
	waiting, err := s.List(ctx, domain.DebtFilter{UserID: borrower})
	if err != nil || len(waiting.Items) != 0 || len(waiting.Invites) != 1 || waiting.IOwe != 0 {
		t.Fatalf("borrower before accept = %+v, err = %v", waiting, err)
	}
	if _, err := s.Accept(ctx, d.ID, stranger, false); !errors.Is(err, domain.ErrInviteNotFound) {
		t.Fatalf("stranger accepted: %v", err)
	}
	accepted, err := s.Accept(ctx, d.ID, borrower, false)
	if err != nil || accepted.Status != domain.DebtConfirmed {
		t.Fatalf("accepted = %+v, err = %v", accepted, err)
	}
	if event := notifier.last(t, lender, domain.DebtAccepted); event.Debt.Counterparty != "Вася" || event.Debt.Direction != domain.OwedToMe || !event.NeedsPaymentDetails {
		t.Fatalf("event = %+v", event)
	}
	mine, err := s.List(ctx, domain.DebtFilter{UserID: borrower})
	if err != nil || len(mine.Items) != 1 || mine.IOwe != 500000 || mine.Items[0].Counterparty != "Константин" || len(mine.Invites) != 0 {
		t.Fatalf("borrower after accept = %+v, err = %v", mine, err)
	}
	theirs, err := s.List(ctx, domain.DebtFilter{UserID: lender})
	if err != nil || theirs.OwedToMe != 500000 || theirs.Items[0].Status != domain.DebtConfirmed {
		t.Fatalf("lender after accept = %+v, err = %v", theirs, err)
	}
	if _, err := s.Claim(ctx, token, borrower); !errors.Is(err, domain.ErrInviteNotFound) {
		t.Fatalf("used token err = %v", err)
	}
	if _, _, err := s.CreateInvite(ctx, d.ID, lender); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("confirmed debt invited again: %v", err)
	}
	if _, err := s.AddPaymentDetails(ctx, lender, "Т-Банк +7 900 123-45-67"); err != nil {
		t.Fatal(err)
	}
	second, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 100000, AllowDuplicate: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.InviteUser(ctx, second.ID, lender, borrower); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Accept(ctx, second.ID, borrower, false); err != nil {
		t.Fatal(err)
	}
	if event := notifier.last(t, lender, domain.DebtAccepted); event.NeedsPaymentDetails {
		t.Fatalf("expected NeedsPaymentDetails=false when creditor already has details: %+v", event)
	}
}

func TestInviteExpires(t *testing.T) {
	ctx := context.Background()
	s, _ := linkedService(t)
	d, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.IOwe, Counterparty: "Вася", Amount: 100})
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := s.CreateInvite(ctx, d.ID, lender)
	if err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(inviteTTL + time.Hour)
	s.now = func() time.Time { return later }
	if _, err := s.Claim(ctx, token, borrower); !errors.Is(err, domain.ErrInviteNotFound) {
		t.Fatalf("expired claim err = %v", err)
	}
}

func TestInviteUserSendsCardOrReportsLink(t *testing.T) {
	ctx := context.Background()
	s, notifier := linkedService(t)
	notifier.fail[stranger] = true
	d, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.IOwe, Counterparty: "Вася", Amount: 300000})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.InviteUser(ctx, d.ID, lender, lender); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("self invite err = %v", err)
	}
	token, pending, delivered, err := s.InviteUser(ctx, d.ID, lender, stranger)
	if err != nil || delivered || token == "" || pending.Status != domain.DebtPending {
		t.Fatalf("pending = %+v, delivered = %v, err = %v", pending, delivered, err)
	}
	if _, err := s.CancelInvite(ctx, d.ID, lender); err != nil {
		t.Fatal(err)
	}
	if _, pending, delivered, err = s.InviteUser(ctx, d.ID, lender, borrower); err != nil || !delivered {
		t.Fatalf("delivered = %v, err = %v", delivered, err)
	}
	if event := notifier.last(t, borrower, domain.DebtInvited); event.Debt.Direction != domain.OwedToMe || event.Debt.Counterparty != "Константин" {
		t.Fatalf("invite card = %+v", event.Debt)
	}
	invites, err := s.List(ctx, domain.DebtFilter{UserID: stranger})
	if err != nil || len(invites.Invites) != 0 {
		t.Fatalf("replaced invitee still sees invite: %+v, err = %v", invites, err)
	}
	rejected, err := s.Reject(ctx, d.ID, borrower)
	if err != nil || rejected.Status != domain.DebtDeclined {
		t.Fatalf("rejected = %+v, err = %v", rejected, err)
	}
	active, err := s.List(ctx, domain.DebtFilter{UserID: lender, IncludeClosed: true})
	if err != nil || len(active.Items) != 0 || active.OwedToMe != 0 || active.IOwe != 0 {
		t.Fatalf("rejected debt remains active: %+v, err = %v", active, err)
	}
	if event := notifier.last(t, lender, domain.DebtRejected); event.Debt.Counterparty != "Вася" {
		t.Fatalf("event = %+v", event)
	}
	if _, err := s.Accept(ctx, d.ID, borrower, false); !errors.Is(err, domain.ErrInviteNotFound) {
		t.Fatalf("accept after reject err = %v", err)
	}
}

func TestEditingPendingDebtCancelsInvite(t *testing.T) {
	ctx := context.Background()
	s, _ := linkedService(t)
	d, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000})
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := s.CreateInvite(ctx, d.ID, lender)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Claim(ctx, token, borrower); err != nil {
		t.Fatal(err)
	}
	comment := "до зарплаты"
	if kept, err := s.Update(ctx, d.ID, lender, domain.UpdateDebt{Comment: &comment}); err != nil || kept.Status != domain.DebtPending {
		t.Fatalf("comment edit = %+v, err = %v", kept, err)
	}
	amount := domain.Money(600000)
	reset, err := s.Update(ctx, d.ID, lender, domain.UpdateDebt{Amount: &amount})
	if err != nil || reset.Status != domain.DebtPersonal {
		t.Fatalf("amount edit = %+v, err = %v", reset, err)
	}
	if _, err := s.Accept(ctx, d.ID, borrower, false); !errors.Is(err, domain.ErrInviteNotFound) {
		t.Fatalf("stale invite accepted: %v", err)
	}
	if _, err := s.Claim(ctx, token, borrower); !errors.Is(err, domain.ErrInviteNotFound) {
		t.Fatalf("stale link claimed: %v", err)
	}
}

func TestDebtorRepaymentWaitsForCreditor(t *testing.T) {
	ctx := context.Background()
	s, notifier := linkedService(t)
	d := confirmedDebt(t, s)
	proposed, waiting, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: borrower, DebtID: d.ID, Amount: 200000})
	if err != nil {
		t.Fatal(err)
	}
	if proposed.Confirmed || waiting.Remaining != 500000 || waiting.Unconfirmed != 200000 {
		t.Fatalf("proposed = %+v, debt = %+v", proposed, waiting)
	}
	notifier.last(t, lender, domain.PaymentProposed)
	if _, _, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: borrower, DebtID: d.ID, Amount: 300001}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("overpayment over pending err = %v", err)
	}
	if _, _, err := s.ConfirmPayment(ctx, proposed.ID, borrower); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("debtor confirmed own payment: %v", err)
	}
	if _, _, err := s.ConfirmPayment(ctx, proposed.ID, stranger); !errors.Is(err, domain.ErrPaymentNotFound) {
		t.Fatalf("stranger confirmed: %v", err)
	}
	_, confirmed, err := s.ConfirmPayment(ctx, proposed.ID, lender)
	if err != nil || confirmed.Remaining != 300000 || confirmed.Unconfirmed != 0 {
		t.Fatalf("confirmed = %+v, err = %v", confirmed, err)
	}
	if event := notifier.last(t, borrower, domain.PaymentConfirmed); event.Debt.Direction != domain.IOwe || event.Payment == nil || event.Payment.Amount != 200000 {
		t.Fatalf("event = %+v", event)
	}
	added, _, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: lender, DebtID: d.ID, Amount: 100000})
	if err != nil || !added.Confirmed {
		t.Fatalf("creditor payment = %+v, err = %v", added, err)
	}
	notifier.last(t, borrower, domain.PaymentAdded)
	second, _, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: borrower, DebtID: d.ID, Amount: 50000})
	if err != nil {
		t.Fatal(err)
	}
	if _, rejected, err := s.RejectPayment(ctx, second.ID, lender); err != nil || rejected.Unconfirmed != 0 || rejected.Remaining != 200000 {
		t.Fatalf("rejected = %+v, err = %v", rejected, err)
	}
	notifier.last(t, borrower, domain.PaymentRejected)
}

func TestConfirmedDebtChangesOnlyInFavourOfOtherSide(t *testing.T) {
	ctx := context.Background()
	s, notifier := linkedService(t)
	d := confirmedDebt(t, s)
	more, less := domain.Money(600000), domain.Money(400000)
	if _, err := s.Update(ctx, d.ID, lender, domain.UpdateDebt{Amount: &more}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("creditor raised debt: %v", err)
	}
	if _, err := s.Update(ctx, d.ID, borrower, domain.UpdateDebt{Amount: &less}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("debtor lowered debt: %v", err)
	}
	if updated, err := s.Update(ctx, d.ID, lender, domain.UpdateDebt{Amount: &less}); err != nil || updated.Amount != 400000 {
		t.Fatalf("creditor lowered = %+v, err = %v", updated, err)
	}
	if event := notifier.last(t, borrower, domain.DebtChanged); event.Debt.Remaining != 400000 {
		t.Fatalf("event = %+v", event)
	}
	if _, err := s.Update(ctx, d.ID, borrower, domain.UpdateDebt{Amount: &more}); err != nil {
		t.Fatalf("debtor raised: %v", err)
	}
	due := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if _, err := s.Update(ctx, d.ID, lender, domain.UpdateDebt{DueAt: &due}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("creditor set a deadline: %v", err)
	}
	if _, err := s.Update(ctx, d.ID, borrower, domain.UpdateDebt{DueAt: &due}); err != nil {
		t.Fatalf("debtor set a deadline: %v", err)
	}
	later := due.AddDate(0, 1, 0)
	if _, err := s.Update(ctx, d.ID, borrower, domain.UpdateDebt{DueAt: &later}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("debtor postponed: %v", err)
	}
	if _, err := s.Update(ctx, d.ID, lender, domain.UpdateDebt{DueAt: &later}); err != nil {
		t.Fatalf("creditor postponed: %v", err)
	}
	lent := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	if _, err := s.Update(ctx, d.ID, lender, domain.UpdateDebt{LentAt: &lent}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("lent date changed after confirmation: %v", err)
	}
	name, note := "Костя", "за ремонт"
	renamed, err := s.Update(ctx, d.ID, borrower, domain.UpdateDebt{Counterparty: &name})
	if err != nil || renamed.Counterparty != "Костя" || renamed.Account != "Константин" {
		t.Fatalf("debtor's own label = %+v, err = %v", renamed, err)
	}
	if theirs, err := s.Get(ctx, d.ID, lender); err != nil || theirs.Counterparty != "Вася" {
		t.Fatalf("creditor's label changed: %+v, err = %v", theirs, err)
	}
	if _, err := s.Update(ctx, d.ID, borrower, domain.UpdateDebt{Comment: &note}); err != nil {
		t.Fatalf("comment: %v", err)
	}
	payment, _, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: lender, DebtID: d.ID, Amount: 100000})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.DeletePayment(ctx, payment.ID, lender); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("creditor removed confirmed payment: %v", err)
	}
	if _, _, err := s.DeletePayment(ctx, payment.ID, borrower); err != nil {
		t.Fatalf("debtor removed payment: %v", err)
	}
	notifier.last(t, lender, domain.PaymentRemoved)
	if _, err := s.Delete(ctx, d.ID, borrower); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("debtor deleted confirmed debt: %v", err)
	}
	if _, err := s.Delete(ctx, d.ID, lender); err != nil {
		t.Fatal(err)
	}
	if event := notifier.last(t, borrower, domain.DebtForgiven); event.Debt.Direction != domain.IOwe {
		t.Fatalf("event = %+v", event)
	}
	if list, err := s.List(ctx, domain.DebtFilter{UserID: borrower}); err != nil || len(list.Items) != 0 {
		t.Fatalf("forgiven debt still listed: %+v, err = %v", list, err)
	}
}

func TestRepaymentDuplicatesAreCaught(t *testing.T) {
	ctx := context.Background()
	s, _ := linkedService(t)
	d, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: "Петя", Amount: 500000})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: lender, DebtID: d.ID, Amount: 200000}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: lender, DebtID: d.ID, Amount: 200000}); !errors.Is(err, domain.ErrDuplicate) {
		t.Fatalf("same repayment twice: %v", err)
	}
	if _, again, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: lender, DebtID: d.ID, Amount: 200000, AllowDuplicate: true}); err != nil || again.Remaining != 100000 {
		t.Fatalf("confirmed duplicate = %+v, err = %v", again, err)
	}

	shared := confirmedDebt(t, s)
	if _, _, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: borrower, DebtID: shared.ID, Amount: 200000}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: lender, DebtID: shared.ID, Amount: 200000, AllowDuplicate: true}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("creditor recorded a repayment that waits for confirmation: %v", err)
	}
	if _, _, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: lender, DebtID: shared.ID, Amount: 100000}); err != nil {
		t.Fatalf("different amount: %v", err)
	}
}

func TestRepositoryRefusesOverpayment(t *testing.T) {
	ctx := context.Background()
	s, _ := linkedService(t)
	d, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: "Петя", Amount: 500000})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.repo.AddDebtPayment(ctx, domain.CreateDebtPayment{UserID: lender, DebtID: d.ID, Amount: 400000, Confirmed: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.repo.AddDebtPayment(ctx, domain.CreateDebtPayment{UserID: lender, DebtID: d.ID, Amount: 100001}); !errors.Is(err, domain.ErrDebtOverpaid) {
		t.Fatalf("overpayment err = %v", err)
	}
}

func TestInviteLimitsStopSpam(t *testing.T) {
	ctx := context.Background()
	s, notifier := linkedService(t)
	d, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.InviteUser(ctx, d.ID, lender, borrower); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reject(ctx, d.ID, borrower); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.InviteUser(ctx, d.ID, lender, borrower); err != nil {
		t.Fatalf("re-invite after one rejection: %v", err)
	}
	token, _, err := s.CreateInvite(ctx, d.ID, lender)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Claim(ctx, token, borrower); err != nil {
		t.Fatalf("link after rejection: %v", err)
	}
	if _, err := s.Reject(ctx, d.ID, borrower); err != nil {
		t.Fatal(err)
	}
	cards := len(notifier.sent)
	for invitee := int64(100); invitee < 100+maxInvitesPerDay-2; invitee++ {
		if _, err := s.CancelInvite(ctx, d.ID, lender); err != nil {
			t.Fatal(err)
		}
		if _, _, delivered, err := s.InviteUser(ctx, d.ID, lender, invitee); err != nil || !delivered {
			t.Fatalf("invite %d: delivered = %v, err = %v", invitee, delivered, err)
		}
	}
	if _, _, _, err := s.InviteUser(ctx, d.ID, lender, 500); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("invite over daily limit: %v", err)
	}
	if got := len(notifier.sent) - cards; got != maxInvitesPerDay-2 {
		t.Fatalf("cards sent = %d", got)
	}
	notifier.fail[700] = true
	other, err := s.Create(ctx, domain.CreateDebt{UserID: borrower, Direction: domain.OwedToMe, Counterparty: "Тамара", Amount: 100})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.InviteUser(ctx, other.ID, borrower, 700); err != nil {
		t.Fatalf("limits leak between creators: %v", err)
	}
}

func TestInviteCooldownStartsAfterFiveRecentRejections(t *testing.T) {
	ctx := context.Background()
	s, _ := linkedService(t)
	d, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxRejectionsBeforeCooldown; i++ {
		if _, _, _, err := s.InviteUser(ctx, d.ID, lender, borrower); err != nil {
			t.Fatalf("invite before rejection threshold: %v", err)
		}
		if _, err := s.Reject(ctx, d.ID, borrower); err != nil {
			t.Fatalf("reject invite: %v", err)
		}
	}
	if _, _, _, err := s.InviteUser(ctx, d.ID, lender, borrower); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("invite after rejection threshold: %v", err)
	}

	now := time.Now().Add(inviteCooldown + time.Hour)
	s.now = func() time.Time { return now }
	if _, _, _, err := s.InviteUser(ctx, d.ID, lender, borrower); err != nil {
		t.Fatalf("invite after cooldown: %v", err)
	}
}

func TestOtherSideIsShownByTelegramAccount(t *testing.T) {
	ctx := context.Background()
	s, notifier := linkedService(t)
	d, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000})
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := s.CreateInvite(ctx, d.ID, lender)
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := s.Claim(ctx, token, stranger)
	if err != nil || claimed.Account != "" {
		t.Fatalf("claimed = %+v, err = %v", claimed, err)
	}
	waiting, err := s.Get(ctx, d.ID, lender)
	if err != nil || waiting.Account != "Петя" {
		t.Fatalf("pending account = %q, err = %v", waiting.Account, err)
	}
	if _, err := s.Reject(ctx, d.ID, stranger); err != nil {
		t.Fatal(err)
	}
	if event := notifier.last(t, lender, domain.DebtRejected); event.Debt.Account != "Петя" || event.Debt.Counterparty != "Вася" {
		t.Fatalf("reject event = %+v", event.Debt)
	}
	token, _, err = s.CreateInvite(ctx, d.ID, lender)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Claim(ctx, token, stranger); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Accept(ctx, d.ID, stranger, false); err != nil {
		t.Fatal(err)
	}
	if event := notifier.last(t, lender, domain.DebtAccepted); event.Debt.Account != "Петя" {
		t.Fatalf("accept event = %+v", event.Debt)
	}
	mine, err := s.List(ctx, domain.DebtFilter{UserID: lender})
	if err != nil || mine.Items[0].Account != "Петя" {
		t.Fatalf("lender list = %+v, err = %v", mine, err)
	}
	theirs, err := s.List(ctx, domain.DebtFilter{UserID: stranger})
	if err != nil || theirs.Items[0].Account != "" || theirs.Items[0].Counterparty != "Константин" {
		t.Fatalf("stranger list = %+v, err = %v", theirs, err)
	}
}

func TestCurrencyCannotChangeAfterRepayments(t *testing.T) {
	ctx := context.Background()
	s, _ := linkedService(t)
	d, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: "Гиорги", Amount: 50000, Currency: "GEL"})
	if err != nil {
		t.Fatal(err)
	}
	if fixed, err := s.Update(ctx, d.ID, lender, domain.UpdateDebt{Currency: "RUB"}); err != nil || fixed.Currency != "RUB" {
		t.Fatalf("fix currency before repayments = %+v, err = %v", fixed, err)
	}
	if _, _, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: lender, DebtID: d.ID, Amount: 100}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(ctx, d.ID, lender, domain.UpdateDebt{Currency: "GEL"}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("currency changed after repayment: %v", err)
	}
}

func TestPendingInviteCanBeCancelledAndResetsOnRepayment(t *testing.T) {
	ctx := context.Background()
	s, _ := linkedService(t)
	d, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.InviteUser(ctx, d.ID, lender, borrower); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CancelInvite(ctx, d.ID, borrower); !errors.Is(err, domain.ErrDebtNotFound) {
		t.Fatalf("invitee cancelled: %v", err)
	}
	cancelled, err := s.CancelInvite(ctx, d.ID, lender)
	if err != nil || cancelled.Status != domain.DebtPersonal {
		t.Fatalf("cancelled = %+v, err = %v", cancelled, err)
	}
	if _, err := s.Accept(ctx, d.ID, borrower, false); !errors.Is(err, domain.ErrInviteNotFound) {
		t.Fatalf("accepted cancelled invite: %v", err)
	}
	if _, _, _, err := s.InviteUser(ctx, d.ID, lender, borrower); err != nil {
		t.Fatal(err)
	}
	_, repaid, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: lender, DebtID: d.ID, Amount: 100000})
	if err != nil || repaid.Status != domain.DebtPersonal {
		t.Fatalf("repayment kept stale invite: %+v, err = %v", repaid, err)
	}
	if _, err := s.Accept(ctx, d.ID, borrower, false); !errors.Is(err, domain.ErrInviteNotFound) {
		t.Fatalf("stale card accepted: %v", err)
	}
}

func TestDuplicatesFindOwnRecordOfSameLoan(t *testing.T) {
	ctx := context.Background()
	s, _ := linkedService(t)
	own, err := s.Create(ctx, domain.CreateDebt{UserID: borrower, Direction: domain.IOwe, Counterparty: "Костя", Amount: 500000})
	if err != nil {
		t.Fatal(err)
	}
	for _, other := range []domain.CreateDebt{
		{UserID: borrower, Direction: domain.OwedToMe, Counterparty: "Костя", Amount: 500000},
		{UserID: borrower, Direction: domain.IOwe, Counterparty: "Костя", Amount: 500000, Currency: "GEL"},
		{UserID: borrower, Direction: domain.IOwe, Counterparty: "Тамара", Amount: 700000},
	} {
		if _, err := s.Create(ctx, other); err != nil {
			t.Fatal(err)
		}
	}
	shared := confirmedDebt(t, s)
	similar, err := s.Duplicates(ctx, shared.ID, borrower)
	if err != nil || len(similar) != 1 || similar[0].ID != own.ID {
		t.Fatalf("similar = %+v, err = %v", similar, err)
	}
	if similar, err := s.Duplicates(ctx, shared.ID, lender); err != nil || len(similar) != 0 {
		t.Fatalf("creditor similar = %+v, err = %v", similar, err)
	}
	if _, err := s.Duplicates(ctx, shared.ID, stranger); !errors.Is(err, domain.ErrDebtNotFound) {
		t.Fatalf("stranger looked up duplicates: %v", err)
	}
}

func TestBalanceMovesCashOnlyForLoansAfterStart(t *testing.T) {
	ctx := context.Background()
	s, _ := linkedService(t)
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	day := func(d int) time.Time { return time.Date(2026, 10, d, 0, 0, 0, 0, time.UTC) }
	create := func(in domain.CreateDebt) domain.Debt {
		t.Helper()
		in.AllowDuplicate = true
		d, err := s.Create(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	repay := func(user, id int64, amount domain.Money, at time.Time) {
		t.Helper()
		if _, _, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: user, DebtID: id, Amount: amount, PaidAt: at, AllowDuplicate: true}); err != nil {
			t.Fatal(err)
		}
	}
	after := create(domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: "Петя", Amount: 500000, LentAt: day(5)})
	repay(lender, after.ID, 200000, day(10))
	before := create(domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: "Тамара", Amount: 100000, LentAt: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)})
	repay(lender, before.ID, 40000, day(2))
	mama := create(domain.CreateDebt{UserID: lender, Direction: domain.IOwe, Counterparty: "Мама", Amount: 300000, LentAt: day(3)})
	giorgi := create(domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: "Гиорги", Amount: 10000, Currency: "GEL", LentAt: day(4)})
	share(t, s, stranger, after, before, mama, giorgi)
	// Неотправленный долг не входит ни в остатки, ни в движение денег.
	create(domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: "Оля", Amount: 700000, LentAt: day(6)})
	shared := confirmedDebt(t, s)
	if _, _, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: borrower, DebtID: shared.ID, Amount: 100000}); err != nil {
		t.Fatal(err)
	}
	balance, err := s.Balance(ctx, lender, start)
	if err != nil {
		t.Fatal(err)
	}
	wantOwed := domain.Money(300000 + 60000 + 345000 + 500000)
	wantShift := domain.Money(-300000 + 40000 + 300000 - 345000 - 500000)
	if balance.OwedToMe != wantOwed || balance.IOwe != 300000 || balance.CashShift != wantShift || balance.Warning != "" {
		t.Fatalf("balance = %+v; want owed %d, owe 300000, shift %d", balance, wantOwed, wantShift)
	}
	theirs, err := s.Balance(ctx, borrower, start)
	if err != nil || theirs.IOwe != 500000 || theirs.CashShift != 500000 || theirs.OwedToMe != 0 {
		t.Fatalf("borrower balance = %+v, err = %v", theirs, err)
	}
}

func TestPaidForDebtDoesNotAddDebtorCash(t *testing.T) {
	ctx := context.Background()
	s, _ := linkedService(t)
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	invite := func(user int64, direction domain.DebtDirection, other int64) domain.Debt {
		t.Helper()
		d, err := s.Create(ctx, domain.CreateDebt{UserID: user, Direction: direction, Counterparty: "Вася", Amount: 500000, LentAt: start, AllowDuplicate: true})
		if err != nil {
			t.Fatal(err)
		}
		token, _, err := s.CreateInvite(ctx, d.ID, user)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Claim(ctx, token, other); err != nil {
			t.Fatal(err)
		}
		return d
	}
	dinner := invite(lender, domain.OwedToMe, borrower)
	if _, err := s.Accept(ctx, dinner.ID, borrower, true); err != nil {
		t.Fatal(err)
	}
	theirs, err := s.Balance(ctx, borrower, start)
	if err != nil || theirs.IOwe != 500000 || theirs.CashShift != 0 {
		t.Fatalf("borrower balance = %+v, err = %v", theirs, err)
	}
	payment, _, err := s.Repay(ctx, domain.CreateDebtPayment{UserID: borrower, DebtID: dinner.ID, Amount: 200000, PaidAt: start})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.ConfirmPayment(ctx, payment.ID, lender); err != nil {
		t.Fatal(err)
	}
	if theirs, err = s.Balance(ctx, borrower, start); err != nil || theirs.IOwe != 300000 || theirs.CashShift != -200000 {
		t.Fatalf("borrower balance after repay = %+v, err = %v", theirs, err)
	}
	mine, err := s.Balance(ctx, lender, start)
	if err != nil || mine.OwedToMe != 300000 || mine.CashShift != -300000 {
		t.Fatalf("lender balance = %+v, err = %v", mine, err)
	}

	borrowed := invite(borrower, domain.IOwe, lender)
	if _, err := s.Accept(ctx, borrowed.ID, lender, true); err != nil {
		t.Fatal(err)
	}
	if theirs, err = s.Balance(ctx, borrower, start); err != nil || theirs.IOwe != 800000 || theirs.CashShift != 300000 {
		t.Fatalf("paidFor from creditor must be ignored: %+v, err = %v", theirs, err)
	}
}

func TestOnlyConfirmedDebtsAreCounted(t *testing.T) {
	ctx := context.Background()
	s, _ := linkedService(t)
	draft, err := s.Create(ctx, domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 100000})
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.List(ctx, domain.DebtFilter{UserID: lender})
	if err != nil || len(list.Items) != 0 || len(list.Outgoing) != 0 || list.OwedToMe != 0 {
		t.Fatalf("draft is shown: list = %+v, err = %v", list, err)
	}
	if _, _, err := s.CreateInvite(ctx, draft.ID, lender); err != nil {
		t.Fatal(err)
	}
	list, err = s.List(ctx, domain.DebtFilter{UserID: lender})
	if err != nil || len(list.Items) != 0 || len(list.Outgoing) != 1 || list.OwedToMe != 0 {
		t.Fatalf("sent debt: list = %+v, err = %v", list, err)
	}
	s.now = func() time.Time { return time.Now().Add(inviteTTL + time.Hour) }
	list, err = s.List(ctx, domain.DebtFilter{UserID: lender})
	if err != nil || len(list.Outgoing) != 1 || !list.Outgoing[0].InviteExpired || len(list.Items) != 0 || list.OwedToMe != 0 {
		t.Fatalf("expired invite should stay in outgoing only: list = %+v, err = %v", list, err)
	}
	s.now = time.Now
	shared := confirmedDebt(t, s)
	list, err = s.List(ctx, domain.DebtFilter{UserID: lender})
	if err != nil || len(list.Items) != 1 || list.Items[0].ID != shared.ID || list.OwedToMe != 500000 {
		t.Fatalf("confirmed debt: list = %+v, err = %v", list, err)
	}
	balance, err := s.Balance(ctx, lender, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || balance.OwedToMe != 500000 {
		t.Fatalf("balance = %+v, err = %v", balance, err)
	}
}
