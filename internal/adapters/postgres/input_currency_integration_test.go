//go:build integration

package postgres

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestInputCurrencyCreatesAndReusesAnOwnedWallet(t *testing.T) {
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
	user, other := time.Now().UnixNano(), time.Now().UnixNano()+1
	for _, id := range []int64{user, other} {
		if err := store.UpsertUser(ctx, id, "currency"); err != nil {
			t.Fatal(err)
		}
	}
	service := budget.New(store, time.UTC).WithRates(receiptRates{}).WithAccounts(store).WithInputCurrency(store)
	if setting, err := service.InputCurrency(ctx, user); err != nil || !setting.Pending {
		t.Fatalf("new account setting = %+v, err = %v", setting, err)
	}
	foreign, err := service.CreateAccount(ctx, domain.CreateAccount{UserID: other, Name: "Кошелёк GEL", Currency: "GEL"})
	if err != nil {
		t.Fatal(err)
	}
	first, err := service.SetInputCurrency(ctx, user, "GEL", true)
	if err != nil || first.Pending || first.AccountID == nil || *first.AccountID == foreign.ID {
		t.Fatalf("first setting = %+v, err = %v", first, err)
	}
	if _, err := service.SetInputCurrency(ctx, user, "RUB", false); err != nil {
		t.Fatal(err)
	}
	next, err := service.SetInputCurrency(ctx, user, "GEL", false)
	if err != nil || next.AccountID == nil || *next.AccountID != *first.AccountID {
		t.Fatalf("wallet was not reused: %+v, err = %v", next, err)
	}
	if setting, err := service.InputCurrency(ctx, other); err != nil || !setting.Pending || setting.AccountID != nil {
		t.Fatalf("other setting = %+v, err = %v", setting, err)
	}
}
