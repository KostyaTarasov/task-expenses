//go:build integration

package postgres

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestPostgresInviteChecksSnapshotAndSerializesRecipients(t *testing.T) {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	p, err := Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	owner := time.Now().UnixNano()
	first, second := owner+1, owner+2
	for _, id := range []int64{owner, first, second} {
		if err = p.UpsertUser(ctx, id, "Получатель"); err != nil {
			t.Fatal(err)
		}
	}
	defer func() {
		if _, err := p.pool.Exec(ctx, `DELETE FROM debts WHERE created_by=$1`, owner); err != nil {
			t.Error(err)
		}
		if _, err := p.pool.Exec(ctx, `DELETE FROM users WHERE telegram_id=ANY($1)`, []int64{owner, first, second}); err != nil {
			t.Error(err)
		}
	}()
	original, err := p.CreateDebt(ctx, domain.CreateDebt{UserID: owner, Direction: domain.OwedToMe, Counterparty: "Самвел", Amount: 1000, LentAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	amount := domain.Money(2000)
	if _, err = p.UpdateDebt(ctx, original.ID, owner, domain.UpdateDebt{Amount: &amount}); err != nil {
		t.Fatal(err)
	}
	if _, err = p.SetDebtInvite(ctx, original.ID, owner, domain.DebtInvite{Expected: &original, InviteeID: &first, Hash: "stale", ExpiresAt: time.Now().Add(time.Hour)}); !errors.Is(err, domain.ErrDebtChanged) {
		t.Fatalf("stale amount was invited: %v", err)
	}
	current, err := p.GetDebt(ctx, original.ID, owner)
	if err != nil {
		t.Fatal(err)
	}
	if current.Status != domain.DebtPersonal || current.InviteeID != nil || current.Amount != amount {
		t.Fatalf("stale operation changed debt: %+v", current)
	}
	var ready sync.WaitGroup
	ready.Add(2)
	type outcome struct {
		target int64
		err    error
	}
	results := make(chan outcome, 2)
	for _, target := range []int64{first, second} {
		go func(target int64) {
			ready.Done()
			ready.Wait()
			_, err := p.SetDebtInvite(ctx, current.ID, owner, domain.DebtInvite{Expected: &current, InviteeID: &target, Hash: fmt.Sprint("atomic-", target), ExpiresAt: time.Now().Add(time.Hour)})
			results <- outcome{target, err}
		}(target)
	}
	var winner int64
	for i := 0; i < 2; i++ {
		result := <-results
		if result.err == nil {
			if winner != 0 {
				t.Fatal("two recipients won")
			}
			winner = result.target
		} else if !errors.Is(result.err, domain.ErrDebtChanged) {
			t.Fatal(result.err)
		}
	}
	stored, err := p.GetDebt(ctx, current.ID, owner)
	if err != nil {
		t.Fatal(err)
	}
	if winner == 0 || stored.InviteeID == nil || *stored.InviteeID != winner {
		t.Fatalf("wrong stored recipient: winner=%d debt=%+v", winner, stored)
	}
}

func TestPostgresDebtsScopedByParty(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	p, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	stamp := time.Now().UnixNano()
	first, second := stamp, stamp+1
	for _, id := range []int64{first, second} {
		if err := p.UpsertUser(ctx, id, "debtor"); err != nil {
			t.Fatal(err)
		}
	}
	lent := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	due := time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)
	d, err := p.CreateDebt(ctx, domain.CreateDebt{UserID: first, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000, LentAt: lent, DueAt: &due, Comment: "до зарплаты"})
	if err != nil {
		t.Fatal(err)
	}
	if d.CreditorID == nil || *d.CreditorID != first || d.DebtorID != nil || d.CreatedBy != first || d.DueAt == nil || !d.DueAt.Equal(due) || d.Status != domain.DebtPersonal || d.Currency != "RUB" || d.CreatorName != "debtor" || len(d.Payments) != 0 {
		t.Fatalf("debt = %+v", d)
	}
	owe, err := p.CreateDebt(ctx, domain.CreateDebt{UserID: first, Direction: domain.IOwe, Counterparty: "Мама", Amount: 300000, LentAt: lent.AddDate(0, 0, 1)})
	if err != nil || owe.DebtorID == nil || *owe.DebtorID != first || owe.CreditorID != nil || owe.DueAt != nil {
		t.Fatalf("owe = %+v, err = %v", owe, err)
	}
	payment, err := p.AddDebtPayment(ctx, domain.CreateDebtPayment{UserID: first, DebtID: d.ID, Amount: 200000, PaidAt: lent.AddDate(0, 0, 5), Confirmed: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.AddDebtPayment(ctx, domain.CreateDebtPayment{UserID: second, DebtID: d.ID, Amount: 100, PaidAt: lent}); !errors.Is(err, domain.ErrDebtNotFound) {
		t.Fatalf("other user repaid: %v", err)
	}
	got, err := p.GetDebt(ctx, d.ID, first)
	if err != nil || got.ViewedBy(first).Repaid != 200000 || len(got.Payments) != 1 || got.Payments[0].ID != payment.ID || !got.Payments[0].Confirmed {
		t.Fatalf("got = %+v, err = %v", got, err)
	}
	if _, err := p.GetDebt(ctx, d.ID, second); !errors.Is(err, domain.ErrDebtNotFound) {
		t.Fatalf("other user read debt: %v", err)
	}
	comment := "чужой"
	if _, err := p.UpdateDebt(ctx, d.ID, second, domain.UpdateDebt{Comment: &comment}); !errors.Is(err, domain.ErrDebtNotFound) {
		t.Fatalf("other user updated debt: %v", err)
	}
	if _, err := p.DeleteDebtPayment(ctx, payment.ID, second, ""); !errors.Is(err, domain.ErrPaymentNotFound) {
		t.Fatalf("other user deleted payment: %v", err)
	}
	if _, err := p.DeleteDebt(ctx, d.ID, second, ""); !errors.Is(err, domain.ErrDebtNotFound) {
		t.Fatalf("other user deleted debt: %v", err)
	}
	if list, err := p.ListDebts(ctx, domain.DebtFilter{UserID: second, IncludeClosed: true}); err != nil || len(list) != 0 {
		t.Fatalf("other user list = %+v, err = %v", list, err)
	}
	amount, name := domain.Money(200000), "Василий"
	updated, err := p.UpdateDebt(ctx, d.ID, first, domain.UpdateDebt{Amount: &amount, Counterparty: &name})
	if err != nil || updated.Amount != 200000 || updated.Counterparty != "Василий" || updated.Comment != "до зарплаты" || len(updated.Payments) != 1 {
		t.Fatalf("updated = %+v, err = %v", updated, err)
	}
	open, err := p.ListDebts(ctx, domain.DebtFilter{UserID: first})
	if err != nil || len(open) != 1 || open[0].ID != owe.ID {
		t.Fatalf("open = %+v, err = %v", open, err)
	}
	all, err := p.ListDebts(ctx, domain.DebtFilter{UserID: first, IncludeClosed: true})
	if err != nil || len(all) != 2 || all[0].ID != d.ID || all[0].ViewedBy(first).Repaid != 200000 || len(all[0].Payments) != 1 || len(all[1].Payments) != 0 {
		t.Fatalf("all = %+v, err = %v", all, err)
	}
	if _, err := p.DeleteDebtPayment(ctx, payment.ID, first, domain.DebtConfirmed); !errors.Is(err, domain.ErrDebtChanged) {
		t.Fatalf("payment removed under another status: %v", err)
	}
	if removed, err := p.DeleteDebtPayment(ctx, payment.ID, first, domain.DebtPersonal); err != nil || removed.Amount != 200000 || removed.DebtID != d.ID {
		t.Fatalf("removed = %+v, err = %v", removed, err)
	}
	if _, err := p.AddDebtPayment(ctx, domain.CreateDebtPayment{UserID: first, DebtID: d.ID, Amount: 50000, PaidAt: lent, Confirmed: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpdateDebt(ctx, d.ID, first, domain.UpdateDebt{Comment: &comment, Status: domain.DebtConfirmed}); !errors.Is(err, domain.ErrDebtChanged) {
		t.Fatalf("debt updated under another status: %v", err)
	}
	if _, err := p.AddDebtPayment(ctx, domain.CreateDebtPayment{UserID: first, DebtID: d.ID, Amount: 100, PaidAt: lent, Status: domain.DebtPending}); !errors.Is(err, domain.ErrDebtChanged) {
		t.Fatalf("payment added under another status: %v", err)
	}
	if _, err := p.DeleteDebt(ctx, d.ID, first, domain.DebtPending); !errors.Is(err, domain.ErrDebtChanged) {
		t.Fatalf("debt deleted under another status: %v", err)
	}
	deleted, err := p.DeleteDebt(ctx, d.ID, first, domain.DebtPersonal)
	if err != nil || deleted.ID != d.ID || len(deleted.Payments) != 1 {
		t.Fatalf("deleted = %+v, err = %v", deleted, err)
	}
	if _, err := p.GetDebt(ctx, d.ID, first); !errors.Is(err, domain.ErrDebtNotFound) {
		t.Fatalf("deleted debt still readable: %v", err)
	}
	if _, err := p.DeleteDebt(ctx, owe.ID, first, ""); err != nil {
		t.Fatal(err)
	}
}

func TestPostgresDebtInviteAndPaymentConfirmation(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	p, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	stamp := time.Now().UnixNano()
	lender, borrower, stranger := stamp, stamp+1, stamp+2
	for id, name := range map[int64]string{lender: "Константин", borrower: "Вася"} {
		if err := p.UpsertUser(ctx, id, name); err != nil {
			t.Fatal(err)
		}
	}
	lent := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	d, err := p.CreateDebt(ctx, domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 50000, Currency: "GEL", LentAt: lent})
	if err != nil || d.Currency != "GEL" {
		t.Fatalf("debt = %+v, err = %v", d, err)
	}
	hash := fmt.Sprintf("hash-%d", stamp)
	until := time.Now().Add(time.Hour).UTC().Truncate(time.Microsecond)
	if _, err := p.SetDebtInvite(ctx, d.ID, borrower, domain.DebtInvite{Hash: hash, ExpiresAt: until}); !errors.Is(err, domain.ErrDebtNotFound) {
		t.Fatalf("non-creator set invite: %v", err)
	}
	invited, err := p.SetDebtInvite(ctx, d.ID, lender, domain.DebtInvite{Hash: hash, ExpiresAt: until})
	if err != nil || invited.Status != domain.DebtPersonal || invited.InviteUntil == nil || !invited.InviteUntil.Equal(until) {
		t.Fatalf("invited = %+v, err = %v", invited, err)
	}
	found, err := p.FindDebtInvite(ctx, hash)
	if err != nil || found.ID != d.ID {
		t.Fatalf("found = %+v, err = %v", found, err)
	}
	if _, err := p.FindDebtInvite(ctx, "missing"); !errors.Is(err, domain.ErrInviteNotFound) {
		t.Fatalf("missing invite err = %v", err)
	}
	pending, err := p.SetDebtInvite(ctx, d.ID, lender, domain.DebtInvite{InviteeID: &borrower, Hash: hash, ExpiresAt: until})
	if err != nil || pending.Status != domain.DebtPending || pending.InviteeID == nil || *pending.InviteeID != borrower {
		t.Fatalf("pending = %+v, err = %v", pending, err)
	}
	if _, err := p.GetDebt(ctx, d.ID, borrower); !errors.Is(err, domain.ErrDebtNotFound) {
		t.Fatalf("invitee became a party before accepting: %v", err)
	}
	invites, err := p.ListDebtInvites(ctx, borrower)
	if err != nil || len(invites) != 1 || invites[0].CreatorName != "Константин" || invites[0].InviteeName != "Вася" {
		t.Fatalf("invites = %+v, err = %v", invites, err)
	}
	if _, err := p.AcceptDebtInvite(ctx, d.ID, stranger, false); !errors.Is(err, domain.ErrInviteNotFound) {
		t.Fatalf("stranger accepted: %v", err)
	}
	rejected, err := p.RejectDebtInvite(ctx, d.ID, borrower)
	if err != nil || rejected.Status != domain.DebtDeclined || rejected.InviteeID != nil || rejected.InviteUntil != nil {
		t.Fatalf("rejected = %+v, err = %v", rejected, err)
	}
	for _, includeClosed := range []bool{false, true} {
		listed, err := p.ListDebts(ctx, domain.DebtFilter{UserID: lender, IncludeClosed: includeClosed})
		if err != nil || len(listed) != 0 {
			t.Fatalf("rejected debt listed (include closed %v): %+v, err = %v", includeClosed, listed, err)
		}
	}
	if _, err := p.SetDebtInvite(ctx, d.ID, lender, domain.DebtInvite{InviteeID: &borrower, Hash: hash, ExpiresAt: until}); err != nil {
		t.Fatal(err)
	}
	accepted, err := p.AcceptDebtInvite(ctx, d.ID, borrower, true)
	if err != nil || accepted.Status != domain.DebtConfirmed || accepted.DebtorID == nil || *accepted.DebtorID != borrower || accepted.InviteUntil != nil || !accepted.DebtorPaidFor {
		t.Fatalf("accepted = %+v, err = %v", accepted, err)
	}
	if accepted.PartnerName != "Вася" || accepted.ViewedBy(lender).Account != "Вася" {
		t.Fatalf("partner name = %q", accepted.PartnerName)
	}
	if view := accepted.ViewedBy(borrower); view.Direction != domain.IOwe || view.Counterparty != "Константин" {
		t.Fatalf("borrower view = %+v", view)
	}
	if _, err := p.SetDebtInvite(ctx, d.ID, lender, domain.DebtInvite{}); !errors.Is(err, domain.ErrDebtNotFound) {
		t.Fatalf("confirmed debt reset: %v", err)
	}
	label := "Костя"
	labelled, err := p.UpdateDebt(ctx, d.ID, borrower, domain.UpdateDebt{PartnerLabel: &label})
	if err != nil || labelled.PartnerLabel != "Костя" || labelled.Counterparty != "Вася" || labelled.ViewedBy(borrower).Counterparty != "Костя" {
		t.Fatalf("labelled = %+v, err = %v", labelled, err)
	}
	proposed, err := p.AddDebtPayment(ctx, domain.CreateDebtPayment{UserID: borrower, DebtID: d.ID, Amount: 20000, PaidAt: lent})
	if err != nil || proposed.Confirmed {
		t.Fatalf("proposed = %+v, err = %v", proposed, err)
	}
	if open, err := p.ListDebts(ctx, domain.DebtFilter{UserID: borrower}); err != nil || len(open) != 1 || open[0].ViewedBy(borrower).Unconfirmed != 20000 {
		t.Fatalf("open = %+v, err = %v", open, err)
	}
	if _, err := p.GetDebtPayment(ctx, proposed.ID, stranger); !errors.Is(err, domain.ErrPaymentNotFound) {
		t.Fatalf("stranger read payment: %v", err)
	}
	if _, err := p.ConfirmDebtPayment(ctx, proposed.ID, stranger); !errors.Is(err, domain.ErrPaymentNotFound) {
		t.Fatalf("stranger confirmed payment: %v", err)
	}
	confirmed, err := p.ConfirmDebtPayment(ctx, proposed.ID, lender)
	if err != nil || !confirmed.Confirmed {
		t.Fatalf("confirmed = %+v, err = %v", confirmed, err)
	}
	if _, err := p.AddDebtPayment(ctx, domain.CreateDebtPayment{UserID: lender, DebtID: d.ID, Amount: 30000, PaidAt: lent, Confirmed: true}); err != nil {
		t.Fatal(err)
	}
	if open, err := p.ListDebts(ctx, domain.DebtFilter{UserID: borrower}); err != nil || len(open) != 0 {
		t.Fatalf("closed debt listed: %+v, err = %v", open, err)
	}
	if _, err := p.DeleteDebt(ctx, d.ID, lender, ""); err != nil {
		t.Fatal(err)
	}
}

func TestPostgresParallelRepaymentsCannotOverpay(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	p, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	user := time.Now().UnixNano()
	if err := p.UpsertUser(ctx, user, "payer"); err != nil {
		t.Fatal(err)
	}
	for round := 0; round < 20; round++ {
		d, err := p.CreateDebt(ctx, domain.CreateDebt{UserID: user, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000, LentAt: time.Now()})
		if err != nil {
			t.Fatal(err)
		}
		errs := make(chan error, 2)
		start := make(chan struct{})
		for range 2 {
			go func() {
				<-start
				_, err := p.AddDebtPayment(ctx, domain.CreateDebtPayment{UserID: user, DebtID: d.ID, Amount: 400000, PaidAt: time.Now(), Confirmed: true})
				errs <- err
			}()
		}
		close(start)
		first, second := <-errs, <-errs
		overpaid := 0
		for _, err := range []error{first, second} {
			switch {
			case errors.Is(err, domain.ErrDebtOverpaid):
				overpaid++
			case err != nil:
				t.Fatal(err)
			}
		}
		if overpaid != 1 {
			t.Fatalf("round %d: %d of 2 payments refused; want exactly 1", round, overpaid)
		}
	}
}

func TestPostgresDebtInviteEvents(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	p, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	creator := time.Now().UnixNano()
	invitee, other := creator+1, creator+2
	if err := p.UpsertUser(ctx, creator, "creator"); err != nil {
		t.Fatal(err)
	}
	since := time.Now().Add(-time.Minute)
	for _, e := range []struct {
		to    int64
		event domain.InviteEvent
	}{{invitee, domain.InviteSent}, {other, domain.InviteSent}, {invitee, domain.InviteRejected}} {
		if err := p.AddDebtInviteEvent(ctx, creator, e.to, e.event); err != nil {
			t.Fatal(err)
		}
	}
	count := func(f domain.InviteEventFilter) int {
		t.Helper()
		n, err := p.CountDebtInviteEvents(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(domain.InviteEventFilter{CreatorID: creator, Event: domain.InviteSent, Since: since}); n != 2 {
		t.Fatalf("sent = %d", n)
	}
	if n := count(domain.InviteEventFilter{CreatorID: creator, InviteeID: &invitee, Event: domain.InviteRejected, Since: since}); n != 1 {
		t.Fatalf("rejected by invitee = %d", n)
	}
	if n := count(domain.InviteEventFilter{CreatorID: creator, InviteeID: &other, Event: domain.InviteRejected, Since: since}); n != 0 {
		t.Fatalf("rejected by other = %d", n)
	}
	if n := count(domain.InviteEventFilter{CreatorID: creator, Event: domain.InviteSent, Since: time.Now().Add(time.Minute)}); n != 0 {
		t.Fatalf("future window = %d", n)
	}
}

func TestPostgresDueDebts(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	p, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	user := time.Now().UnixNano()
	if err := p.UpsertUser(ctx, user, "reminder"); err != nil {
		t.Fatal(err)
	}
	today := time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)
	yesterday, tomorrow := today.AddDate(0, 0, -1), today.AddDate(0, 0, 1)
	create := func(due time.Time) int64 {
		t.Helper()
		d, err := p.CreateDebt(ctx, domain.CreateDebt{UserID: user, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 1000, LentAt: today.AddDate(0, -1, 0), DueAt: &due})
		if err != nil {
			t.Fatal(err)
		}
		return d.ID
	}
	late, soon, repaid := create(yesterday), create(tomorrow), create(yesterday)
	if _, err := p.AddDebtPayment(ctx, domain.CreateDebtPayment{UserID: user, DebtID: repaid, Amount: 1000, PaidAt: today, Confirmed: true}); err != nil {
		t.Fatal(err)
	}
	mine := func(day time.Time) []int64 {
		t.Helper()
		due, err := p.DueDebts(ctx, day)
		if err != nil {
			t.Fatal(err)
		}
		var ids []int64
		for _, d := range due {
			if d.CreatedBy == user {
				ids = append(ids, d.ID)
			}
		}
		return ids
	}
	if got := mine(today); len(got) != 1 || got[0] != late {
		t.Fatalf("due today = %v, want [%d]", got, late)
	}
	if got := mine(tomorrow); len(got) != 2 || got[0] != late || got[1] != soon {
		t.Fatalf("due tomorrow = %v, want [%d %d]", got, late, soon)
	}
	reminded := func() bool {
		t.Helper()
		users, err := p.RemindedUsers(ctx, today)
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range users {
			if id == user {
				return true
			}
		}
		return false
	}
	if reminded() {
		t.Fatal("reminded before marking")
	}
	for range 2 {
		if err := p.MarkUserReminded(ctx, user, today); err != nil {
			t.Fatal(err)
		}
	}
	if !reminded() {
		t.Fatal("mark was not stored")
	}
	if users, err := p.RemindedUsers(ctx, tomorrow); err != nil || len(users) != 0 {
		t.Fatalf("tomorrow reminded = %v, err = %v", users, err)
	}
}

func TestPostgresAmountChangeCannotUndercutRepayments(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	p, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	user := time.Now().UnixNano()
	if err := p.UpsertUser(ctx, user, "payer"); err != nil {
		t.Fatal(err)
	}
	for round := 0; round < 20; round++ {
		d, err := p.CreateDebt(ctx, domain.CreateDebt{UserID: user, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000, LentAt: time.Now()})
		if err != nil {
			t.Fatal(err)
		}
		start := make(chan struct{})
		paid, changed := make(chan error, 1), make(chan error, 1)
		go func() {
			<-start
			_, err := p.AddDebtPayment(ctx, domain.CreateDebtPayment{UserID: user, DebtID: d.ID, Amount: 400000, PaidAt: time.Now(), Confirmed: true})
			paid <- err
		}()
		go func() {
			<-start
			less := domain.Money(300000)
			_, err := p.UpdateDebt(ctx, d.ID, user, domain.UpdateDebt{Amount: &less})
			changed <- err
		}()
		close(start)
		payErr, updateErr := <-paid, <-changed
		if payErr != nil && !errors.Is(payErr, domain.ErrDebtOverpaid) || updateErr != nil && !errors.Is(updateErr, domain.ErrDebtBelowRepaid) {
			t.Fatalf("round %d: payment err = %v, update err = %v", round, payErr, updateErr)
		}
		got, err := p.GetDebt(ctx, d.ID, user)
		if err != nil {
			t.Fatal(err)
		}
		if repaid := got.ViewedBy(user).Repaid; repaid > got.Amount {
			t.Fatalf("round %d: repaid %d over amount %d", round, repaid, got.Amount)
		}
	}
}
