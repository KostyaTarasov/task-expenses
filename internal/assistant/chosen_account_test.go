package assistant

import (
	"context"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestChosenAccountWinsWhenNoneNamed(t *testing.T) {
	ctx := context.Background()
	account := domain.Account{ID: 1, UserID: 7, Name: "TBC", Currency: "GEL"}
	wallets := &currencyWallets{accounts: []domain.AccountTotals{{Account: account}}}
	agent := &Agent{expenses: budget.New(memory.New(), time.UTC).WithAccounts(wallets)}

	_, id, err := agent.operationPlacement(WithChosenAccount(ctx, account.ID), 7, "GEL", "")
	if err != nil || id == nil || *id != account.ID {
		t.Fatalf("id=%v err=%v", id, err)
	}
	explicit := int64(0)
	_, id, err = agent.operationPlacement(WithChosenAccount(ctx, account.ID), 7, "GEL", "Основной")
	if err != nil || id == nil || *id != explicit {
		t.Fatalf("явный счёт должен победить: id=%v err=%v", id, err)
	}
}
