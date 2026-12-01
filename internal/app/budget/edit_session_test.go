package budget

import (
	"context"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestSaveEditSessionScopedToUser(t *testing.T) {
	repo := &editSessionRepo{}
	s := New(repo, time.UTC)
	token, err := s.SaveEditSession(context.Background(), 7, []int64{1, 2}, []int64{3})
	if err != nil {
		t.Fatalf("SaveEditSession: %v", err)
	}
	if token != "token" {
		t.Fatalf("token = %q", token)
	}
	if repo.userID != 7 {
		t.Fatalf("userID = %d", repo.userID)
	}
	if len(repo.expenseIDs) != 2 || repo.expenseIDs[0] != 1 || repo.expenseIDs[1] != 2 {
		t.Fatalf("expenseIDs = %v", repo.expenseIDs)
	}
	if len(repo.incomeIDs) != 1 || repo.incomeIDs[0] != 3 {
		t.Fatalf("incomeIDs = %v", repo.incomeIDs)
	}
	if !repo.expiresAt.After(time.Now()) {
		t.Fatalf("expiresAt = %v", repo.expiresAt)
	}
	if _, err := s.SaveEditSession(context.Background(), 0, nil, nil); err != domain.ErrUnauthorized {
		t.Fatalf("err = %v", err)
	}
}

type editSessionRepo struct {
	fakeRepo
	userID     int64
	expenseIDs []int64
	incomeIDs  []int64
	expiresAt  time.Time
}

func (r *editSessionRepo) CreateOperationEditSession(_ context.Context, userID int64, expenseIDs, incomeIDs []int64, expiresAt time.Time) (string, error) {
	r.userID = userID
	r.expenseIDs = expenseIDs
	r.incomeIDs = incomeIDs
	r.expiresAt = expiresAt
	return "token", nil
}
