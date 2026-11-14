package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/auth"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/receipt"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestReceiptAPIOwnershipDecimalsRevisionReviewAndSafeRedirect(t *testing.T) {
	store := memory.New()
	auth := auth.New(&memoryTokens{}, map[int64]struct{}{1: {}})
	receipts := receipt.New(store)
	handler := NewWithReceipts(budget.New(store, time.UTC), nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), auth, "family_bot", nil, nil, receipts)
	member := loginAs(t, handler, auth, 2)
	admin := loginAs(t, handler, auth, 1)
	request := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	input := `{"currency":"RUB","date":"2026-10-28","total":"30.00","participants":["Я","Вася"],"shares":["10.00","20.00"]}`
	if w := request("POST", "/api/receipts", input, nil); w.Code != 401 {
		t.Fatalf("anonymous=%d", w.Code)
	}
	if w := request("GET", "/api/receipts", "", member); w.Code != 200 || w.Body.String() != `{"items":[]}`+"\n" {
		t.Fatalf("list=%d %s", w.Code, w.Body.String())
	}
	if w := request("POST", "/api/receipts", `{"currency":"RUB","date":"2026-10-28","total":"0","participants":["Я"],"needs_review":true}`, member); w.Code != 201 {
		t.Fatalf("blank=%d %s", w.Code, w.Body.String())
	}
	w := request("POST", "/api/receipts", input, member)
	if w.Code != 201 {
		t.Fatalf("create=%d %s", w.Code, w.Body.String())
	}
	var draft domain.ReceiptDraft
	if err := json.Unmarshal(w.Body.Bytes(), &draft); err != nil || draft.Input.Total != 3000 {
		t.Fatalf("draft=%+v err=%v", draft, err)
	}
	path := "/api/receipts/" + draft.ID
	if w = request("GET", path, "", admin); w.Code != 404 {
		t.Fatalf("admin can access other's receipt=%d", w.Code)
	}
	if w = request("POST", path+"/preview", `{"revision":1}`, admin); w.Code != 404 {
		t.Fatalf("admin can preview other's receipt=%d", w.Code)
	}
	if w = request("POST", path+"/commit", `{"revision":1,"reviewed":true}`, admin); w.Code != 404 {
		t.Fatalf("admin can commit other's receipt=%d", w.Code)
	}
	if w = request("PUT", path, `{"revision":1,"input":`+input+`}`, member); w.Code != 200 {
		t.Fatalf("update=%d %s", w.Code, w.Body.String())
	}
	if w = request("PUT", path, `{"revision":1,"input":`+input+`}`, member); w.Code != 409 {
		t.Fatalf("stale=%d %s", w.Code, w.Body.String())
	}
	if w = request("POST", path+"/preview", `{"revision":2}`, member); w.Code != 200 || !strings.Contains(w.Body.String(), `"total":30.00`) {
		t.Fatalf("preview=%d %s", w.Code, w.Body.String())
	}
	if w = request("POST", path+"/commit", `{"revision":2}`, member); w.Code != 400 {
		t.Fatalf("missing review=%d", w.Code)
	}
	if w = request("POST", path+"/commit", `{"revision":2,"reviewed":true}`, member); w.Code != 200 {
		t.Fatalf("commit=%d %s", w.Code, w.Body.String())
	}
	first := w.Body.String()
	if w = request("POST", path+"/commit", `{"revision":2,"reviewed":true}`, member); w.Code != 200 || w.Body.String() != first {
		t.Fatalf("repeated commit changed result=%d %s first=%s", w.Code, w.Body.String(), first)
	}
	if w = request("GET", path+"/telegram", "", member); w.Code != 303 || w.Header().Get("Location") != "https://t.me/family_bot?start=receipt_"+draft.ID {
		t.Fatalf("bot redirect=%d %q", w.Code, w.Header().Get("Location"))
	}
	linkRequest := httptest.NewRequest("GET", path+"/telegram", nil)
	linkRequest.Header.Set("Accept", "application/json")
	linkRequest.AddCookie(member)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, linkRequest)
	if w.Code != 200 || w.Body.String() != `{"link":"https://t.me/family_bot?start=receipt_`+draft.ID+`"}`+"\n" {
		t.Fatalf("bot link=%d %s", w.Code, w.Body.String())
	}
	for _, next := range []string{"https://evil.example", "//evil.example", "/#receipt=not-a-receipt", "/#receipt=" + draft.ID + "/evil"} {
		token, err := auth.IssueLogin(context.Background(), 2)
		if err != nil {
			t.Fatal(err)
		}
		w = request("GET", "/api/auth/login?token="+url.QueryEscape(token)+"&next="+url.QueryEscape(next), "", nil)
		if w.Code != 303 || w.Header().Get("Location") != "/app" {
			t.Fatalf("unsafe next=%q redirect=%q", next, w.Header().Get("Location"))
		}
	}
	for _, next := range []string{"/#receipt=" + draft.ID, "/app#receipt=" + draft.ID} {
		token, err := auth.IssueLogin(context.Background(), 2)
		if err != nil {
			t.Fatal(err)
		}
		path := "/api/auth/login?token=" + url.QueryEscape(token) + "&next=" + url.QueryEscape(next)
		if w = request("GET", path, "", nil); w.Code != 303 || w.Header().Get("Location") != "/app#receipt="+draft.ID {
			t.Fatalf("safe next=%d %q", w.Code, w.Header().Get("Location"))
		}
		if w = request("GET", path, "", nil); w.Code != 303 || w.Header().Get("Location") != "/app?login=expired#receipt="+draft.ID {
			t.Fatalf("expired next=%d %q", w.Code, w.Header().Get("Location"))
		}
	}
	noAuth := NewWithReceipts(budget.New(store, time.UTC), nil, nil, slog.Default(), nil, "family_bot", nil, nil, receipts)
	w = httptest.NewRecorder()
	noAuth.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
	if w.Code != 401 {
		t.Fatalf("no-auth bypass=%d", w.Code)
	}
}
