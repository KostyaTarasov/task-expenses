package postgres

import (
	"context"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (p *Store) RecordAIUsage(ctx context.Context, event domain.AIUsageEvent) error {
	if event.UserID <= 0 || event.Kind == "" {
		return domain.ErrValidation
	}
	at := event.At
	if at.IsZero() {
		at = time.Now().UTC()
	}
	_, err := p.db(ctx).Exec(ctx, `INSERT INTO ai_usage_events(
		user_id, kind, calls, attempts, failed_attempts, prompt_tokens, cached_tokens, completion_tokens, request_bytes, succeeded, occurred_at
	) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		event.UserID, string(event.Kind), max(0, event.Calls), max(0, event.Attempts), max(0, event.FailedAttempts),
		max(0, event.PromptTokens), max(0, event.CachedTokens), max(0, event.CompletionTokens), max(0, event.RequestBytes), event.Succeeded, at)
	return err
}
