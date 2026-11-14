package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/auth"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type inputCurrencyStore map[int64]domain.InputCurrency

func (s inputCurrencyStore) InputCurrency(_ context.Context, userID int64, _ bool) (domain.InputCurrency, error) {
	return s[userID], nil
}

func (s inputCurrencyStore) SetInputCurrency(_ context.Context, userID int64, setting domain.InputCurrency) error {
	s[userID] = setting
	return nil
}

func TestInputCurrencyIsScopedToViewer(t *testing.T) {
	settings := inputCurrencyStore{2: {Code: "GEL"}}
	expenses := budget.New(nil, time.UTC).WithInputCurrency(settings)
	authService := auth.New(&memoryTokens{}, nil)
	handler := New(expenses, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), authService, "")
	session := loginAs(t, handler, authService, 1)
	for _, tc := range []struct {
		method, path, body string
		status             int
	}{
		{http.MethodGet, "/api/users/2/input-currency", "", http.StatusForbidden},
		{http.MethodPut, "/api/users/2/input-currency", `{"currency":"RUB"}`, http.StatusForbidden},
		{http.MethodPut, "/api/users/1/input-currency", `{}`, http.StatusBadRequest},
		{http.MethodPut, "/api/users/1/input-currency", `{"currency":"RUB"}`, http.StatusNoContent},
		{http.MethodGet, "/api/users/1/input-currency", "", http.StatusOK},
	} {
		r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		authorize(r, session)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("%s %s = %d, want %d: %s", tc.method, tc.path, w.Code, tc.status, w.Body.String())
		}
		if w.Code == http.StatusOK {
			var response InputCurrencyResponse
			if err := json.NewDecoder(w.Body).Decode(&response); err != nil || response.Currency != "RUB" {
				t.Fatalf("response = %+v, %v", response, err)
			}
		}
	}
	if settings[2].Code != "GEL" {
		t.Fatalf("another user's currency changed: %+v", settings[2])
	}
}
