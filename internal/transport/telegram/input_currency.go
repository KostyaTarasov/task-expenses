package telegram

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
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
	request, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	arg = strings.TrimSpace(arg)
	if arg == "" {
		h.offerCurrencyMenu(request, b, m.Chat.ID, m.From.ID)
		return true
	}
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
	candidates, err := h.service.DefaultAccountCandidates(request, m.From.ID, setting.Code)
	if err == nil && setting.AccountID == nil {
		var valid []domain.Account
		for _, account := range candidates {
			if budget.ValidCurrency(account.Currency) || account.Currency == "USDT" {
				valid = append(valid, account)
			}
		}
		if len(valid) > 1 {
			h.offerDefaultAccountChoice(request, b, m.Chat.ID, m.From.ID, setting.Code, valid)
			return true
		}
	}
	h.send(request, b, m.Chat.ID, fmt.Sprintf(textInputCurrencySaved, setting.Code))
	return true
}
