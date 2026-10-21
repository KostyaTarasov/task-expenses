//go:build integration

package postgres

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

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
	if d.CreditorID == nil || *d.CreditorID != first || d.DebtorID != nil || d.CreatedBy != first || d.DueAt == nil || !d.DueAt.Equal(due) || d.Repaid != 0 || len(d.Payments) != 0 {
		t.Fatalf("debt = %+v", d)
	}
	owe, err := p.CreateDebt(ctx, domain.CreateDebt{UserID: first, Direction: domain.IOwe, Counterparty: "Мама", Amount: 300000, LentAt: lent.AddDate(0, 0, 1)})
	if err != nil || owe.DebtorID == nil || *owe.DebtorID != first || owe.CreditorID != nil || owe.DueAt != nil {
		t.Fatalf("owe = %+v, err = %v", owe, err)
	}
	payment, err := p.AddDebtPayment(ctx, domain.CreateDebtPayment{UserID: first, DebtID: d.ID, Amount: 200000, PaidAt: lent.AddDate(0, 0, 5)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.AddDebtPayment(ctx, domain.CreateDebtPayment{UserID: second, DebtID: d.ID, Amount: 100, PaidAt: lent}); !errors.Is(err, domain.ErrDebtNotFound) {
		t.Fatalf("other user repaid: %v", err)
	}
	got, err := p.GetDebt(ctx, d.ID, first)
	if err != nil || got.Repaid != 200000 || len(got.Payments) != 1 || got.Payments[0].ID != payment.ID {
		t.Fatalf("got = %+v, err = %v", got, err)
	}
	if _, err := p.GetDebt(ctx, d.ID, second); !errors.Is(err, domain.ErrDebtNotFound) {
		t.Fatalf("other user read debt: %v", err)
	}
	comment := "чужой"
	if _, err := p.UpdateDebt(ctx, d.ID, second, domain.UpdateDebt{Comment: &comment}); !errors.Is(err, domain.ErrDebtNotFound) {
		t.Fatalf("other user updated debt: %v", err)
	}
	if _, err := p.DeleteDebtPayment(ctx, payment.ID, second); !errors.Is(err, domain.ErrPaymentNotFound) {
		t.Fatalf("other user deleted payment: %v", err)
	}
	if _, err := p.DeleteDebt(ctx, d.ID, second); !errors.Is(err, domain.ErrDebtNotFound) {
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
	if err != nil || len(all) != 2 || all[0].ID != d.ID || all[0].Repaid != 200000 || len(all[0].Payments) != 1 || len(all[1].Payments) != 0 {
		t.Fatalf("all = %+v, err = %v", all, err)
	}
	if removed, err := p.DeleteDebtPayment(ctx, payment.ID, first); err != nil || removed.Amount != 200000 || removed.DebtID != d.ID {
		t.Fatalf("removed = %+v, err = %v", removed, err)
	}
	if _, err := p.AddDebtPayment(ctx, domain.CreateDebtPayment{UserID: first, DebtID: d.ID, Amount: 50000, PaidAt: lent}); err != nil {
		t.Fatal(err)
	}
	deleted, err := p.DeleteDebt(ctx, d.ID, first)
	if err != nil || deleted.ID != d.ID || len(deleted.Payments) != 1 {
		t.Fatalf("deleted = %+v, err = %v", deleted, err)
	}
	if _, err := p.GetDebt(ctx, d.ID, first); !errors.Is(err, domain.ErrDebtNotFound) {
		t.Fatalf("deleted debt still readable: %v", err)
	}
	if _, err := p.DeleteDebt(ctx, owe.ID, first); err != nil {
		t.Fatal(err)
	}
}
