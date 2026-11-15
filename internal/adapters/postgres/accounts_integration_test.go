//go:build integration

package postgres

import (
	"context"
	"errors"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestAccountsAndTransfers(t *testing.T) {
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
	user, other := time.Now().UnixNano(), time.Now().UnixNano()+1
	for _, id := range []int64{user, other} {
		if err := p.UpsertUser(ctx, id, "accounts"); err != nil {
			t.Fatal(err)
		}
	}
	day := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	gel, err := p.CreateAccount(ctx, domain.CreateAccount{UserID: user, Name: "TBC", Currency: "GEL", OpeningBalance: 100000, OpeningRUB: 3000000, OpenedAt: day})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.CreateAccount(ctx, domain.CreateAccount{UserID: user, Name: "tbc", Currency: "USD", OpenedAt: day}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("duplicate name err = %v", err)
	}
	if _, err := p.GetAccount(ctx, gel.ID, &other); !errors.Is(err, domain.ErrAccountNotFound) {
		t.Fatalf("other user reads account: %v", err)
	}
	expense, err := p.CreateExpense(ctx, domain.CreateExpense{UserID: user, Amount: 60000, Category: domain.Food, SpentAt: day, AccountID: &gel.ID, AccountAmount: 2000})
	if err != nil || expense.AccountID == nil || *expense.AccountID != gel.ID || *expense.AccountAmount != 2000 {
		t.Fatalf("expense = %+v, err = %v", expense, err)
	}
	main := int64(0)
	moved, err := p.UpdateExpense(ctx, expense.ID, &user, domain.UpdateExpense{AccountID: &main})
	if err != nil || moved.AccountID != nil || moved.AccountAmount != nil {
		t.Fatalf("moved = %+v, err = %v", moved, err)
	}
	amount := domain.Money(2000)
	if _, err := p.UpdateExpense(ctx, expense.ID, &user, domain.UpdateExpense{AccountID: &gel.ID, AccountAmount: &amount}); err != nil {
		t.Fatal(err)
	}
	result, err := p.CreateTransfer(ctx, domain.NewTransfer{
		CreateTransfer: domain.CreateTransfer{UserID: user, ToAccountID: gel.ID, Amount: 10000000, Fee: 50000, Received: 320000, Rate: 3125000000, MadeAt: day},
		FromRUB:        10050000, ToRUB: 9600000,
		Expense: &domain.CreateExpense{UserID: user, Amount: 450000, Category: domain.TransferFees, SpentAt: day, Comment: "потеря"},
	})
	if err != nil {
		t.Fatal(err)
	}
	tr := result.Transfer
	if tr.FromAccountID != nil || tr.FromName != domain.MainAccountName || tr.FromCurrency != "RUB" || tr.ToName != "TBC" || tr.ToCurrency != "GEL" || tr.Rate == nil || *tr.Rate != 3125000000 || tr.Loss != 450000 {
		t.Fatalf("transfer = %+v", tr)
	}
	if result.Expense == nil || result.Expense.TransferID == nil || *result.Expense.TransferID != tr.ID || result.Expense.AccountID != nil {
		t.Fatalf("loss expense = %+v", result.Expense)
	}
	back, err := p.CreateTransfer(ctx, domain.NewTransfer{
		CreateTransfer: domain.CreateTransfer{UserID: user, FromAccountID: gel.ID, Amount: 10000, Received: 300000, MadeAt: day},
		FromRUB:        300000, ToRUB: 300000,
	})
	if err != nil || back.Transfer.Rate != nil || back.Transfer.ToName != domain.MainAccountName {
		t.Fatalf("back = %+v, err = %v", back, err)
	}
	totals, err := p.ListAccounts(ctx, &user)
	if err != nil || len(totals) != 1 {
		t.Fatalf("totals = %+v, err = %v", totals, err)
	}
	// 1 000 ₾ − 20 ₾ трата + 3 200 ₾ перевод − 100 ₾ обратно = 4 080 ₾.
	if got := totals[0]; got.Balance() != 408000 || got.BookedRUB() != 3000000-60000+9600000-300000 {
		t.Fatalf("totals = %+v, balance = %v, booked = %v", got, got.Balance(), got.BookedRUB())
	}
	list, err := p.ListTransfers(ctx, domain.TransferFilter{UserID: &user})
	if err != nil || list.TotalCount != 2 || len(list.Items) != 2 {
		t.Fatalf("transfers = %+v, err = %v", list, err)
	}
	if _, err := p.DeleteAccount(ctx, gel.ID, &user); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("delete used account err = %v", err)
	}
	if _, err := p.DeleteTransfer(ctx, tr.ID, &other); !errors.Is(err, domain.ErrTransferNotFound) {
		t.Fatalf("other user deletes transfer: %v", err)
	}
	if _, err := p.DeleteTransfer(ctx, tr.ID, &user); err != nil {
		t.Fatal(err)
	}
	if _, err := p.GetExpense(ctx, result.Expense.ID, &user); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("loss expense survived transfer deletion: %v", err)
	}
	archived := true
	if updated, err := p.UpdateAccount(ctx, gel.ID, &user, domain.UpdateAccount{Archived: &archived}); err != nil || !updated.Archived {
		t.Fatalf("archive = %+v, err = %v", updated, err)
	}
	if _, err := p.CreateAccount(ctx, domain.CreateAccount{UserID: user, Name: "TBC", Currency: "GEL", OpenedAt: day}); err != nil {
		t.Fatalf("archived name must be free: %v", err)
	}
	empty, err := p.CreateAccount(ctx, domain.CreateAccount{UserID: user, Name: "Пустой", Currency: "RUB", OpenedAt: day})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DeleteAccount(ctx, empty.ID, &user); err != nil {
		t.Fatalf("delete empty account: %v", err)
	}
}

func TestTransferWithNewDestinationIsAtomic(t *testing.T) {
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
	if err := store.UpsertUser(ctx, user, "transfer destination"); err != nil {
		t.Fatal(err)
	}
	service := budget.New(store, time.UTC).WithAccounts(store).WithRates(operationDisplayRates{})
	input := domain.CreateTransfer{UserID: user, Amount: 50000, Received: 19011, IdempotencyKey: "exchange-confirmation",
		Destination: &domain.CreateAccount{Name: "Walt", Currency: "USDT"},
	}
	prepared, err := service.PrepareTransfer(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	prepared.ToRUB = -1
	if _, err := store.CreateTransfer(ctx, prepared); err == nil {
		t.Fatal("invalid transfer unexpectedly saved")
	}
	if accounts, err := store.ListAccounts(ctx, &user); err != nil || len(accounts) != 0 {
		t.Fatalf("orphan account after rollback: %+v, %v", accounts, err)
	}
	first, err := service.CreateTransfer(ctx, input)
	if err != nil || first.Transfer.ID <= 0 || first.Transfer.ToName != "Walt" || first.Transfer.ToCurrency != "USDT" {
		t.Fatalf("first = %+v, err = %v", first, err)
	}
	again, err := service.CreateTransfer(ctx, input)
	if err != nil || first.Transfer.ID != again.Transfer.ID {
		t.Fatalf("repeat = %+v, err = %v", again, err)
	}
	accounts, err := store.ListAccounts(ctx, &user)
	if err != nil || len(accounts) != 1 || accounts[0].OpeningBalance != 0 || accounts[0].Balance() != input.Received {
		t.Fatalf("accounts = %+v, err = %v", accounts, err)
	}
}

func TestOperationAccountsForHoldingsDepositsAndDebts(t *testing.T) {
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
	lender, borrower := time.Now().UnixNano(), time.Now().UnixNano()+1
	for _, id := range []int64{lender, borrower} {
		if err := p.UpsertUser(ctx, id, "operations"); err != nil {
			t.Fatal(err)
		}
	}
	day := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	usd, err := p.CreateAccount(ctx, domain.CreateAccount{UserID: lender, Name: "Доллары", Currency: "USD", OpenedAt: day})
	if err != nil {
		t.Fatal(err)
	}
	gel, err := p.CreateAccount(ctx, domain.CreateAccount{UserID: borrower, Name: "TBC", Currency: "GEL", OpenedAt: day})
	if err != nil {
		t.Fatal(err)
	}
	holding, err := p.CreateHolding(ctx, domain.CreateHolding{UserID: lender, AssetType: domain.CryptoAsset, Ticker: "ETH", Quantity: 100000000, Cost: 50000, CostCurrency: domain.USD, BoughtAt: day, AccountID: &usd.ID})
	if err != nil || holding.AccountID == nil || *holding.AccountID != usd.ID {
		t.Fatalf("holding = %+v, err = %v", holding, err)
	}
	main := int64(0)
	if moved, err := p.UpdateHolding(ctx, holding.ID, &lender, domain.UpdateHolding{AccountID: &main}); err != nil || moved.AccountID != nil {
		t.Fatalf("moved holding = %+v, err = %v", moved, err)
	}
	deposit, err := p.CreateDeposit(ctx, domain.CreateDeposit{UserID: lender, Principal: 30000, Currency: "USD", RateBP: 500, OpenedAt: day, Payout: domain.PayoutMonthly, AccountID: &usd.ID})
	if err != nil || deposit.AccountID == nil || *deposit.AccountID != usd.ID {
		t.Fatalf("deposit = %+v, err = %v", deposit, err)
	}
	if _, err := p.DeleteAccount(ctx, usd.ID, &lender); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("delete account with a deposit err = %v", err)
	}

	debt, err := p.CreateDebt(ctx, domain.CreateDebt{UserID: lender, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 10000, Currency: "USD", LentAt: day, AccountID: &usd.ID})
	if err != nil || debt.CreditorAccountID == nil || *debt.CreditorAccountID != usd.ID || debt.DebtorAccountID != nil {
		t.Fatalf("debt = %+v, err = %v; want the creditor side on the dollar account", debt, err)
	}
	if _, err := p.SetDebtInvite(ctx, debt.ID, lender, domain.DebtInvite{InviteeID: &borrower, Hash: "accounts-" + time.Now().Format("150405.000000000"), ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.AcceptDebtInvite(ctx, debt.ID, borrower, false); err != nil {
		t.Fatal(err)
	}
	updated, err := p.UpdateDebt(ctx, debt.ID, borrower, domain.UpdateDebt{AccountID: &gel.ID})
	if err != nil || updated.DebtorAccountID == nil || *updated.DebtorAccountID != gel.ID || updated.CreditorAccountID == nil || *updated.CreditorAccountID != usd.ID {
		t.Fatalf("debt = %+v, err = %v; each side must keep its own account", updated, err)
	}
	cleared, err := p.UpdateDebt(ctx, debt.ID, lender, domain.UpdateDebt{AccountID: &main})
	if err != nil || cleared.CreditorAccountID != nil || cleared.DebtorAccountID == nil {
		t.Fatalf("debt = %+v, err = %v; only the lender's side moves to the main account", cleared, err)
	}
}

func TestTransferIdempotencyIsScopedAndKeepsOneCashMovement(t *testing.T) {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	store, err := Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	user := time.Now().UnixNano()
	if err := store.UpsertUser(ctx, user, "idempotent transfer"); err != nil {
		t.Fatal(err)
	}
	service := budget.New(store, time.UTC).WithAccounts(store)
	account, err := service.CreateAccount(ctx, domain.CreateAccount{UserID: user, Name: "Test RUB", Currency: "RUB"})
	if err != nil {
		t.Fatal(err)
	}
	request := domain.CreateTransfer{IdempotencyKey: "same-form-submit", UserID: user, FromAccountID: 0, ToAccountID: account.ID, Amount: 10000, Fee: 100}
	results := make(chan domain.TransferResult, 2)
	var done sync.WaitGroup
	for i := 0; i < 2; i++ {
		done.Add(1)
		go func() {
			defer done.Done()
			result, err := service.CreateTransfer(ctx, request)
			if err != nil {
				t.Error(err)
			}
			results <- result
		}()
	}
	done.Wait()
	close(results)
	var id int64
	for result := range results {
		if id != 0 && result.Transfer.ID != id {
			t.Fatal("different transfers for one key")
		}
		id = result.Transfer.ID
	}
	list, err := store.ListTransfers(ctx, domain.TransferFilter{UserID: &user})
	if err != nil || list.TotalCount != 1 {
		t.Fatalf("duplicated transfer: %+v %v", list, err)
	}
	expenses, err := store.ListExpenses(ctx, domain.ExpenseFilter{UserID: &user})
	if err != nil || expenses.TotalCount != 1 || expenses.TotalAmount != 100 {
		t.Fatalf("fee repeated: %+v %v", expenses, err)
	}
	request.Amount = 20000
	if _, err := service.CreateTransfer(ctx, request); !errors.Is(err, domain.ErrValidation) {
		t.Fatal("different payload reused key", err)
	}
}
