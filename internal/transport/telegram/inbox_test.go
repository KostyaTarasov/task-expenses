package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot/models"
)

type testInboxStore struct {
	mu       sync.Mutex
	attempts int
	queued   []domain.TelegramUpdate
}

func (s *testInboxStore) AcquireBot(context.Context, int64) (func(), <-chan error, error) {
	return func() {}, make(chan error), nil
}
func (s *testInboxStore) RecoverUpdates(context.Context, int64) error      { return nil }
func (s *testInboxStore) PollOffset(context.Context, int64) (int64, error) { return 0, nil }
func (s *testInboxStore) QueueUpdates(_ context.Context, _ int64, updates []domain.TelegramUpdate, _ int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.attempts++
	if s.attempts == 1 {
		return errors.New("temporary database failure")
	}
	s.queued = append(s.queued, updates...)
	return nil
}
func (s *testInboxStore) ClaimUpdate(context.Context, int64, int) (domain.TelegramUpdate, bool, error) {
	return domain.TelegramUpdate{}, false, nil
}
func (s *testInboxStore) FinishUpdate(context.Context, int64, int64) error { return nil }
func (s *testInboxStore) PruneUpdates(context.Context, int64) error        { return nil }

func TestPollingAcknowledgesOnlyAfterDurableInsert(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	offsets := []int64{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Offset int64 `json:"offset"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		offsets = append(offsets, request.Offset)
		w.Header().Set("Content-Type", "application/json")
		if request.Offset == 2 {
			cancel()
			_, _ = io.WriteString(w, `{"ok":true,"result":[]}`)
			return
		}
		_, _ = io.WriteString(w, `{"ok":true,"result":[{"update_id":1,"message":{"message_id":1,"from":{"id":7},"chat":{"id":7,"type":"private"},"text":"кофе 5"}}]}`)
	}))
	defer server.Close()
	h := &Handler{logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	store := &testInboxStore{}
	if err := h.pollInbox(ctx, 1, "test-token", store, 0, server.URL, server.Client(), &inboxSignal{}); err != nil {
		t.Fatal(err)
	}
	if len(offsets) != 3 || offsets[0] != 0 || offsets[1] != 0 || offsets[2] != 2 {
		t.Fatalf("acknowledged unstored update: %v", offsets)
	}
	if len(store.queued) != 1 || store.queued[0].UserID != 7 {
		t.Fatal("stored update differs")
	}
}
func TestHelpHasReservedPriorityAndFinancialInputKeepsOrder(t *testing.T) {
	for _, tc := range []struct {
		text     string
		priority int
	}{{buttonHelp, 2}, {"/help_debts", 2}, {buttonCapital, 1}, {buttonDebts, 1}, {"кофе 5", 0}, {"это было в лари", 0}} {
		user, priority := inboxRoute(&models.Update{Message: &models.Message{From: &models.User{ID: 7}, Text: tc.text}})
		if user != 7 || priority != tc.priority {
			t.Fatalf("%q routed to %d", tc.text, priority)
		}
	}
}

func TestPollingHonoursTelegramRetryAfter(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"ok":false,"error_code":429,"parameters":{"retry_after":30}}`)
	}))
	defer server.Close()
	_, err := fetchUpdates(context.Background(), server.Client(), server.URL, "test-token", 0)
	var limited *pollRetry
	if !errors.As(err, &limited) || limited.after.Seconds() != 30 {
		t.Fatalf("retry-after ignored: %v", err)
	}
}
