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

func TestPostgresCreditPaymentIsScopedAndIdempotent(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	store, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	userID := time.Now().UnixNano()
	if err := store.UpsertUser(ctx, userID, "credit integration"); err != nil {
		t.Fatal(err)
	}
	credit, err := store.CreateCredit(ctx, domain.CreateCredit{UserID: userID, Name: "Ипотека", Amount: 3000000, DueDay: 31})
	if err != nil {
		t.Fatal(err)
	}
	if credit.ID <= 0 {
		t.Fatalf("invalid credit ID: %d", credit.ID)
	}
	today := time.Date(2027, time.February, 28, 0, 0, 0, 0, time.UTC)
	now := today.Add(10 * time.Hour)
	if err := store.EnsureDueCreditPayments(ctx, today, now); err != nil {
		t.Fatal(err)
	}
	payments, err := store.ClaimDueCreditPayments(ctx, today, now, 10)
	if err != nil || len(payments) != 1 || payments[0].DueAt.Format(domain.DateLayout) != "2027-02-28" {
		t.Fatalf("payments=%+v err=%v", payments, err)
	}
	payment := payments[0]
	if _, _, err := store.ConfirmCreditPayment(ctx, payment.ID, userID+1); !errors.Is(err, domain.ErrCreditPaymentNotFound) {
		t.Fatalf("other user confirmed payment: %v", err)
	}
	if err := store.MarkCreditPaymentSent(ctx, payment.ID, userID); err != nil {
		t.Fatal(err)
	}
	first, expense, err := store.ConfirmCreditPayment(ctx, payment.ID, userID)
	if err != nil {
		t.Fatal(err)
	}
	second, duplicate, err := store.ConfirmCreditPayment(ctx, payment.ID, userID)
	if err != nil || first.Status != domain.CreditPaymentPaid || second.ExpenseID == nil ||
		*second.ExpenseID != expense.ID || duplicate.ID != expense.ID {
		t.Fatalf("first=%+v second=%+v expenses=%+v/%+v err=%v", first, second, expense, duplicate, err)
	}
	var count int
	if err := store.pool.QueryRow(ctx, `SELECT count(*) FROM expenses WHERE user_id=$1 AND category=$2 AND spent_at=$3`,
		userID, domain.CreditCategory, today).Scan(&count); err != nil || count != 1 {
		t.Fatalf("credit expenses=%d err=%v", count, err)
	}
	if _, err := store.DeleteCredit(ctx, credit.ID, userID+1); !errors.Is(err, domain.ErrCreditNotFound) {
		t.Fatalf("other user deleted credit: %v", err)
	}
	if _, err := store.DeleteCredit(ctx, credit.ID, userID); err != nil {
		t.Fatal(err)
	}
	if err := store.pool.QueryRow(ctx, `SELECT count(*) FROM credit_payments WHERE credit_id=$1`, credit.ID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("payments of deleted credit=%d err=%v", count, err)
	}
	if err := store.pool.QueryRow(ctx, `SELECT count(*) FROM expenses WHERE id=$1`, expense.ID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("paid expense of deleted credit=%d err=%v", count, err)
	}
}
