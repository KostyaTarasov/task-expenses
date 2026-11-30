package httpapi

import (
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
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestLimitStatusesIgnoreLegacyFamilyHeader(t *testing.T) {
	ctx := context.Background()
	repo := memory.New()
	for _, input := range []struct{ user, spent int64 }{{1, 80000}, {2, 20000}, {3, 99999999}} {
		if input.user != 3 {
			if err := repo.SetCategoryLimit(ctx, domain.CategoryLimit{UserID: input.user, Category: domain.Food, Amount: 100000}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := repo.CreateExpense(ctx, domain.CreateExpense{UserID: input.user, Amount: domain.Money(input.spent), Category: domain.Food, SpentAt: budget.DateOnly(time.Now(), time.UTC)}); err != nil {
			t.Fatal(err)
		}
	}
	login := auth.New(&memoryTokens{}, map[int64]struct{}{1: {}})
	handler := New(budget.New(repo, time.UTC), nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), login, "")
	anonymous := httptest.NewRecorder()
	handler.ServeHTTP(anonymous, httptest.NewRequest(http.MethodGet, "/api/limits/status?user_id=1", nil))
	if anonymous.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous=%d", anonymous.Code)
	}
	for _, tc := range []struct {
		user, forged, spent int64
		level               int
	}{{1, 2, 80000, 80}, {2, 1, 20000, 0}, {3, 1, 0, 0}} {
		session := loginAs(t, handler, login, tc.user)
		request := httptest.NewRequest(http.MethodGet, "/api/limits/status?user_id="+strconv.FormatInt(tc.forged, 10), nil)
		authorize(request, session)
		request.Header.Set("X-Family-View", "1")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusOK || response.Result().Header.Get("Cache-Control") != "private, no-store" {
			t.Fatalf("response=%d %v %s", response.Code, response.Result().Header, response.Body)
		}
		var value domain.CategoryLimitStatuses
		if err := json.Unmarshal(response.Body.Bytes(), &value); err != nil {
			t.Fatal(err)
		}
		if tc.user == 3 {
			if len(value.Items) != 0 {
				t.Fatalf("without limit=%+v", value)
			}
		} else if len(value.Items) != 1 || value.Items[0].Spent != domain.Money(tc.spent) || value.Items[0].Level != tc.level {
			t.Fatalf("user %d: %+v", tc.user, value)
		}
	}
}
