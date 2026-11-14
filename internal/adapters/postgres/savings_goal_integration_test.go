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
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestSavingsGoalUsesOnlyCurrentBalanceAndOwnActiveAccount(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	store, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	user := time.Now().UnixNano()
	for _, id := range []int64{user, user + 1} {
		if err := store.UpsertUser(ctx, id, "savings-test"); err != nil {
			t.Fatal(err)
		}
	}
	service := budget.New(store, time.UTC).WithAccounts(store).WithSavingsGoals(store)
	day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	createAccount := func(id int64, name string) domain.Account {
		t.Helper()
		account, err := service.CreateAccount(ctx, domain.CreateAccount{UserID: id, Name: name, OpeningBalance: 10000, OpenedAt: day})
		if err != nil {
			t.Fatal(err)
		}
		return account
	}
	first := createAccount(user, "Резерв")
	second := createAccount(user, "Поездка")
	foreign := createAccount(user+1, "Чужой")
	target := domain.Money(30000)
	if err := service.SetSavingsGoal(ctx, user, first.ID, target); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		accountID int64
		amount    domain.Money
		want      error
	}{
		{0, target, domain.ErrValidation},
		{first.ID, 0, domain.ErrValidation},
		{foreign.ID, target, domain.ErrAccountNotFound},
	} {
		if err := service.SetSavingsGoal(ctx, user, tc.accountID, tc.amount); !errors.Is(err, tc.want) {
			t.Fatalf("account = %d, amount = %v, err = %v, want %v", tc.accountID, tc.amount, err, tc.want)
		}
	}
	if _, err := service.CreateTransfer(ctx, domain.CreateTransfer{UserID: user, ToAccountID: first.ID, Amount: 5000, MadeAt: day}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Create(ctx, domain.CreateExpense{UserID: user, AccountID: &first.ID, Amount: 1500, Category: domain.Food, SpentAt: day}); err != nil {
		t.Fatal(err)
	}
	balances, err := service.AccountBalances(ctx, &user)
	if err != nil || len(balances.Items) != 2 {
		t.Fatalf("счета: %+v, %v", balances, err)
	}
	if account := balances.Items[0]; account.ID != first.ID || account.SavingsTarget == nil || *account.SavingsTarget != target || account.Balance != 13500 {
		t.Fatalf("цель и обновлённый остаток: %+v", account)
	}
	var wg sync.WaitGroup
	errCh := make(chan error, 2)
	for _, account := range []domain.Account{first, second} {
		wg.Go(func() { errCh <- service.SetSavingsGoal(ctx, user, account.ID, target) })
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			t.Fatal(err)
		}
	}
	balances, err = service.AccountBalances(ctx, &user)
	if err != nil || len(balances.Items) != 2 || (balances.Items[0].SavingsTarget == nil) == (balances.Items[1].SavingsTarget == nil) {
		t.Fatalf("после параллельной записи должна остаться одна цель: %+v, %v", balances, err)
	}
	if err := service.SetSavingsGoal(ctx, user, second.ID, target); err != nil {
		t.Fatal(err)
	}
	archived := true
	if account, err := service.UpdateAccount(ctx, second.ID, &user, domain.UpdateAccount{Archived: &archived}); err != nil || account.SavingsTarget != nil {
		t.Fatalf("при архивировании цель должна сниматься: %+v, %v", account, err)
	}
	if err := service.SetSavingsGoal(ctx, user, second.ID, target); !errors.Is(err, domain.ErrAccountNotFound) {
		t.Fatalf("цель привязалась к архивному счёту: %v", err)
	}
	if err := service.SetSavingsGoal(ctx, user, first.ID, target); err != nil {
		t.Fatal(err)
	}
	if err := service.RemoveSavingsGoal(ctx, user); err != nil {
		t.Fatal(err)
	}
	if account, err := store.GetAccount(ctx, first.ID, &user); err != nil || account.SavingsTarget != nil {
		t.Fatalf("цель не снята: %+v, %v", account, err)
	}
}
