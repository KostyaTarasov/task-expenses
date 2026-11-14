package profile

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type profileRepository struct {
	deleted []int64
}

func (r *profileRepository) DeleteProfile(_ context.Context, userID int64) error {
	r.deleted = append(r.deleted, userID)
	return nil
}

func TestDeleteRequiresFreshConfirmationFromOwner(t *testing.T) {
	for _, tc := range []struct {
		name    string
		userID  int64
		elapsed time.Duration
		cancel  bool
		renew   bool
		want    bool
	}{
		{name: "owner confirms", userID: 42, want: true},
		{name: "other user", userID: 43},
		{name: "expired", userID: 42, elapsed: 5 * time.Minute},
		{name: "cancelled", userID: 42, cancel: true},
		{name: "superseded", userID: 42, renew: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &profileRepository{}
			s := New(repo)
			now := time.Now()
			s.now = func() time.Time { return now }
			token, err := s.RequestDeletion(42)
			if err != nil {
				t.Fatal(err)
			}
			now = now.Add(tc.elapsed)
			if tc.renew {
				if _, err := s.RequestDeletion(42); err != nil {
					t.Fatal(err)
				}
			}
			if tc.cancel && !s.TakeConfirmation(42, token) {
				t.Fatal("failed to cancel")
			}
			err = s.Delete(context.Background(), tc.userID, token)
			if tc.want {
				if err != nil || len(repo.deleted) != 1 || repo.deleted[0] != 42 {
					t.Fatalf("delete: %v, users: %v", err, repo.deleted)
				}
				if err := s.Delete(context.Background(), 42, token); !errors.Is(err, domain.ErrNotFound) {
					t.Fatalf("repeated deletion: %v", err)
				}
			} else if !errors.Is(err, domain.ErrNotFound) || len(repo.deleted) != 0 {
				t.Fatalf("unexpected deletion: %v, users: %v", err, repo.deleted)
			}
		})
	}
}
