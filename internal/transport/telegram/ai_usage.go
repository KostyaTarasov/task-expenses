package telegram

import (
	"context"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type AIUsageRecorder interface {
	RecordAIUsage(context.Context, domain.AIUsageEvent) error
}

func (h *Handler) WithAIUsage(recorder AIUsageRecorder) *Handler {
	h.usage = recorder
	return h
}

func (h *Handler) recordAIUsage(ctx context.Context, userID int64, kind domain.AIUsageKind, usage *llm.Usage, succeeded bool) {
	if h.usage == nil || userID <= 0 || kind == "" {
		return
	}
	event := domain.AIUsageEvent{
		UserID:    userID,
		Kind:      kind,
		Succeeded: succeeded,
		At:        time.Now().UTC(),
	}
	if usage != nil {
		event.Calls = int(usage.Calls.Load())
		event.Attempts = int(usage.Attempts.Load())
		event.FailedAttempts = int(usage.FailedAttempts.Load())
		event.PromptTokens = int(usage.PromptTokens.Load())
		event.CachedTokens = int(usage.CachedTokens.Load())
		event.CompletionTokens = int(usage.CompletionTokens.Load())
		event.RequestBytes = usage.RequestBytes.Load()
	}
	if kind == domain.AIUsageText && succeeded && event.Calls == 0 && event.Attempts == 0 {
		return
	}
	if event.Calls == 0 && succeeded {
		event.Calls = 1
	}
	if event.Attempts == 0 {
		event.Attempts = max(1, event.Calls+event.FailedAttempts)
	}
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := h.usage.RecordAIUsage(recordCtx, event); err != nil {
		h.logger.Warn("не удалось записать статистику использования ИИ", "user_id", userID, "kind", kind, "error", err)
	}
}
