package telegram

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/app/auth"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/app/credit"
	"github.com/KostyaTarasov/task-expenses/internal/app/debt"
	"github.com/KostyaTarasov/task-expenses/internal/app/invest"
	"github.com/KostyaTarasov/task-expenses/internal/assistant"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

type Handler struct {
	agent   *assistant.Agent
	service *budget.Service
	logger  *slog.Logger
	timeout time.Duration
	auth    *auth.Service
	panel   string

	investments *invest.Service
	debts       *debt.Service
	credits     *credit.Service
	botUsername string
}

func New(a *assistant.Agent, s *budget.Service, logger *slog.Logger) *Handler {
	return &Handler{agent: a, service: s, logger: logger, timeout: 90 * time.Second}
}

func (h *Handler) WithPanel(auth *auth.Service, panelURL string) *Handler {
	h.auth, h.panel = auth, panelURL
	return h
}

func (h *Handler) panelLink(ctx context.Context, userID int64) (string, string) {
	if h.auth == nil || h.panel == "" {
		return textPanelNotConfigured, ""
	}
	token, err := h.auth.IssueLogin(ctx, userID)
	if err != nil {
		h.logger.Error("не удалось выдать ссылку для входа", "error", err, "user_id", userID)
		return textPanelLinkFailed, ""
	}
	return textPanelTitle, h.panel + "/api/auth/login?token=" + token
}

func (h *Handler) sendPanel(ctx context.Context, b *bot.Bot, chatID int64, text, link string) {
	if link == "" {
		h.send(ctx, b, chatID, text)
		return
	}
	_, err := b.SendMessage(ctx, &bot.SendMessageParams{
		ChatID:      chatID,
		Text:        text,
		ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: textPanelButton, URL: link}}}},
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
	if update.CallbackQuery != nil {
		h.handleCallback(ctx, b, update.CallbackQuery)
		return
	}
	if update.Message == nil || update.Message.From == nil {
		return
	}
	m := update.Message
	if m.Chat.Type != models.ChatTypePrivate {
		return
	}
	if token, ok := inviteToken(m.Text); ok {
		requestCtx, cancel := context.WithTimeout(ctx, h.timeout)
		defer cancel()
		h.claimInvite(requestCtx, b, m, token)
		return
	}
	if m.UsersShared != nil {
		requestCtx, cancel := context.WithTimeout(ctx, h.timeout)
		defer cancel()
		h.inviteShared(requestCtx, b, m)
		return
	}
	if strings.TrimSpace(m.Text) == "" {
		h.send(ctx, b, m.Chat.ID, textOnlyText)
		return
	}
	requestCtx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	if err := h.service.UpsertUser(requestCtx, m.From.ID, fullName(m.From.FirstName, m.From.LastName)); err != nil {
		h.logger.Error("не удалось сохранить данные пользователя Telegram", "error", err)
		h.send(ctx, b, m.Chat.ID, textUnavailable)
		return
	}
	if action := actionFor(m.Text); action != actionNone {
		h.runMenu(requestCtx, b, m.Chat.ID, m.From.ID, action)
		return
	}
	_, _ = b.SendChatAction(requestCtx, &bot.SendChatActionParams{ChatID: m.Chat.ID, Action: models.ChatActionTyping})
	answer, createdDebts, err := h.agent.HandleWithEffects(requestCtx, m.From.ID, m.Text)
	if err != nil {
		h.logger.Error("не удалось обработать запрос пользователя", "error", err, "user_id", m.From.ID)
		if errors.Is(err, llm.ErrDailyLimit) {
			h.send(ctx, b, m.Chat.ID, textDailyLimit)
			return
		}
		if errors.Is(err, llm.ErrRateLimited) {
			h.send(ctx, b, m.Chat.ID, fmt.Sprintf(textOverloaded, retryText(err)))
			return
		}
		h.send(ctx, b, m.Chat.ID, textUnavailable)
		return
	}
	h.sendWithMenu(ctx, b, m.Chat.ID, answer)
	for _, debtID := range createdDebts {
		h.offerInvite(requestCtx, b, m.Chat.ID, m.From.ID, debtID)
	}
}

func (h *Handler) sendWithMenu(ctx context.Context, b *bot.Bot, chatID int64, text string) {
	h.sendMenuMessage(ctx, b, chatID, text, "")
}

func (h *Handler) sendMenuMessage(ctx context.Context, b *bot.Bot, chatID int64, text string, mode models.ParseMode) {
	if h.investments == nil && mode == "" {
		h.send(ctx, b, chatID, text)
		return
	}
	h.sendKeyboardMessage(ctx, b, chatID, text, mode, menuKeyboard())
}

// sendKeyboardMessage отправляет ответ и оставляет внизу keyboard; длинный текст режется на части,
// клавиатура прикрепляется к последней.
func (h *Handler) sendKeyboardMessage(ctx context.Context, b *bot.Bot, chatID int64, text string, mode models.ParseMode, keyboard models.ReplyKeyboardMarkup) {
	for len(text) > 0 {
		part, rest := nextMessageChunk(text)
		if mode != "" {
			part, rest = text, ""
		}
		params := &bot.SendMessageParams{ChatID: chatID, Text: part, ParseMode: mode}
		if rest == "" && h.investments != nil {
			params.ReplyMarkup = keyboard
		}
		_, err := b.SendMessage(ctx, params)
		if err != nil && strings.Contains(params.Text, expandableOpen) {
			// Старый клиент или API не принял сворачиваемую цитату — отправляем таблицу развёрнутой.
			h.logger.Warn("сворачиваемая цитата не принята, отправляю без неё", "error", err)
			params.Text = withoutExpandable(params.Text)
			_, err = b.SendMessage(ctx, params)
		}
		if err != nil {
			h.logger.Error("не удалось отправить сообщение в Telegram", "error", err)
			return
		}
		text = rest
	}
}

const expandableOpen = "<blockquote expandable>"

func withoutExpandable(text string) string {
	return strings.ReplaceAll(strings.ReplaceAll(text, expandableOpen, ""), "</blockquote>", "")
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
