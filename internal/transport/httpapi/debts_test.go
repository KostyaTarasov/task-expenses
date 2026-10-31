package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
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

// confirmDebt подтверждает долг от имени второй стороны: панель показывает только подтверждённые долги.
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
	get := func(path string, cookie *http.Cookie, family ...bool) listed {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.AddCookie(cookie)
		if len(family) > 0 && family[0] {
			r.Header.Set(familyViewHeader, "1")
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
	if list := get("/api/debts?user_id=2", admin, true); len(list.Items) != 1 || list.Items[0].Counterparty != "Петя" {
		t.Fatalf("admin filtered list = %+v", list)
	}
	if list := get("/api/debts", admin); len(list.Items) != 1 || list.Items[0].Counterparty != "Вася" || list.OwedToMe != "5000.00" {
		t.Fatalf("admin list = %+v", list)
	}
}

func TestDebtsEndpointReturnsNetSettlement(t *testing.T) {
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
	r.AddCookie(admin)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	var response struct {
		Settlements []struct {
			UserID       int64       `json:"user_id"`
			Counterparty string      `json:"counterparty"`
			OwedToMeRUB  json.Number `json:"owed_to_me_rub"`
			IOweRUB      json.Number `json:"i_owe_rub"`
			NetRUB       json.Number `json:"net_rub"`
		} `json:"settlements"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Settlements) != 1 {
		t.Fatalf("settlements = %+v", response.Settlements)
	}
	got := response.Settlements[0]
	if got.UserID != 1 || got.Counterparty != "Вася" || got.OwedToMeRUB != "5000.00" || got.IOweRUB != "3000.00" || got.NetRUB != "2000.00" {
		t.Fatalf("settlement = %+v", got)
	}
}

func TestDebtsEndpointScopesSettlementRequestsWithoutPartyIDs(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	for id, name := range map[int64]string{1: "Константин", 2: "Гиорги"} {
		if err := store.UpsertUser(ctx, id, name); err != nil {
			t.Fatal(err)
		}
	}
	debts := debt.New(store, time.UTC)
	create := func(direction domain.DebtDirection, amount domain.Money) domain.Debt {
		t.Helper()
		d, err := debts.Create(ctx, domain.CreateDebt{UserID: 1, Direction: direction, Counterparty: "Гиорги", Amount: amount})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	owed, owe := create(domain.OwedToMe, 10000), create(domain.IOwe, 5000)
	invitee := int64(2)
	for _, d := range []domain.Debt{owed, owe} {
		if _, err := store.SetDebtInvite(ctx, d.ID, 1, domain.DebtInvite{InviteeID: &invitee}); err != nil {
			t.Fatal(err)
		}
		if _, err := store.AcceptDebtInvite(ctx, d.ID, 2, false); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := debts.RequestSettlement(ctx, owed.ID, 1); err != nil {
		t.Fatal(err)
	}
	auth := auth.New(&memoryTokens{}, map[int64]struct{}{1: {}})
	handler := New(budget.New(store, time.UTC), nil, debts, slog.New(slog.NewTextHandler(io.Discard, nil)), auth, "")
	read := func(userID int64, cookie *http.Cookie) map[string]any {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/debts?user_id=%d", userID), nil)
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("user %d status = %d, body = %s", userID, w.Code, w.Body.String())
		}
		var response map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		return response
	}
	creator := read(1, loginAs(t, handler, auth, 1))
	requests := creator["settlement_requests"].([]any)
	request := requests[0].(map[string]any)
	if request["incoming"] != false || request["user_id"] != float64(1) {
		t.Fatalf("creator request = %+v", request)
	}
	if _, exists := request["creator_id"]; exists {
		t.Fatalf("creator id leaked: %+v", request)
	}
	if _, exists := request["counterparty_id"]; exists {
		t.Fatalf("counterparty id leaked: %+v", request)
	}
	counterparty := read(2, loginAs(t, handler, auth, 2))
	incoming := counterparty["settlement_requests"].([]any)[0].(map[string]any)
	if incoming["incoming"] != true || incoming["user_id"] != float64(2) {
		t.Fatalf("counterparty request = %+v", incoming)
	}
}
