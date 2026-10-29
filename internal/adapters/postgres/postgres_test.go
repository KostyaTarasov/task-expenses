package postgres

import (
	"reflect"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestBuildWhereIncludesFiltersInParameterOrder(t *testing.T) {
	userID := int64(42)
	category := domain.Food
	from := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 4, 30, 0, 0, 0, 0, time.UTC)
	filter := domain.ExpenseFilter{
		UserID:   &userID,
		Category: &category,
		From:     &from,
		To:       &to,
		Query:    "  кофе  ",
	}

	where, args := buildWhere(filter)
	wantWhere := " WHERE user_id=$1 AND category=$2 AND spent_at >= $3 AND spent_at <= $4 AND comment ILIKE $5"
	wantArgs := []any{int64(42), domain.Food, from, to, "%кофе%"}
	if where != wantWhere {
		t.Fatalf("where = %q, want %q", where, wantWhere)
	}
	if !reflect.DeepEqual(args, wantArgs) {
		t.Fatalf("args = %#v, want %#v", args, wantArgs)
	}
}

func TestBuildWhereOmitsEmptyFilters(t *testing.T) {
	where, args := buildWhere(domain.ExpenseFilter{Query: " \t\n"})
	if where != "" || len(args) != 0 {
		t.Fatalf("where = %q, args = %#v; want no conditions", where, args)
	}
}

func TestSearchEscapesLikeWildcardsForExpensesAndIncomes(t *testing.T) {
	query := `50%_\`
	want := `%50\%\_\\%`
	_, expenseArgs := buildWhere(domain.ExpenseFilter{Query: query})
	_, incomeArgs := buildIncomeWhere(domain.IncomeFilter{Query: query})
	if expenseArgs[0] != want || incomeArgs[0] != want {
		t.Fatalf("expense query = %q, income query = %q; want %q", expenseArgs[0], incomeArgs[0], want)
	}
}
