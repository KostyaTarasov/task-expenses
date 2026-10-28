package httpapi

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/auth"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/feedback"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestFeedbackAPIRequiresAdministratorForMetadataStatusAndImages(t *testing.T) {
	store := memory.New()
	if err := store.UpsertUser(context.Background(), 2, "Автор"); err != nil {
		t.Fatal(err)
	}
	service := feedback.New(store)
	var image bytes.Buffer
	if err := png.Encode(&image, smallImage()); err != nil {
		t.Fatal(err)
	}
	item, err := service.Submit(context.Background(), 2, "Ошибка со скриншотом", []domain.FeedbackUpload{{Data: image.Bytes()}})
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	auth := auth.New(&memoryTokens{}, map[int64]struct{}{1: {}})
	handler := NewWithFeedback(budget.New(store, time.UTC), nil, nil, logger, auth, "", nil, service)
	admin := loginAs(t, handler, auth, 1)
	member := loginAs(t, handler, auth, 2)
	path := "/api/feedback/" + strconv.FormatInt(item.ID, 10)
	imagePath := path + "/attachments/" + strconv.FormatInt(item.Attachments[0].ID, 10)
	call := func(h http.Handler, method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for _, test := range []struct{ method, path, body string }{{"GET", "/api/feedback", ""}, {"PATCH", path, `{"status":"reviewed"}`}, {"GET", imagePath, ""}} {
		if w := call(handler, test.method, test.path, test.body, nil); w.Code != 401 {
			t.Fatalf("anonymous %s=%d", test.path, w.Code)
		}
		if w := call(handler, test.method, test.path, test.body, member); w.Code != 403 {
			t.Fatalf("member %s=%d", test.path, w.Code)
		}
	}
	noAuth := NewWithFeedback(budget.New(store, time.UTC), nil, nil, logger, nil, "", nil, service)
	if w := call(noAuth, "GET", "/api/feedback", "", nil); w.Code != 401 {
		t.Fatalf("auth=nil bypass status=%d", w.Code)
	}
	w := call(handler, "GET", "/api/feedback?limit=25&status=new", "", admin)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Ошибка со скриншотом") || strings.Contains(w.Body.String(), "iVBOR") || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("admin list=%d %s", w.Code, w.Body.String())
	}
	w = call(handler, "GET", imagePath, "", admin)
	if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), image.Bytes()) || w.Header().Get("Content-Type") != "image/png" || w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("admin image=%d %+v", w.Code, w.Header())
	}
	if w = call(handler, "GET", path+"/attachments/999999", "", admin); w.Code != 404 {
		t.Fatalf("missing image=%d", w.Code)
	}
	if w = call(handler, "PATCH", path, `{"status":"reviewed"}`, admin); w.Code != 204 {
		t.Fatalf("admin status=%d %s", w.Code, w.Body.String())
	}
	if w = call(handler, "GET", "/api/feedback?limit=500", "", admin); w.Code != 400 {
		t.Fatalf("unbounded pagination=%d", w.Code)
	}
	if w = call(handler, "GET", "/api/feedback?status=reviewed", "", admin); w.Code != 200 || !strings.Contains(w.Body.String(), `"total_count":1`) {
		t.Fatalf("reviewed list=%d %s", w.Code, w.Body.String())
	}
}

func smallImage() *image.RGBA { return image.NewRGBA(image.Rect(0, 0, 1, 1)) }
