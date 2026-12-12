//go:build integration

package postgres

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type statementDraftRates struct{}

func (statementDraftRates) Rate(_ context.Context, currency string, _ time.Time) (domain.Price, error) {
	switch currency {
	case "USD":
		return 9_000_000_000, nil
	case "GEL":
		return 3_000_000_000, nil
	default:
		return 0, errors.New("missing test rate")
	}
}

func TestStatementDraftPostsToAnotherCurrency(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	store, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	svc := budget.New(store, time.UTC).WithAccounts(store).WithRates(statementDraftRates{})
	owner := time.Now().UnixNano()
	for _, id := range []int64{owner, owner + 1} {
		if err := svc.UpsertUser(ctx, id, "synthetic statement"); err != nil {
			t.Fatal(err)
		}
	}
	account := func(id int64, name, currency string) domain.Account {
		t.Helper()
		result, err := store.CreateAccount(ctx, domain.CreateAccount{UserID: id, Name: name, Currency: currency})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	gel := account(owner, "Demo GEL", "GEL")
	archived := account(owner, "Archived GEL", "GEL")
	usd := account(owner, "Demo USD", "USD")
	foreign := account(owner+1, "Foreign GEL", "GEL")
	if _, err := store.UpdateAccount(ctx, archived.ID, &owner, domain.UpdateAccount{Archived: new(true)}); err != nil {
		t.Fatal(err)
	}
	date := time.Now().UTC().Format(domain.DateLayout)
	rows := []domain.StatementDraftRow{
		{Kind: "expense", Category: string(domain.Food), Date: date, Currency: "USD", Amount: 1000},
		{Kind: "income", Category: string(domain.Salary), Date: date, Currency: "USD", Amount: 1000},
	}
	token, err := svc.SaveStatementDraft(ctx, owner, domain.StatementDraft{Rows: rows})
	if err != nil {
		t.Fatal(err)
	}
	draft, err := svc.GetStatementDraft(ctx, token, owner)
	if err != nil || len(draft.Rows) != 2 || draft.Rows[0].AccountID == nil || *draft.Rows[0].AccountID != usd.ID {
		t.Fatalf("default USD account changed: %+v, %v", draft, err)
	}
	account(owner, "Another USD", "USD")
	rows[0].AccountID = nil
	rows[1].AccountID = &gel.ID
	if err := svc.ConfirmStatementDraft(ctx, token, owner, rows, nil); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("no account selected for ambiguous USD: %v", err)
	}
	for _, invalid := range []int64{foreign.ID, archived.ID} {
		rows[0].AccountID, rows[1].AccountID = &gel.ID, &invalid
		if err := svc.ConfirmStatementDraft(ctx, token, owner, rows, nil); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("accepted foreign or archived account %d: %v", invalid, err)
		}
	}
	expenses, err := store.ListExpenses(ctx, domain.ExpenseFilter{UserID: &owner})
	if err != nil || len(expenses.Items) != 0 {
		t.Fatalf("failed rows did not roll back: %+v, %v", expenses.Items, err)
	}
	rows[0].AccountID, rows[1].AccountID = &gel.ID, &gel.ID
	if err := svc.ConfirmStatementDraft(ctx, token, owner, rows, nil); err != nil {
		t.Fatal(err)
	}
	expenses, err = store.ListExpenses(ctx, domain.ExpenseFilter{UserID: &owner})
	if err != nil || len(expenses.Items) != 1 {
		t.Fatalf("unexpected expenses: %+v, %v", expenses.Items, err)
	}
	incomes, err := store.ListIncomes(ctx, domain.IncomeFilter{UserID: &owner})
	if err != nil || len(incomes.Items) != 1 {
		t.Fatalf("unexpected incomes: %+v, %v", incomes.Items, err)
	}
	expense, income := expenses.Items[0], incomes.Items[0]
	if expense.AccountID == nil || *expense.AccountID != gel.ID || expense.AccountAmount == nil || *expense.AccountAmount != 3000 ||
		expense.Source == nil || expense.Source.Amount != 1000 || expense.Source.Currency != "USD" {
		t.Fatalf("incorrect expense posting: %+v", expense)
	}
	if income.AccountID == nil || *income.AccountID != gel.ID || income.AccountAmount == nil || *income.AccountAmount != 3000 ||
		income.Source == nil || income.Source.Amount != 1000 || income.Source.Currency != "USD" {
		t.Fatalf("incorrect income posting: %+v", income)
	}
}
