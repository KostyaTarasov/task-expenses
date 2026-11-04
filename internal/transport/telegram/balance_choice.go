package telegram

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/assistant"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const balanceChoiceTTL = 10 * time.Minute

type pendingBalanceChoice struct {
	choice     assistant.BalanceChoice
	userID     int64
	chatID     int64
	messageID  int
	until      time.Time
	processing bool
}

func (h *Handler) offerBalanceChoice(ctx context.Context, b *bot.Bot, chatID, userID int64, choice assistant.BalanceChoice) {
	var random [12]byte
	if _, err := rand.Read(random[:]); err != nil {
		h.logger.Error("не удалось подготовить выбор способа сверки", "error", err)
		h.send(ctx, b, chatID, textUnavailable)
		return
	}
	token := base64.RawURLEncoding.EncodeToString(random[:])
	difference := choice.After - choice.Before
	text := fmt.Sprintf("«%s»: %s → %s (разница %s).\nКак учесть разницу?\n\nКорректировка — расход или доход в бюджете этого месяца.\nСтартовый остаток — изменит начальную сумму и историю счёта, без операции в бюджете.", choice.Name, money(choice.Before, choice.Currency), money(choice.After, choice.Currency), money(difference, choice.Currency))
	keyboard := models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
		{{Text: "Корректировка · в бюджет", CallbackData: "balance:" + token + ":operation"}},
		{{Text: "Стартовый · без операции", CallbackData: "balance:" + token + ":opening"}},
	}}
	if choice.First {
		if difference >= 0 {
			text = fmt.Sprintf("«%s»: стартовые накопления ещё не заданы. Разницу %s учту как стартовую сумму; бюджет месяца не изменится.", choice.Name, money(difference, choice.Currency))
			keyboard.InlineKeyboard = [][]models.InlineKeyboardButton{{{Text: "Учесть в стартовых", CallbackData: "balance:" + token + ":opening"}}}
		} else {
			text = fmt.Sprintf("«%s»: стартовые накопления ещё не заданы. Разницу %s запишу корректировкой в бюджет месяца.", choice.Name, money(difference, choice.Currency))
			keyboard.InlineKeyboard = [][]models.InlineKeyboardButton{{{Text: "Записать корректировку", CallbackData: "balance:" + token + ":operation"}}}
		}
	}
	sent, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: text, ReplyMarkup: keyboard})
	if err != nil {
		h.logger.Error("не удалось отправить выбор способа сверки", "error", err)
		h.send(ctx, b, chatID, "Не удалось показать кнопки. Баланс не менялся; повторите запрос.")
		return
	}
	h.balanceMu.Lock()
	if h.balanceChoices == nil {
		h.balanceChoices = map[string]*pendingBalanceChoice{}
	}
	for key, pending := range h.balanceChoices {
		if !time.Now().Before(pending.until) || pending.userID == userID && !pending.processing {
			delete(h.balanceChoices, key)
		}
	}
	h.balanceChoices[token] = &pendingBalanceChoice{choice: choice, userID: userID, chatID: chatID, messageID: sent.ID, until: time.Now().Add(balanceChoiceTTL)}
	h.balanceMu.Unlock()
}

func (h *Handler) handleBalanceChoice(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) bool {
	if !strings.HasPrefix(q.Data, "balance:") {
		return false
	}
	parts := strings.Split(q.Data, ":")
	if len(parts) != 3 || parts[2] != "operation" && parts[2] != "opening" {
		h.answer(ctx, b, q.ID, "Недействительный выбор", true)
		return true
	}
	h.balanceMu.Lock()
	pending := h.balanceChoices[parts[1]]
	valid := pending != nil && q.Message.Message != nil && q.Message.Message.Chat.Type == models.ChatTypePrivate && q.From.ID == pending.userID && q.Message.Message.Chat.ID == pending.chatID && q.Message.Message.ID == pending.messageID && time.Now().Before(pending.until) && (!pending.choice.First || (parts[2] == "opening") == (pending.choice.After >= pending.choice.Before))
	if !valid || pending.processing {
		h.balanceMu.Unlock()
		h.answer(ctx, b, q.ID, "Выбор истёк или уже обрабатывается. Назовите баланс ещё раз.", true)
		return true
	}
	pending.processing = true
	h.balanceMu.Unlock()
	h.answer(ctx, b, q.ID, "", false)
	requestCtx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	result, err := h.agent.ApplyBalanceChoice(requestCtx, pending.userID, pending.choice, parts[2] == "opening")
	if err != nil {
		h.balanceMu.Lock()
		pending.processing = false
		h.balanceMu.Unlock()
		if errors.Is(err, domain.ErrValidation) {
			h.send(ctx, b, pending.chatID, err.Error())
		} else {
			h.logger.Error("не удалось сверить баланс", "error", err, "user_id", pending.userID)
			h.send(ctx, b, pending.chatID, textUnavailable)
		}
		return true
	}
	h.balanceMu.Lock()
	delete(h.balanceChoices, parts[1])
	h.balanceMu.Unlock()
	label := "корректировка в бюджете"
	if result.OpeningFixed {
		label = "исправлен стартовый остаток без операции в бюджете"
	}
	if _, err := b.EditMessageReplyMarkup(ctx, &bot.EditMessageReplyMarkupParams{ChatID: pending.chatID, MessageID: pending.messageID}); err != nil {
		h.logger.Warn("не удалось убрать кнопки сверки", "error", err)
	}
	ids := h.sendWithMenu(ctx, b, pending.chatID, fmt.Sprintf("«%s»: было %s, стало %s. Разница %s — %s.", result.Name, money(result.Before, result.Currency), money(result.After, result.Currency), money(result.Difference, result.Currency), label))
	var expenses, incomes []int64
	if result.Expense != nil {
		expenses = append(expenses, result.Expense.ID)
	}
	if result.Income != nil {
		incomes = append(incomes, result.Income.ID)
	}
	h.rememberUndo(pending.chatID, ids, expenses, incomes)
	return true
}
