package assistant

import (
	"context"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestChosenAccountPlacement(t *testing.T) {
	account := domain.Account{ID: 1, UserID: 7, Name: "TBC", Currency: "GEL"}
	wallets := &currencyWallets{accounts: []domain.AccountTotals{{Account: account}}}
	agent := &Agent{expenses: budget.New(memory.New(), time.UTC).WithAccounts(wallets)}
	ctx := WithChosenAccount(context.Background(), account.ID)

	tests := []struct {
		name     string
		currency string
		named    string
		chosen   bool
	}{
		{name: "валюта совпадает", currency: "GEL", chosen: true},
		{name: "явный счёт побеждает", currency: "GEL", named: "Основной"},
		{name: "другая валюта идёт мимо выбранного счёта", currency: "USD"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, id, err := agent.operationPlacement(ctx, 7, tt.currency, tt.named)
			if err != nil {
				t.Fatal(err)
			}
			if got := id != nil && *id == account.ID; got != tt.chosen {
				t.Fatalf("id=%v, ожидался выбранный счёт: %v", id, tt.chosen)
			}
		})
	}
}
