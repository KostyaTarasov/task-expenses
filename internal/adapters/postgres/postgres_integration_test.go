//go:build integration

package postgres

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestPostgresCRUDAndIsolation(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	p, err := Open(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	stamp := time.Now().UnixNano()
	first, second := stamp, stamp+1
	if err := p.UpsertUser(context.Background(), first, "first"); err != nil {
		t.Fatal(err)
	}
	if err := p.UpsertUser(context.Background(), second, "second"); err != nil {
		t.Fatal(err)
	}
	e, err := p.CreateExpense(context.Background(), domain.CreateExpense{UserID: first, Amount: 100, Category: domain.Food, SpentAt: time.Now(), Comment: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.GetExpense(context.Background(), e.ID, &second); err != domain.ErrNotFound {
		t.Fatalf("other user can read: %v", err)
	}
	list, err := p.ListExpenses(context.Background(), domain.ExpenseFilter{UserID: &first})
	if err != nil || list.TotalCount < 1 || list.TotalAmount < 100 {
		t.Fatalf("list=%+v err=%v", list, err)
	}
	if _, err := p.DeleteExpense(context.Background(), e.ID, &first); err != nil {
		t.Fatal(err)
	}
}
