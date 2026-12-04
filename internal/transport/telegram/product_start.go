package telegram

import (
	"context"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"
)

func (h *Handler) recordProductStart(ctx context.Context, m *models.Message) bool {
	if h.service == nil || m.Chat.ID != m.From.ID {
		return false
	}
	fields := strings.Fields(m.Text)
	if len(fields) == 0 || len(fields) > 2 {
		return false
	}
	command, target, _ := strings.Cut(strings.ToLower(fields[0]), "@")
	if command != "/start" || target != "" && !strings.EqualFold(target, strings.TrimPrefix(h.botUsername, "@")) {
		return false
	}
	payload := ""
	if len(fields) == 2 {
		payload = fields[1]
	}
	requestCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	first, err := h.service.RecordProductStart(requestCtx, m.From.ID, fullName(m.From.FirstName, m.From.LastName), payload)
	if err != nil {
		h.logger.Warn("не удалось учесть запуск бота", "user_id", m.From.ID, "error", err)
		return false
	}
	return first
}
