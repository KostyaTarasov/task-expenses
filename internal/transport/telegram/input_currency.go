package telegram

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func (h *Handler) inputCurrencyCommand(ctx context.Context, b *bot.Bot, m *models.Message) bool {
	command, arg, _ := strings.Cut(strings.TrimSpace(m.Text), " ")
	if command != "/currency" {
		return false
	}
	if h.service == nil {
		h.send(ctx, b, m.Chat.ID, textInputCurrencyFailed)
		return true
	}
	h.clearPending(m.From.ID)
	arg = strings.TrimSpace(arg)
	if arg == "" {
		h.send(ctx, b, m.Chat.ID, textInputCurrencyHelp)
		return true
	}
	request, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	if err := h.service.UpsertUser(request, m.From.ID, fullName(m.From.FirstName, m.From.LastName)); err != nil {
		h.logger.Error("не удалось сохранить пользователя при смене валюты", "user_id", m.From.ID, "error", err)
		h.send(request, b, m.Chat.ID, textInputCurrencyFailed)
		return true
	}
	setting, err := h.service.SetInputCurrency(request, m.From.ID, arg, false)
	if err != nil {
		if errors.Is(err, domain.ErrValidation) {
			h.send(request, b, m.Chat.ID, err.Error())
		} else {
			h.logger.Error("не удалось сменить валюту ввода", "user_id", m.From.ID, "error", err)
			h.send(request, b, m.Chat.ID, textInputCurrencyFailed)
		}
		return true
	}
	h.send(request, b, m.Chat.ID, fmt.Sprintf(textInputCurrencySaved, setting.Code))
	return true
}
