package telegram

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/agent"
	"github.com/KostyaTarasov/task-expenses/internal/llm"
	"github.com/KostyaTarasov/task-expenses/internal/service"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

type Handler struct {
	agent   *agent.Agent
	service *service.Expenses
	allowed map[int64]struct{}
	logger  *slog.Logger
	timeout time.Duration
}

func New(a *agent.Agent, s *service.Expenses, allowed map[int64]struct{}, logger *slog.Logger) *Handler {
	return &Handler{agent: a, service: s, allowed: allowed, logger: logger, timeout: 45 * time.Second}
}

func (h *Handler) Handle(ctx context.Context, b *bot.Bot, update *models.Update) {
	if update.Message == nil || update.Message.From == nil {
		return
	}
	m := update.Message
	if m.Chat.Type != models.ChatTypePrivate {
		return
	}
	if len(h.allowed) > 0 {
		if _, ok := h.allowed[m.From.ID]; !ok {
			h.send(ctx, b, m.Chat.ID, "Нет доступа")
			return
		}
	}
	if strings.TrimSpace(m.Text) == "" {
		h.send(ctx, b, m.Chat.ID, "Понимаю только текст")
		return
	}
	requestCtx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	name := strings.TrimSpace(strings.TrimSpace(m.From.FirstName) + " " + strings.TrimSpace(m.From.LastName))
	if err := h.service.UpsertUser(requestCtx, m.From.ID, name); err != nil {
		h.logger.Error("не удалось сохранить данные пользователя Telegram", "error", err)
		h.send(ctx, b, m.Chat.ID, "Сервис сейчас недоступен, попробуйте позже")
		return
	}
	_, _ = b.SendChatAction(requestCtx, &bot.SendChatActionParams{ChatID: m.Chat.ID, Action: models.ChatActionTyping})
	answer, err := h.agent.Handle(requestCtx, m.From.ID, m.Text)
	if err != nil {
		h.logger.Error("не удалось обработать запрос пользователя", "error", err, "user_id", m.From.ID)
		if errors.Is(err, llm.ErrDailyLimit) {
			h.send(ctx, b, m.Chat.ID, "На сегодня исчерпан суточный лимит бесплатных запросов к ИИ. Он обновится в 00:00 UTC, данные не потеряны.")
			return
		}
		if errors.Is(err, llm.ErrRateLimited) {
			h.send(ctx, b, m.Chat.ID, "Все модели ИИ сейчас перегружены. Попробуйте через минуту.")
			return
		}
		h.send(ctx, b, m.Chat.ID, "Сервис сейчас недоступен, попробуйте позже")
		return
	}
	h.send(ctx, b, m.Chat.ID, answer)
}

func (h *Handler) send(ctx context.Context, b *bot.Bot, chatID int64, text string) {
	for len(text) > 0 {
		part, rest := nextMessageChunk(text)
		if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: part}); err != nil {
			h.logger.Error("не удалось отправить сообщение в Telegram", "error", err)
			return
		}
		text = rest
	}
}

func nextMessageChunk(text string) (string, string) {
	const maxRunes = 4096

	runeCount, end, lastNewline := 0, 0, 0
	for index, char := range text {
		if runeCount == maxRunes {
			break
		}
		_, size := utf8.DecodeRuneInString(text[index:])
		runeCount++
		end = index + size
		if char == '\n' {
			lastNewline = end
		}
	}
	if end == len(text) {
		return text, ""
	}
	if lastNewline > 0 {
		end = lastNewline
	}
	return text[:end], text[end:]
}
