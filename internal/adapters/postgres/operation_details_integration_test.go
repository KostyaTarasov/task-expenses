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

type operationDisplayRates struct{}

func (operationDisplayRates) Rate(context.Context, string, time.Time) (domain.Price, error) {
	return 30_00000000, nil
}

func TestOperationDisplayPreservesScopeSearchAndFullTotalsAcrossPages(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx := context.Background()
	store, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	user := time.Now().UnixNano()
	other := user + 1
	for _, id := range []int64{user, other} {
		if err := store.UpsertUser(ctx, id, "currency display test"); err != nil {
			t.Fatal(err)
		}
	}
	date := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	account, err := store.CreateAccount(ctx, domain.CreateAccount{UserID: user, Name: "BOG", Currency: "GEL", OpenedAt: date})
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range []domain.CreateExpense{
		{UserID: user, Amount: 75000, Category: domain.Food, SpentAt: date, Comment: "Pay_% Shop", AccountID: &account.ID, AccountAmount: 2500},
		{UserID: user, Amount: 60000, Category: domain.Food, SpentAt: date, Comment: "Pay_% Shop"},
		{UserID: user, Amount: 90000, Category: domain.Transport, SpentAt: date.AddDate(0, 0, 1), Source: &domain.OperationSource{Amount: 1000, Currency: "USD", Rate: 90_00000000, Date: domain.Date{Time: date.AddDate(0, 0, 1)}}},
		{UserID: other, Amount: 999999, Category: domain.Food, SpentAt: date, Comment: "Pay_% Shop"},
	} {
		if _, err := store.CreateExpense(ctx, input); err != nil {
			t.Fatal(err)
		}
	}
	s := budget.New(store, time.UTC).WithRates(operationDisplayRates{})
	filter := domain.ExpenseFilter{UserID: &user, DisplayCurrency: "GEL", Limit: 1}
	first, err := s.List(ctx, filter)
	if err != nil {
		t.Fatal(err)
	}
	if first.TotalCount != 3 || len(first.Items) != 1 || first.TotalAmount != 225000 || first.Display.Currency != "GEL" || first.Display.Total != 7500 || len(first.Display.Days) != 2 {
		t.Fatalf("first = %+v, display = %+v", first, first.Display)
	}
	filter.Offset = 1
	second, err := s.List(ctx, filter)
	if err != nil || len(second.Items) != 1 || second.Items[0].ID == first.Items[0].ID || second.Display.Total != first.Display.Total || second.Display.Days[1].Amount != 4500 {
		t.Fatalf("second = %+v, display = %+v, err = %v", second, second.Display, err)
	}
	category := domain.Food
	filter.Category, filter.Query, filter.Offset = &category, "_%", 0
	search, err := s.List(ctx, filter)
	if err != nil || search.TotalCount != 2 || search.Display.Total != 4500 || len(search.Display.Days) != 1 {
		t.Fatalf("search = %+v, err = %v", search, err)
	}
	details, err := store.OperationDetails(ctx, domain.OperationFilter{SummaryFilter: domain.SummaryFilter{UserID: &user}, Query: "_%"}, false)
	if err != nil || len(details) != 2 {
		t.Fatalf("details = %+v, err = %v", details, err)
	}
	matchedAccount := false
	for _, row := range details {
		if row.AccountAmount != nil {
			matchedAccount = row.AccountCurrency == "GEL" && *row.AccountAmount == 2500
		}
	}
	if !matchedAccount {
		t.Fatal("account currency and amount were not loaded")
	}
	from, to := date, date.AddDate(0, 0, 1)
	report, err := s.OperationsReportInCurrency(ctx, domain.SummaryFilter{UserID: &user, From: &from, To: &to}, false, "", "GEL")
	if err != nil || report.Total != first.Display.Total || report.RubAmount != first.TotalAmount || report.Series[0].Amount != 4500 || report.Series[1].Amount != 3000 {
		t.Fatalf("report = %+v, err = %v", report, err)
	}
	if _, err := store.CreateIncome(ctx, domain.CreateIncome{UserID: user, Amount: 75000, Category: domain.Salary, ReceivedAt: date, AccountID: &account.ID, AccountAmount: 2500}); err != nil {
		t.Fatal(err)
	}
	income, err := s.ListIncomes(ctx, domain.IncomeFilter{UserID: &user, DisplayCurrency: "GEL", Limit: 1})
	if err != nil || income.TotalCount != 1 || income.TotalAmount != 75000 || income.Display.Total != 2500 || income.Items[0].Display.OriginalCurrency != "GEL" || income.Items[0].Display.OriginalAmount != 2500 {
		t.Fatalf("income = %+v, err = %v", income, err)
	}
}
