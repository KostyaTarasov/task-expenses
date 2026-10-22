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
	"github.com/KostyaTarasov/task-expenses/internal/app/debt"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestDebtsEndpointIsScopedToViewer(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	debts := debt.New(store, time.UTC)
	for _, in := range []domain.CreateDebt{
		{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000},
		{UserID: 2, Direction: domain.IOwe, Counterparty: "Петя", Amount: 300000},
	} {
		if _, err := debts.Create(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	auth := auth.New(&memoryTokens{}, map[int64]struct{}{1: {}})
	handler := New(budget.New(store, time.UTC), nil, debts, slog.New(slog.NewTextHandler(io.Discard, nil)), auth, "")
	type listed struct {
		Items []struct {
			UserID       int64  `json:"user_id"`
			Counterparty string `json:"counterparty"`
		} `json:"items"`
		OwedToMe json.Number `json:"owed_to_me_rub"`
		IOwe     json.Number `json:"i_owe_rub"`
	}
	get := func(path string, cookie *http.Cookie) listed {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s status = %d, body = %s", path, w.Code, w.Body.String())
		}
		var list listed
		if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
			t.Fatal(err)
		}
		return list
	}
	member := loginAs(t, handler, auth, 2)
	if list := get("/api/debts?user_id=1", member); len(list.Items) != 1 || list.Items[0].Counterparty != "Петя" || list.Items[0].UserID != 2 || list.IOwe != "3000.00" {
		t.Fatalf("member list = %+v", list)
	}
	admin := loginAs(t, handler, auth, 1)
	if list := get("/api/debts?user_id=2", admin); len(list.Items) != 1 || list.Items[0].Counterparty != "Петя" {
		t.Fatalf("admin filtered list = %+v", list)
	}
	if list := get("/api/debts", admin); len(list.Items) != 1 || list.Items[0].Counterparty != "Вася" || list.OwedToMe != "5000.00" {
		t.Fatalf("admin list = %+v", list)
	}
}
