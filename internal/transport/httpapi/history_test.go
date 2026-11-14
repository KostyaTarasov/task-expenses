package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/auth"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestBudgetHistoryIsCumulativeAndScopedToViewer(t *testing.T) {
	store := memory.New()
	expenses := budget.New(store, time.UTC)
	ctx := context.Background()
	today := expenses.Today()
	day := func(back int) time.Time { return today.AddDate(0, 0, -back) }
	for _, e := range []domain.CreateExpense{
		{UserID: 2, Amount: 10000, Category: domain.Food, SpentAt: day(3)},
		{UserID: 2, Amount: 5000, Category: domain.Transport, SpentAt: day(1)},
		{UserID: 3, Amount: 99900, Category: domain.Food, SpentAt: day(5)},
	} {
		if _, err := expenses.Create(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := expenses.CreateIncome(ctx, domain.CreateIncome{UserID: 2, Amount: 50000, Category: domain.Salary, ReceivedAt: day(2)}); err != nil {
		t.Fatal(err)
	}
	service := auth.New(&memoryTokens{}, nil)
	handler := New(expenses, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), service, "")
	request := httptest.NewRequest(http.MethodGet, "/api/budget/history?user_id=3", nil)
	authorize(request, loginAs(t, handler, service, 2))
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, request)
	var history domain.BudgetHistory
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &history) != nil {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	if len(history.Points) != 4 || history.Points[0].Date.String() != day(3).Format(domain.DateLayout) {
		t.Fatalf("points = %+v", history.Points)
	}
	saved := []domain.Money{-10000, 40000, 35000, 35000}
	for i, point := range history.Points {
		if point.Saved != saved[i] {
			t.Fatalf("day %d saved = %v; want %v (%+v)", i, point.Saved, saved[i], history.Points)
		}
	}
	if history.Points[1].Income != 50000 || history.Points[2].Expense != 5000 {
		t.Fatalf("daily amounts = %+v", history.Points)
	}
}
