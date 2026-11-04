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
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestDisplayCurrencyAPIIsAdditiveAndValidatesInput(t *testing.T) {
	repo := memory.New()
	date := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	if _, err := repo.CreateExpense(context.Background(), domain.CreateExpense{UserID: 1, Amount: 75000, Category: domain.Food, SpentAt: date, Source: &domain.OperationSource{Amount: 2500, Currency: "GEL"}}); err != nil {
		t.Fatal(err)
	}
	api := New(budget.New(repo, time.UTC), nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), nil, "")
	for _, tc := range []struct {
		path string
		code int
	}{
		{"/api/expenses?user_id=1", http.StatusOK},
		{"/api/expenses?user_id=1&display_currency=GEL", http.StatusOK},
		{"/api/expenses?display_currency=invalid", http.StatusBadRequest},
		{"/api/incomes?display_currency=invalid", http.StatusBadRequest},
		{"/api/report/operations?kind=expenses&from=2025-01-01&to=2025-01-01&user_id=1&display_currency=GEL", http.StatusOK},
		{"/api/report/operations?kind=expenses&from=2025-01-01&to=2025-01-01&display_currency=invalid", http.StatusBadRequest},
	} {
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if w.Code != tc.code {
			t.Fatalf("%s: %d %s", tc.path, w.Code, w.Body)
		}
		if tc.path == "/api/expenses?user_id=1&display_currency=GEL" {
			var list domain.ExpenseList
			if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
				t.Fatal(err)
			}
			if list.TotalAmount != 75000 || list.Items[0].Amount != 75000 || list.Display.Total != 2500 || list.Items[0].Display.OriginalCurrency != "GEL" {
				t.Fatalf("list = %+v", list)
			}
		}
	}
}
