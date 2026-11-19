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

func TestMigrationSetsPendingCurrencyForExistingUsers(t *testing.T) {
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
	empty, set := time.Now().UnixNano(), time.Now().UnixNano()+1
	for _, id := range []int64{empty, set} {
		if err := store.UpsertUser(ctx, id, "currency"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.db(ctx).Exec(ctx, `UPDATE users SET input_currency='', input_currency_pending=FALSE WHERE telegram_id=$1`, empty); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db(ctx).Exec(ctx, `UPDATE users SET input_currency='GEL', input_currency_pending=FALSE WHERE telegram_id=$1`, set); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"up", "down"} {
		migration, err := os.ReadFile("../../../migrations/076_existing_users_pending_currency." + name + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.db(ctx).Exec(ctx, string(migration)); err != nil {
			t.Fatalf("migration %s: %v", name, err)
		}
		if name == "up" {
			got, err := store.InputCurrency(ctx, empty, false)
			if err != nil || !got.Pending {
				t.Fatalf("empty currency after up = %+v, err = %v", got, err)
			}
			got, err = store.InputCurrency(ctx, set, false)
			if err != nil || got.Pending || got.Code != "GEL" {
				t.Fatalf("set currency after up = %+v, err = %v", got, err)
			}
		} else {
			got, err := store.InputCurrency(ctx, empty, false)
			if err != nil || got.Pending {
				t.Fatalf("empty currency after down = %+v, err = %v", got, err)
			}
		}
	}
}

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
