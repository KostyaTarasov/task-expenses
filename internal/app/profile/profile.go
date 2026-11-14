package profile

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type Repository interface {
	DeleteProfile(ctx context.Context, userID int64) error
}

type Service struct {
	repo    Repository
	now     func() time.Time
	mu      sync.Mutex
	pending map[int64]confirmation
}

type confirmation struct {
	token string
	until time.Time
}

func New(repo Repository) *Service {
	return &Service{repo: repo, now: time.Now, pending: make(map[int64]confirmation)}
}

func (s *Service) RequestDeletion(userID int64) (string, error) {
	if userID <= 0 {
		return "", domain.ErrValidation
	}
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("создать подтверждение удаления: %w", err)
	}
	token := hex.EncodeToString(raw[:])
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, pending := range s.pending {
		if !now.Before(pending.until) {
			delete(s.pending, id)
		}
	}
	s.pending[userID] = confirmation{token: token, until: now.Add(5 * time.Minute)}
	return token, nil
}

func (s *Service) TakeConfirmation(userID int64, token string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	pending, ok := s.pending[userID]
	if !ok || pending.token != token {
		return false
	}
	delete(s.pending, userID)
	return s.now().Before(pending.until)
}

func (s *Service) Delete(ctx context.Context, userID int64, token string) error {
	if !s.TakeConfirmation(userID, token) {
		return domain.ErrNotFound
	}
	if err := s.repo.DeleteProfile(ctx, userID); err != nil {
		return fmt.Errorf("удалить профиль: %w", err)
	}
	return nil
}
