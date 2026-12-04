package budget

import (
	"context"
	"regexp"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

var productSourceTag = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

func (s *Service) RecordProductStart(ctx context.Context, userID int64, name, payload string) (bool, error) {
	if userID <= 0 {
		return false, domain.ErrUnauthorized
	}
	repo, ok := s.repo.(interface {
		RecordProductStart(context.Context, int64, string, string) (bool, error)
	})
	if !ok {
		return false, nil
	}
	tag, ok := strings.CutPrefix(strings.ToLower(payload), "src_")
	if !ok || !productSourceTag.MatchString(tag) {
		tag = ""
	}
	return repo.RecordProductStart(ctx, userID, strings.TrimSpace(name), tag)
}

func (s *Service) RecordPhotoIntent(ctx context.Context, key, choice string) error {
	if key == "" {
		return domain.ErrValidation
	}
	switch choice {
	case "expense", "income", "debt", "split", "statement", "investments", "inspect":
	default:
		return domain.ErrValidation
	}
	if repo, ok := s.repo.(interface {
		RecordPhotoIntent(context.Context, string, string, domain.Date) error
	}); ok {
		return repo.RecordPhotoIntent(ctx, key, choice, domain.Date{Time: s.now().UTC()})
	}
	return nil
}
