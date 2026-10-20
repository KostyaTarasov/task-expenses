package telegram

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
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
	auth    *service.Auth
	panel   string

	investments *service.Investments
}

func New(a *agent.Agent, s *service.Expenses, allowed map[int64]struct{}, logger *slog.Logger) *Handler {
	return &Handler{agent: a, service: s, allowed: allowed, logger: logger, timeout: 90 * time.Second}
}

func (h *Handler) WithPanel(auth *service.Auth, panelURL string) *Handler {
	h.auth, h.panel = auth, panelURL
	return h
}

func (h *Handler) panelLink(ctx context.Context, userID int64) (string, string) {
	if h.auth == nil || h.panel == "" {
		return "Веб-панель не настроена.", ""
	}
	token, err := h.auth.IssueLogin(ctx, userID)
	if err != nil {
		h.logger.Error("не удалось выдать ссылку для входа", "error", err, "user_id", userID)
		return "Не удалось подготовить ссылку, попробуйте позже.", ""
	}
	return "🔐 Вход в веб-панель", h.panel + "/api/auth/login?token=" + token
}

func (h *Handler) sendPanel(ctx context.Context, b *bot.Bot, chatID int64, text, link string) {
	if link == "" {
		h.send(ctx, b, chatID, text)
		return
	}
	_, err := b.SendMessage(ctx, &bot.SendMessageParams{
		ChatID:      chatID,
		Text:        text,
		ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: "Открыть панель", URL: link}}}},
	})
	if err != nil {
		h.logger.Warn("Telegram не принял кнопку со ссылкой, отправляю текстом", "error", err)
		disabled := true
		if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: text + "\n" + link, LinkPreviewOptions: &models.LinkPreviewOptions{IsDisabled: &disabled}}); err != nil {
			h.logger.Error("не удалось отправить ссылку для входа", "error", err)
		}
	}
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
	if action := actionFor(m.Text); action != actionNone {
		h.runMenu(requestCtx, b, m.Chat.ID, m.From.ID, action)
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
			h.send(ctx, b, m.Chat.ID, "Все модели ИИ сейчас перегружены. Попробуйте "+retryText(err)+".")
			return
		}
		h.send(ctx, b, m.Chat.ID, "Сервис сейчас недоступен, попробуйте позже")
		return
	}
	h.sendWithMenu(ctx, b, m.Chat.ID, answer)
}

func (h *Handler) sendWithMenu(ctx context.Context, b *bot.Bot, chatID int64, text string) {
	h.sendMenuMessage(ctx, b, chatID, text, "")
}

func (h *Handler) sendMenuMessage(ctx context.Context, b *bot.Bot, chatID int64, text string, mode models.ParseMode) {
	if h.investments == nil && mode == "" {
		h.send(ctx, b, chatID, text)
		return
	}
	for len(text) > 0 {
		part, rest := nextMessageChunk(text)
		if mode != "" {
			part, rest = text, ""
		}
		params := &bot.SendMessageParams{ChatID: chatID, Text: part, ParseMode: mode}
		if rest == "" && h.investments != nil {
			params.ReplyMarkup = menuKeyboard()
		}
		if _, err := b.SendMessage(ctx, params); err != nil {
			h.logger.Error("не удалось отправить сообщение в Telegram", "error", err)
			return
		}
		text = rest
	}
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

func retryText(err error) string {
	var limited *llm.RateLimitError
	if !errors.As(err, &limited) || limited.RetryAfter <= 0 {
		return "через минуту"
	}
	seconds := int((limited.RetryAfter + time.Second - 1) / time.Second)
	if seconds < 60 {
		return "через " + plural(seconds, "секунду", "секунды", "секунд")
	}
	minutes := (seconds + 59) / 60
	if minutes < 60 {
		return "через " + plural(minutes, "минуту", "минуты", "минут")
	}
	hours := (minutes + 59) / 60
	return "через " + plural(hours, "час", "часа", "часов")
}

func plural(n int, one, few, many string) string {
	word := many
	switch {
	case n%10 == 1 && n%100 != 11:
		word = one
	case n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14):
		word = few
	}
	return strconv.Itoa(n) + " " + word
}
