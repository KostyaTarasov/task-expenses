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

func confirmDebt(t *testing.T, store *memory.Repository, d domain.Debt, partner int64) {
	t.Helper()
	ctx := context.Background()
	if _, err := store.SetDebtInvite(ctx, d.ID, d.CreatedBy, domain.DebtInvite{InviteeID: &partner}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AcceptDebtInvite(ctx, d.ID, partner, false); err != nil {
		t.Fatal(err)
	}
}

func TestDebtsEndpointIsScopedToViewer(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	debts := debt.New(store, time.UTC)
	for _, in := range []domain.CreateDebt{
		{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000},
		{UserID: 2, Direction: domain.IOwe, Counterparty: "Петя", Amount: 300000},
	} {
		d, err := debts.Create(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		confirmDebt(t, store, d, in.UserID+10)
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
	get := func(path string, session *string, family ...bool) listed {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, path, nil)
		authorize(r, session)
		if len(family) > 0 && family[0] {
			r.Header.Set("X-Family-View", "1")
		}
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
	if list := get("/api/debts?user_id=2", admin); len(list.Items) != 1 || list.Items[0].Counterparty != "Вася" {
		t.Fatalf("admin own filtered list = %+v", list)
	}
	if list := get("/api/debts?user_id=1", member, true); len(list.Items) != 1 || list.Items[0].Counterparty != "Петя" {
		t.Fatalf("member family list = %+v", list)
	}
	if list := get("/api/debts?user_id=2", admin, true); len(list.Items) != 1 || list.Items[0].Counterparty != "Вася" || list.Items[0].UserID != 1 {
		t.Fatalf("admin filtered list = %+v", list)
	}
	if list := get("/api/debts", admin); len(list.Items) != 1 || list.Items[0].Counterparty != "Вася" || list.OwedToMe != "5000.00" {
		t.Fatalf("admin list = %+v", list)
	}
}

func TestDebtsEndpointOmitsSettlementProposals(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	debts := debt.New(store, time.UTC)
	var created []domain.Debt
	for _, in := range []domain.CreateDebt{
		{UserID: 1, Direction: domain.OwedToMe, Counterparty: "Вася", Amount: 500000},
		{UserID: 1, Direction: domain.IOwe, Counterparty: "вася", Amount: 300000},
	} {
		d, err := debts.Create(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		created = append(created, d)
	}
	for _, d := range created {
		confirmDebt(t, store, d, 2)
	}
	auth := auth.New(&memoryTokens{}, map[int64]struct{}{1: {}})
	handler := New(budget.New(store, time.UTC), nil, debts, slog.New(slog.NewTextHandler(io.Discard, nil)), auth, "")
	admin := loginAs(t, handler, auth, 1)
	r := httptest.NewRequest(http.MethodGet, "/api/debts?user_id=1", nil)
	authorize(r, admin)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	var response struct {
		Items              []any       `json:"items"`
		Settlements        []any       `json:"settlements"`
		SettlementRequests []any       `json:"settlement_requests"`
		OwedToMe           json.Number `json:"owed_to_me_rub"`
		IOwe               json.Number `json:"i_owe_rub"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Items) != 2 || len(response.Settlements) != 0 || len(response.SettlementRequests) != 0 || response.OwedToMe != "5000.00" || response.IOwe != "3000.00" {
		t.Fatalf("response = %+v", response)
	}
}
