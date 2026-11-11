package telegram

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const (
	undoPrefix   = "undo:"
	undoKeep     = "undo_keep"
	undoTTL      = 48 * time.Hour
	undoPerChat  = 50
	undoReaction = "👎"
)

type undoEntry struct {
	expenses []int64
	incomes  []int64
	until    time.Time
}

// shortcut: связь ответа с записями хранится в памяти и теряется при перезапуске бота, хранить в базе, если этого станет мало.
func (h *Handler) rememberUndo(chatID int64, messageIDs []int, expenses, incomes []int64) {
	if len(messageIDs) == 0 || len(expenses)+len(incomes) == 0 {
		return
	}
	h.undoMu.Lock()
	defer h.undoMu.Unlock()
	if h.undo == nil {
		h.undo = map[int64]map[int]undoEntry{}
	}
	chat := h.undo[chatID]
	if chat == nil {
		chat = map[int]undoEntry{}
		h.undo[chatID] = chat
	}
	now := time.Now()
	for id, entry := range chat {
		if now.After(entry.until) {
			delete(chat, id)
		}
	}
	for len(chat) >= undoPerChat {
		delete(chat, slices.Min(slices.Collect(maps.Keys(chat))))
	}
	for _, id := range messageIDs {
		chat[id] = undoEntry{expenses: expenses, incomes: incomes, until: now.Add(undoTTL)}
	}
}

func (h *Handler) undoEntry(chatID int64, messageID int, take bool) (undoEntry, bool) {
	h.undoMu.Lock()
	defer h.undoMu.Unlock()
	entry, ok := h.undo[chatID][messageID]
	if !ok || time.Now().After(entry.until) {
		return undoEntry{}, false
	}
	if take {
		for id, other := range h.undo[chatID] {
			if sameUndo(other, entry) {
				delete(h.undo[chatID], id)
			}
		}
	}
	return entry, true
}

func sameUndo(a, b undoEntry) bool {
	return a.until.Equal(b.until) && len(a.expenses) == len(b.expenses) && len(a.incomes) == len(b.incomes) &&
		(len(a.expenses) == 0 || a.expenses[0] == b.expenses[0]) && (len(a.incomes) == 0 || a.incomes[0] == b.incomes[0])
}

func addedReaction(update *models.MessageReactionUpdated, emoji string) bool {
	has := func(reactions []models.ReactionType) bool {
		for _, reaction := range reactions {
			if reaction.ReactionTypeEmoji != nil && reaction.ReactionTypeEmoji.Emoji == emoji {
				return true
			}
		}
		return false
	}
	return has(update.NewReaction) && !has(update.OldReaction)
}

func (h *Handler) handleReaction(ctx context.Context, b *bot.Bot, update *models.MessageReactionUpdated) {
	h.logger.Info("реакция на сообщение", "chat_id", update.Chat.ID, "message_id", update.MessageID, "thumbs_down", addedReaction(update, undoReaction))
	if update.User == nil || update.Chat.Type != models.ChatTypePrivate || update.User.ID != update.Chat.ID || !addedReaction(update, undoReaction) {
		return
	}
	entry, ok := h.undoEntry(update.Chat.ID, update.MessageID, false)
	if !ok {
		return
	}
	lines := h.undoLines(ctx, update.User.ID, entry)
	if len(lines) == 0 {
		return
	}
	_, err := b.SendMessage(ctx, &bot.SendMessageParams{
		ChatID:          update.Chat.ID,
		Text:            textUndoAsk + "\n" + strings.Join(lines, "\n"),
		ReplyParameters: &models.ReplyParameters{MessageID: update.MessageID, AllowSendingWithoutReply: true},
		ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{
			{Style: "danger", Text: buttonUndoDelete, CallbackData: undoPrefix + strconv.Itoa(update.MessageID)},
			{Text: buttonUndoKeep, CallbackData: undoKeep},
		}}},
	})
	if err != nil {
		h.logger.Warn("не удалось предложить отмену записи", "error", err)
	}
}

func (h *Handler) undoLines(ctx context.Context, userID int64, entry undoEntry) []string {
	var lines []string
	for _, id := range entry.expenses {
		if e, err := h.service.Get(ctx, id, &userID); err == nil {
			lines = append(lines, undoLine(textUndoExpense, e.Comment, string(e.Category), e.Amount))
		}
	}
	for _, id := range entry.incomes {
		if i, err := h.service.GetIncome(ctx, id, &userID); err == nil {
			lines = append(lines, undoLine(textUndoIncome, i.Comment, string(i.Category), i.Amount))
		}
	}
	return lines
}

func undoLine(kind, comment, category string, amount interface{ String() string }) string {
	what, original := entryParts(comment, category)
	if original == "" {
		original = strings.ReplaceAll(amount.String(), ".", ",") + " ₽"
	}
	return "• " + kind + " «" + what + "» — " + original
}

func (h *Handler) handleUndoCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) bool {
	if q.Data != undoKeep && !strings.HasPrefix(q.Data, undoPrefix) {
		return false
	}
	message := q.Message.Message
	if message == nil || message.Chat.Type != models.ChatTypePrivate || message.Chat.ID != q.From.ID {
		h.answer(ctx, b, q.ID, "", false)
		return true
	}
	text := textUndoKept
	if q.Data != undoKeep {
		messageID, err := strconv.Atoi(strings.TrimPrefix(q.Data, undoPrefix))
		entry, ok := h.undoEntry(message.Chat.ID, messageID, true)
		if err != nil || !ok {
			h.answer(ctx, b, q.ID, textUndoExpired, true)
			return true
		}
		lines := h.undoLines(ctx, q.From.ID, entry)
		for _, id := range entry.expenses {
			if _, err := h.service.Delete(ctx, id, &q.From.ID); err != nil {
				h.logger.Warn("не удалось отменить расход", "error", err, "id", id)
			}
		}
		for _, id := range entry.incomes {
			if _, err := h.service.DeleteIncome(ctx, id, &q.From.ID); err != nil {
				h.logger.Warn("не удалось отменить доход", "error", err, "id", id)
			}
		}
		text = textUndoDone + "\n" + strings.Join(lines, "\n")
		h.syncDashboard(ctx, b, message.Chat.ID, q.From.ID, false)
	}
	h.answer(ctx, b, q.ID, "", false)
	if _, err := b.EditMessageText(ctx, &bot.EditMessageTextParams{ChatID: message.Chat.ID, MessageID: message.ID, Text: text}); err != nil {
		h.logger.Warn("не удалось обновить сообщение об отмене", "error", err)
	}
	return true
}
