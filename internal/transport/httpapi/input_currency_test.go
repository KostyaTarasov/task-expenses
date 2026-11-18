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

type accountRepoStub struct {
	budget.AccountRepository
	accounts map[int64]domain.Account
}

func (s accountRepoStub) GetAccount(_ context.Context, id int64, userID *int64) (domain.Account, error) {
	a, ok := s.accounts[id]
	if !ok || userID != nil && a.UserID != *userID {
		return domain.Account{}, domain.ErrAccountNotFound
	}
	return a, nil
}

type ratesStub struct{}

func (ratesStub) Rate(_ context.Context, _ string, _ time.Time) (domain.Price, error) {
	return 3_000_000_000, nil
}

func TestInputCurrencyDefaultAccount(t *testing.T) {
	settings := inputCurrencyStore{}
	accounts := accountRepoStub{
		accounts: map[int64]domain.Account{
			1: {ID: 1, UserID: 1, Name: "TBC", Currency: "GEL"},
			2: {ID: 2, UserID: 2, Name: "BOG", Currency: "GEL"},
			3: {ID: 3, UserID: 1, Name: "Bybit", Currency: "USDT"},
		},
	}
	expenses := budget.New(nil, time.UTC).WithRates(ratesStub{}).WithAccounts(accounts).WithInputCurrency(settings)
	authService := auth.New(&memoryTokens{}, nil)
	handler := New(expenses, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), authService, "")
	session := loginAs(t, handler, authService, 1)

	for _, tc := range []struct {
		name      string
		method    string
		body      string
		status    int
		wantCode  string
		wantAccID *int64
	}{
		{name: "mismatch", method: http.MethodPut, body: `{"account_id":1,"currency":"RUB"}`, status: http.StatusBadRequest},
		{name: "foreign", method: http.MethodPut, body: `{"account_id":2}`, status: http.StatusNotFound},
		{name: "set-card", method: http.MethodPut, body: `{"account_id":1}`, status: http.StatusNoContent},
		{name: "read-card", method: http.MethodGet, status: http.StatusOK, wantCode: "GEL", wantAccID: ptrInt64(1)},
		{name: "set-usdt-with-usd", method: http.MethodPut, body: `{"account_id":3,"currency":"USD"}`, status: http.StatusNoContent},
		{name: "read-usdt-as-usd", method: http.MethodGet, status: http.StatusOK, wantCode: "USD", wantAccID: ptrInt64(3)},
		{name: "reset-main", method: http.MethodPut, body: `{"account_id":0}`, status: http.StatusNoContent},
		{name: "read-main", method: http.MethodGet, status: http.StatusOK, wantCode: "RUB", wantAccID: nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, "/api/users/1/input-currency", strings.NewReader(tc.body))
			authorize(r, session)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != tc.status {
				t.Fatalf("status = %d, want %d: %s", w.Code, tc.status, w.Body.String())
			}
			if tc.status == http.StatusOK {
				var response InputCurrencyResponse
				if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
					t.Fatal(err)
				}
				if response.Currency != tc.wantCode || (response.AccountID == nil) != (tc.wantAccID == nil) || (response.AccountID != nil && *response.AccountID != *tc.wantAccID) {
					t.Fatalf("response = %+v, want %q / %v", response, tc.wantCode, tc.wantAccID)
				}
			}
		})
	}
}

func ptrInt64(v int64) *int64 { return &v }
