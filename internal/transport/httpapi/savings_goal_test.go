package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/auth"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/invest"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type savingsGoalRecorder struct {
	userID    int64
	accountID int64
	target    *domain.Money
}

func (s *savingsGoalRecorder) UpdateSavingsGoal(_ context.Context, userID, accountID int64, target *domain.Money) error {
	s.userID, s.accountID, s.target = userID, accountID, target
	return nil
}

func TestSavingsGoalUsesOnlyAuthenticatedUser(t *testing.T) {
	store := memory.New()
	if err := store.UpsertUser(context.Background(), 2, "Пользователь"); err != nil {
		t.Fatal(err)
	}
	goals := &savingsGoalRecorder{}
	authentication := auth.New(&memoryTokens{}, nil)
	handler := New(budget.New(store, time.UTC).WithSavingsGoals(goals), &invest.Service{}, nil,
		slog.New(slog.NewTextHandler(io.Discard, nil)), authentication, "")
	session := loginAs(t, handler, authentication, 2)
	for _, tc := range []struct {
		name, method, body string
		auth               bool
		status             int
	}{
		{"без сессии", http.MethodPut, `{"account_id":7,"target":"260,15"}`, false, http.StatusUnauthorized},
		{"подмена пользователя", http.MethodPut, `{"account_id":7,"target":"260,15","user_id":1}`, true, http.StatusBadRequest},
		{"создание цели", http.MethodPut, `{"account_id":7,"target":"260,15"}`, true, http.StatusNoContent},
		{"удаление цели", http.MethodDelete, "", true, http.StatusNoContent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			*goals = savingsGoalRecorder{}
			r := httptest.NewRequest(tc.method, "/api/accounts/savings-goal?user_id=1", strings.NewReader(tc.body))
			if tc.auth {
				authorize(r, session)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != tc.status {
				t.Fatalf("status = %d, want %d, body %s", w.Code, tc.status, w.Body.String())
			}
			switch {
			case tc.status != http.StatusNoContent && goals.userID != 0:
				t.Fatalf("недействительный запрос изменил цель: %+v", goals)
			case tc.status == http.StatusNoContent && goals.userID != 2:
				t.Fatalf("обновлена чужая цель: %+v", goals)
			case tc.status == http.StatusNoContent && tc.method == http.MethodPut &&
				(goals.accountID != 7 || goals.target == nil || *goals.target != 26015):
				t.Fatalf("цель сохранена неверно: %+v", goals)
			case tc.method == http.MethodDelete && goals.target != nil:
				t.Fatalf("вызов удаления передал целевую сумму: %+v", goals)
			}
		})
	}
}
