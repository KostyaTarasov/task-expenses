package httpapi

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/memory"
	"github.com/KostyaTarasov/task-expenses/internal/app/auth"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/receipt"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type receiptAnalyticsRepo struct {
	*memory.Repository
	events []domain.ReceiptEvent
}

func (r *receiptAnalyticsRepo) RecordReceiptEvent(_ context.Context, event domain.ReceiptEvent) error {
	r.events = append(r.events, event)
	return errors.New("analytics unavailable")
}

func TestReceiptOpenAnalyticsRequiresAccessAndDoesNotBlockViewing(t *testing.T) {
	ctx := context.Background()
	repo := &receiptAnalyticsRepo{Repository: memory.New()}
	service := receipt.New(repo)
	draft, err := service.Create(ctx, 1, domain.ReceiptInput{Currency: "RUB", Total: 1000, Items: []domain.ReceiptItem{{ID: "a", Name: "Чай", Amount: 1000}}})
	if err != nil {
		t.Fatal(err)
	}
	view, err := service.StartCollaboration(ctx, draft.ID, 1, draft.Revision, "items")
	if err != nil {
		t.Fatal(err)
	}
	view, err = service.AddCollaborationParticipant(ctx, draft.ID, 1, view.Revision, 2, "Друг")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.PublishCollaboration(ctx, draft.ID, 1, view.Revision); err != nil {
		t.Fatal(err)
	}
	login := auth.New(&memoryTokens{}, map[int64]struct{}{3: {}})
	handler := NewWithReceipts(budget.New(repo, time.UTC), nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), login, "", nil, nil, service)
	for _, test := range []struct {
		user int64
		code int
	}{{1, http.StatusOK}, {3, http.StatusNotFound}, {2, http.StatusOK}} {
		session := loginAs(t, handler, login, test.user)
		r := httptest.NewRequest(http.MethodGet, "/api/receipts/"+draft.ID+"/collaboration", nil)
		authorize(r, session)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, r)
		if response.Code != test.code {
			t.Fatalf("user %d: %d %s", test.user, response.Code, response.Body)
		}
	}
	if len(repo.events) != 1 || repo.events[0].UserID != 2 || repo.events[0].Kind != "participant_opened" {
		t.Fatalf("events = %+v", repo.events)
	}
}
