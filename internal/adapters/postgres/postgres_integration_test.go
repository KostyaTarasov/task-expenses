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

func TestPostgresHouseholdCategoryStoresAndFiltersSeparately(t *testing.T) {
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
	userID := time.Now().UnixNano()
	if err = p.UpsertUser(ctx, userID, "Категории"); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := p.pool.Exec(ctx, `DELETE FROM expenses WHERE user_id=$1`, userID); err != nil {
			t.Error(err)
		}
		if _, err := p.pool.Exec(ctx, `DELETE FROM users WHERE telegram_id=$1`, userID); err != nil {
			t.Error(err)
		}
	}()
	for _, category := range []domain.Category{domain.Food, domain.Housing, domain.Household} {
		if _, err = p.CreateExpense(ctx, domain.CreateExpense{UserID: userID, Amount: 10000, Category: category, SpentAt: time.Now(), Comment: "Проверка"}); err != nil {
			t.Fatal(err)
		}
	}
	category := domain.Household
	result, err := p.ListExpenses(ctx, domain.ExpenseFilter{UserID: &userID, Category: &category})
	if err != nil || result.TotalCount != 1 || result.TotalAmount != 10000 || result.Items[0].Category != domain.Household {
		t.Fatalf("household filter=%+v err=%v", result, err)
	}
	all, err := p.ListExpenses(ctx, domain.ExpenseFilter{UserID: &userID})
	if err != nil || all.TotalCount != 3 || all.TotalAmount != 30000 {
		t.Fatalf("other categories changed: %+v err=%v", all, err)
	}
}
