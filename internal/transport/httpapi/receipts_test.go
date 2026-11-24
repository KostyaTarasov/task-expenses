package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"log/slog"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/auth"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/receipt"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type receiptUploadStore struct {
	*memory.Repository
	job domain.ReceiptPhotoRequest
}

func (s *receiptUploadStore) QueueReceiptUpload(_ context.Context, job domain.ReceiptPhotoRequest, _ time.Time, _ int) error {
	s.job = job
	return nil
}

func TestReceiptPhotoUploadRequiresOwnerAndValidImage(t *testing.T) {
	store := &receiptUploadStore{Repository: memory.New()}
	authService := auth.New(&memoryTokens{}, nil)
	handler := NewWithReceipts(budget.New(store, time.UTC), nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), authService, "family_bot", nil, nil, receipt.New(store))
	owner := loginAs(t, handler, authService, 42)
	var photo bytes.Buffer
	if err := png.Encode(&photo, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	const id = "00000000000000000000000000000042"
	for _, tc := range []struct {
		name string
		id   string
		auth *string
		body []byte
		code int
	}{
		{"anonymous", id, nil, photo.Bytes(), 401},
		{"bad id", "wrong", owner, photo.Bytes(), 400},
		{"bad image", id, owner, []byte("not an image"), 400},
		{"too large", id, owner, make([]byte, receipt.MaxImageBytes+1), 413},
		{"queued", id, owner, photo.Bytes(), 204},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/api/receipts/photo?id="+tc.id, bytes.NewReader(tc.body))
			r.Header.Set("Content-Type", "image/jpeg")
			if tc.auth != nil {
				authorize(r, tc.auth)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != tc.code {
				t.Fatalf("upload status=%d want %d: %s", w.Code, tc.code, w.Body)
			}
			if tc.code != 204 && store.job.ID != "" {
				t.Fatalf("unexpected upload: %s", store.job.ID)
			}
		})
	}
	if store.job.ID != id || store.job.Owner != 42 || store.job.MIME != "image/png" || !bytes.Equal(store.job.Image, photo.Bytes()) {
		t.Fatalf("unexpected queued photo: %+v", store.job)
	}
}

func TestReceiptAPIDeleteRequiresOwnerAndRevision(t *testing.T) {
	store := memory.New()
	authService := auth.New(&memoryTokens{}, map[int64]struct{}{1: {}})
	receipts := receipt.New(store)
	var notified []int64
	handler := NewWithReceipts(budget.New(store, time.UTC), nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), authService, "family_bot", nil, nil, receipts,
		WithReceiptDeleted(func(_ context.Context, owner int64) { notified = append(notified, owner) }))
	other := loginAs(t, handler, authService, 2)
	owner := loginAs(t, handler, authService, 1)
	request := func(method, path, body string, session *string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if session != nil {
			authorize(r, session)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	var draft domain.ReceiptDraft
	created := request("POST", "/api/receipts", `{"currency":"RUB","total":"30.00","participants":["Я"],"needs_review":true}`, owner)
	if err := json.Unmarshal(created.Body.Bytes(), &draft); err != nil || draft.ID == "" {
		t.Fatalf("create=%d %s err=%v", created.Code, created.Body.String(), err)
	}
	path := "/api/receipts/" + draft.ID + "?revision=1"
	for _, tc := range []struct {
		name    string
		session *string
		path    string
		code    int
	}{
		{"anonymous", nil, path, 401},
		{"other user", other, path, 404},
		{"bad revision", owner, "/api/receipts/" + draft.ID + "?revision=x", 400},
		{"stale revision", owner, "/api/receipts/" + draft.ID + "?revision=2", 409},
		{"owner", owner, path, 204},
		{"already deleted", owner, path, 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if w := request("DELETE", tc.path, "", tc.session); w.Code != tc.code {
				t.Fatalf("delete=%d %s want=%d", w.Code, w.Body.String(), tc.code)
			}
		})
	}
	if !slices.Equal(notified, []int64{1}) {
		t.Fatalf("notified owners = %v, want [1]", notified)
	}
}
func TestReceiptAPIOwnershipDecimalsRevisionReviewAndTelegramLink(t *testing.T) {
	store := memory.New()
	auth := auth.New(&memoryTokens{}, map[int64]struct{}{1: {}})
	receipts := receipt.New(store)
	handler := NewWithReceipts(budget.New(store, time.UTC), nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), auth, "family_bot", nil, nil, receipts)
	member := loginAs(t, handler, auth, 2)
	admin := loginAs(t, handler, auth, 1)
	request := func(method, path, body string, session *string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if session != nil {
			authorize(r, session)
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
	linkRequest := httptest.NewRequest("GET", path+"/telegram", nil)
	linkRequest.Header.Set("Accept", "application/json")
	authorize(linkRequest, member)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, linkRequest)
	if w.Code != 200 || w.Body.String() != `{"link":"https://t.me/family_bot?start=receipt_`+draft.ID+`"}`+"\n" {
		t.Fatalf("bot link=%d %s", w.Code, w.Body.String())
	}
	noAuth := NewWithReceipts(budget.New(store, time.UTC), nil, nil, slog.Default(), nil, "family_bot", nil, nil, receipts)
	w = httptest.NewRecorder()
	noAuth.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
	if w.Code != 401 {
		t.Fatalf("no-auth bypass=%d", w.Code)
	}
}
