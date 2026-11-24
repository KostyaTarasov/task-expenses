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

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/auth"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/receipt"
)

func TestPrepareReceiptInvitationUsesAuthenticatedSender(t *testing.T) {
	store := memory.New()
	login := auth.New(&memoryTokens{}, nil)
	calls := 0
	prepare := func(ctx context.Context, owner int64, query string) (string, error) {
		calls++
		if _, ok := ctx.Deadline(); !ok || owner != 42 || query != "receipt_test" {
			t.Fatalf("параметры подготовки: %d, %q, есть срок: %v", owner, query, ok)
		}
		return "telegram-prepared", nil
	}
	handler := NewWithReceipts(budget.New(store, time.UTC), nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), login, "", nil, nil, receipt.New(store), WithReceiptInvitationPreparer(prepare))
	session := loginAs(t, handler, login, 42)
	for _, tt := range []struct {
		loggedIn bool
		body     string
		status   int
	}{
		{false, `{"query":"receipt_test"}`, http.StatusUnauthorized},
		{true, `{"query":"receipt_test","user_id":99}`, http.StatusBadRequest},
		{true, `{"query":"receipt_test"}`, http.StatusOK},
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/receipts/forward", strings.NewReader(tt.body))
		if tt.loggedIn {
			authorize(req, session)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != tt.status || tt.status == http.StatusOK && strings.TrimSpace(w.Body.String()) != `"telegram-prepared"` {
			t.Fatalf("подготовка: код %d, ответ %s", w.Code, w.Body.String())
		}
	}
	if calls != 1 {
		t.Fatalf("запросов на подготовку: %d", calls)
	}
}
