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

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const testAdminToken = "0123456789abcdef0123456789abcdef"

type fakeAdminSQL struct {
	query string
	write bool
}

func (f *fakeAdminSQL) Run(_ context.Context, query string, write bool) (domain.AdminSQLResult, error) {
	f.query, f.write = query, write
	value := "1"
	return domain.AdminSQLResult{Sets: []domain.AdminSQLSet{{Command: "SELECT 1", Columns: []string{"x"}, Rows: [][]*string{{&value}}}}}, nil
}

type fakeAdminLogs struct{ filter domain.LogFilter }

func (f *fakeAdminLogs) Tail(service string, filter domain.LogFilter) ([]string, error) {
	f.filter = filter
	if service != "bot" {
		return nil, domain.ErrValidation
	}
	return []string{"строка"}, nil
}

func adminRequest(h http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func TestAdminIsHiddenWithoutStrongToken(t *testing.T) {
	for _, token := range []string{"", "short"} {
		h := NewAdmin(token, &fakeAdminSQL{}, &fakeAdminLogs{}, quiet())
		if w := adminRequest(h, http.MethodPost, "/api/admin/sql", token, `{"query":"select 1"}`); w.Code != http.StatusNotFound {
			t.Fatalf("token %q: status %d", token, w.Code)
		}
	}
}

func TestAdminSQLNeedsTokenAndPassesWriteFlag(t *testing.T) {
	sql := &fakeAdminSQL{}
	h := NewAdmin(testAdminToken, sql, nil, quiet())
	if w := adminRequest(h, http.MethodPost, "/api/admin/sql", "", `{"query":"select 1"}`); w.Code != http.StatusUnauthorized || sql.query != "" {
		t.Fatalf("no token: status %d, query %q", w.Code, sql.query)
	}
	w := adminRequest(h, http.MethodPost, "/api/admin/sql", testAdminToken, `{"query":"update users set name = name","write":true}`)
	if w.Code != http.StatusOK || sql.query != "update users set name = name" || !sql.write || !strings.Contains(w.Body.String(), `"command":"SELECT 1"`) {
		t.Fatalf("status %d, body %s, query %q, write %v", w.Code, w.Body, sql.query, sql.write)
	}
	if w := adminRequest(h, http.MethodPost, "/api/admin/sql", testAdminToken, `{"query":"  "}`); w.Code != http.StatusBadRequest {
		t.Fatalf("empty query status %d", w.Code)
	}
	if w := adminRequest(h, http.MethodGet, "/api/admin/logs?service=bot", testAdminToken, ""); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("logs without LOG_DIR status %d", w.Code)
	}
}

func TestWrongTokensAreThrottledButDoNotLockOutOwner(t *testing.T) {
	sql := &fakeAdminSQL{}
	now := time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)
	handler := newAdmin(testAdminToken, sql, nil, quiet(), func() time.Time { return now })
	wrong := "wrong-token-wrong-token-wrong-token"
	for range adminFailuresLimit {
		if w := adminRequest(handler, http.MethodPost, "/api/admin/sql", wrong, `{"query":"select 1"}`); w.Code != http.StatusUnauthorized {
			t.Fatalf("wrong token status %d", w.Code)
		}
	}
	if w := adminRequest(handler, http.MethodPost, "/api/admin/sql", wrong, `{"query":"select 1"}`); w.Code != http.StatusTooManyRequests {
		t.Fatalf("after %d wrong tokens status %d", adminFailuresLimit, w.Code)
	}
	if w := adminRequest(handler, http.MethodPost, "/api/admin/sql", testAdminToken, `{"query":"select 1"}`); w.Code != http.StatusOK || sql.query != "select 1" {
		t.Fatalf("owner is locked out by wrong tokens: status %d", w.Code)
	}
	now = now.Add(adminWindow)
	if w := adminRequest(handler, http.MethodPost, "/api/admin/sql", wrong, `{"query":"select 1"}`); w.Code != http.StatusUnauthorized {
		t.Fatalf("after the window status %d", w.Code)
	}
}

func TestAdminRequestsAreLimited(t *testing.T) {
	now := time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)
	handler := newAdmin(testAdminToken, &fakeAdminSQL{}, nil, quiet(), func() time.Time { return now })
	for i := range adminRequestsLimit {
		if w := adminRequest(handler, http.MethodPost, "/api/admin/sql", testAdminToken, `{"query":"select 1"}`); w.Code != http.StatusOK {
			t.Fatalf("request %d status %d", i+1, w.Code)
		}
	}
	if w := adminRequest(handler, http.MethodPost, "/api/admin/sql", testAdminToken, `{"query":"select 1"}`); w.Code != http.StatusTooManyRequests {
		t.Fatalf("over the limit status %d", w.Code)
	}
}

func TestAdminLogsFilters(t *testing.T) {
	logs := &fakeAdminLogs{}
	h := NewAdmin(testAdminToken, nil, logs, quiet())
	w := adminRequest(h, http.MethodGet, "/api/admin/logs?service=bot&lines=50&level=error&grep=долг&since=1h", testAdminToken, "")
	if w.Code != http.StatusOK || logs.filter.Lines != 50 || logs.filter.Level != "error" || logs.filter.Contains != "долг" || logs.filter.Since.IsZero() || !strings.Contains(w.Body.String(), "строка") {
		t.Fatalf("status %d, body %s, filter %+v", w.Code, w.Body, logs.filter)
	}
	for _, query := range []string{"service=db", "service=bot&lines=0", "service=bot&lines=5000", "service=bot&since=вчера"} {
		if w := adminRequest(h, http.MethodGet, "/api/admin/logs?"+query, testAdminToken, ""); w.Code != http.StatusBadRequest {
			t.Fatalf("%s: status %d", query, w.Code)
		}
	}
}
