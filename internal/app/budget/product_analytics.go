package budget

import (
	"context"
	"regexp"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

var productSourceTag = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

func (s *Service) RecordProductStart(ctx context.Context, userID int64, name, payload string) error {
	if userID <= 0 {
		return domain.ErrUnauthorized
	}
	repo, ok := s.repo.(interface {
		RecordProductStart(context.Context, int64, string, string) error
	})
	if !ok {
		return nil
	}
	tag, ok := strings.CutPrefix(strings.ToLower(payload), "src_")
	if !ok || !productSourceTag.MatchString(tag) {
		tag = ""
	}
	return repo.RecordProductStart(ctx, userID, strings.TrimSpace(name), tag)
}
