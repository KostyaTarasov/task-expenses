//go:build integration

package postgres

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/receipt"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type receiptRates struct{}

func (receiptRates) Rate(_ context.Context, currency string, _ time.Time) (domain.Price, error) {
	switch currency {
	case "GEL":
		return 2_000_000_000, nil
	case "USD":
		return 10_000_000_000, nil
	}
	return 0, errors.New("unknown currency")
}

func TestPostgresReceiptQuotaIgnoresEmptyDrafts(t *testing.T) {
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
	user := time.Now().UnixNano()
	if err = p.UpsertUser(ctx, user, "Чек"); err != nil {
		t.Fatal(err)
	}
	defer func() {
		for _, query := range []string{`DELETE FROM receipt_drafts WHERE user_id=$1`, `DELETE FROM users WHERE telegram_id=$1`} {
			if _, err := p.pool.Exec(ctx, query, user); err != nil {
				t.Error(err)
			}
		}
	}()
	s := receipt.New(p)
	for i := 0; i < 20; i++ {
		if _, err = s.Create(ctx, user, domain.ReceiptInput{}); err != nil {
			t.Fatalf("empty draft %d: %v", i, err)
		}
	}
	if _, err = p.pool.Exec(ctx, `UPDATE receipt_drafts SET created_at=created_at-interval '2 hours' WHERE user_id=$1`, user); err != nil {
		t.Fatal(err)
	}
	in := domain.ReceiptInput{Currency: "RUB", Total: 3000, Participants: []string{"Я"}, Items: []domain.ReceiptItem{{ID: "a", Name: "Чай", Amount: 3000}}}
	if _, err = s.Create(ctx, user, in); err != nil {
		t.Fatalf("non-empty draft after 20 empty ones: %v", err)
	}
}
func TestPostgresReceiptCommitIsAtomicIdempotentAndPreservesMoney(t *testing.T) {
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
	user := time.Now().UnixNano()
	if err = p.UpsertUser(ctx, user, "Чек"); err != nil {
		t.Fatal(err)
	}
	defer func() {
		for _, query := range []string{`DELETE FROM receipt_drafts WHERE user_id=$1`, `DELETE FROM expenses WHERE user_id=$1`, `DELETE FROM debts WHERE created_by=$1`, `DELETE FROM accounts WHERE user_id=$1`, `DELETE FROM users WHERE telegram_id=$1`} {
			if _, err := p.pool.Exec(ctx, query, user); err != nil {
				t.Error(err)
			}
		}
	}()
	day := time.Date(2026, 10, 28, 0, 0, 0, 0, time.UTC)
	account, err := p.CreateAccount(ctx, domain.CreateAccount{UserID: user, Name: "USD карта", Currency: "USD", OpenedAt: day})
	if err != nil {
		t.Fatal(err)
	}
	expenses := budget.New(p, time.UTC).WithAccounts(p).WithRates(receiptRates{})
	s := receipt.New(p).WithAccounts(expenses).WithRates(receiptRates{})
	in := domain.ReceiptInput{Currency: "GEL", Date: domain.Date{Time: day}, Total: 3001, Participants: []string{"Я", "Вася"}, Shares: []domain.Money{1001, 2000}, AccountID: &account.ID}
	draft, err := s.Create(ctx, user, in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Get(ctx, draft.ID, user+1); !errors.Is(err, domain.ErrReceiptNotFound) {
		t.Fatalf("other owner=%v", err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := s.Commit(ctx, draft.ID, user, 1)
			if err != nil || result.Expense == nil || result.Expense.Amount != 20020 || result.Expense.AccountAmount == nil || *result.Expense.AccountAmount != 200 || len(result.Debts) != 1 || result.Debts[0].Amount != 2000 {
				t.Errorf("commit=%+v err=%v", result, err)
			}
		}()
	}
	wg.Wait()
	restored, err := s.Get(ctx, draft.ID, user)
	if err != nil || restored.Result == nil || restored.Result.Expense.Amount != 20020 || *restored.Result.Expense.AccountAmount != 200 || restored.Result.Debts[0].Amount != 2000 || restored.Result.Debts[0].Remaining != 2000 {
		t.Fatalf("restored=%+v err=%v", restored, err)
	}
	var count int
	if err = p.pool.QueryRow(ctx, `SELECT count(*) FROM expenses WHERE user_id=$1`, user).Scan(&count); err != nil || count != 1 {
		t.Fatalf("expense count=%d err=%v", count, err)
	}
	if err = p.pool.QueryRow(ctx, `SELECT count(*) FROM debts WHERE created_by=$1`, user).Scan(&count); err != nil || count != 1 {
		t.Fatalf("debt count=%d err=%v", count, err)
	}
	rollback, err := s.Create(ctx, user, in)
	if err != nil {
		t.Fatal(err)
	}
	bad := domain.ReceiptWrites{Expense: &domain.CreateExpense{UserID: user, Amount: 100, Category: domain.Cafes, SpentAt: day}, Debts: []domain.CreateDebt{{UserID: user, Direction: domain.OwedToMe, Counterparty: "Петя", Amount: 0, Currency: "RUB", LentAt: day}}}
	if _, err = p.CommitReceipt(ctx, rollback.ID, user, 1, bad, time.Now()); err == nil {
		t.Fatal("invalid second write succeeded")
	}
	if err = p.pool.QueryRow(ctx, `SELECT count(*) FROM expenses WHERE user_id=$1`, user).Scan(&count); err != nil || count != 1 {
		t.Fatalf("partial expense after rollback count=%d err=%v", count, err)
	}
	got, err := s.Get(ctx, rollback.ID, user)
	if err != nil || got.Status != "draft" || got.Result != nil {
		t.Fatalf("failed draft changed=%+v err=%v", got, err)
	}
}
