package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/auth"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/credit"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestCreditsAPIIsScopedAndSupportsManagingSchedules(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	for _, userID := range []int64{1, 2} {
		if err := store.UpsertUser(ctx, userID, "user"); err != nil {
			t.Fatal(err)
		}
	}
	tokens := &memoryTokens{}
	authentication := auth.New(tokens, map[int64]struct{}{1: {}})
	handler := New(
		budget.New(store, time.UTC), nil, nil,
		slog.New(slog.NewTextHandler(io.Discard, nil)), authentication, "",
		credit.New(store, time.UTC),
	)

	member := loginAs(t, handler, authentication, 2)
	request := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}

	created := request(http.MethodPost, "/api/credits", `{"user_id":1,"name":"Ипотека","amount":"35000","due_day":31}`, member)
	if created.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", created.Code, created.Body.String())
	}
	type creditResponse struct {
		UserID    int64       `json:"user_id"`
		ID        int64       `json:"id"`
		Name      string      `json:"name"`
		Amount    json.Number `json:"amount"`
		DueDay    int         `json:"due_day"`
		Active    bool        `json:"active"`
		NextDueAt string      `json:"next_due_at"`
	}
	var response creditResponse
	if err := json.Unmarshal(created.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	amount, err := strconv.ParseFloat(response.Amount.String(), 64)
	if err != nil || response.UserID != 2 || response.Name != "Ипотека" || amount != 35000 || response.DueDay != 31 {
		t.Fatalf("created response = %+v", response)
	}
	if want := (domain.Credit{DueDay: 31}).NextDueAt(budget.DateOnly(time.Now(), time.UTC)).Format(domain.DateLayout); response.NextDueAt != want {
		t.Fatalf("next_due_at = %q, want %q", response.NextDueAt, want)
	}

	listed := request(http.MethodGet, "/api/credits?user_id=1", "", member)
	if listed.Code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", listed.Code, listed.Body.String())
	}
	var list struct {
		Items []creditResponse `json:"items"`
	}
	if err := json.Unmarshal(listed.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 || list.Items[0].UserID != 2 {
		t.Fatalf("member was not scoped: %+v", list)
	}

	updated := request(http.MethodPatch, "/api/credits/1", `{"user_id":1,"active":false}`, member)
	if updated.Code != http.StatusOK {
		t.Fatalf("update status=%d body=%s", updated.Code, updated.Body.String())
	}
	if err := json.Unmarshal(updated.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.UserID != 2 || response.Active {
		t.Fatalf("credit update escaped scope: %+v", response)
	}

	admin := loginAs(t, handler, authentication, 1)
	if own := request(http.MethodPatch, "/api/credits/1", `{"user_id":2,"active":true}`, admin); own.Code != http.StatusNotFound {
		t.Fatalf("admin own update status=%d body=%s", own.Code, own.Body.String())
	}
	family := httptest.NewRequest(http.MethodPatch, "/api/credits/1", bytes.NewBufferString(`{"user_id":2,"active":true}`))
	family.AddCookie(admin)
	family.Header.Set(familyViewHeader, "1")
	foreignUpdate := httptest.NewRecorder()
	handler.ServeHTTP(foreignUpdate, family)
	if foreignUpdate.Code != http.StatusOK {
		t.Fatalf("admin update status=%d body=%s", foreignUpdate.Code, foreignUpdate.Body.String())
	}
	if err := json.Unmarshal(foreignUpdate.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if !response.Active || response.UserID != 2 {
		t.Fatalf("admin update response = %+v", response)
	}

	invalid := request(http.MethodPost, "/api/credits", `{"name":"bad","amount":"100","due_day":32}`, member)
	if invalid.Code != http.StatusBadRequest {
		t.Fatalf("invalid create status=%d body=%s", invalid.Code, invalid.Body.String())
	}
	if _, err := store.UpdateCredit(ctx, 1, 1, domain.UpdateCredit{Active: boolPtr(false)}); err != domain.ErrCreditNotFound {
		t.Fatalf("credit owner scope not enforced in repository: %v", err)
	}
}

func boolPtr(value bool) *bool { return &value }
