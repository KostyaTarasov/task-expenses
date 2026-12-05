package telegram

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/assistant"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const (
	undoPrefix       = "undo:"
	undoDirectPrefix = "undo_ops:"
	undoKeep         = "undo_keep"
	undoTTL          = budget.UndoWindow
	undoPerChat      = 50
	undoReaction     = "👎"
)

type undoEntry struct {
	expenses []int64
	incomes  []int64
	until    time.Time
}

func (h *Handler) sendEntryReply(ctx context.Context, b *bot.Bot, chatID int64, text string, expenses, incomes []int64) []int {
	if result := photoRunResultFrom(ctx); result != nil {
		result.text = text
		result.expenses = expenses
		result.incomes = incomes
	}
	if len(expenses)+len(incomes) == 0 {
		return h.sendWithMenu(ctx, b, chatID, text)
	}
	lang := h.language(ctx, chatID)
	editToken := h.editSessionToken(ctx, chatID, expenses, incomes)
	if result := photoRunResultFrom(ctx); result != nil {
		result.editToken = editToken
	}
	markup, ok := h.undoReplyKeyboard(expenses, incomes, !assistant.IsStatement(ctx), editToken, lang)
	if !ok {
		ids := h.sendWithMenu(ctx, b, chatID, text)
		h.rememberUndo(chatID, ids, expenses, incomes)
		return ids
	}
	if chatID > 0 && h.service != nil && len(expenses) == 1 && len(incomes) == 0 {
		if expense, err := h.service.Get(ctx, expenses[0], &chatID); err == nil {
			payload := expenseReplyPayload(expense)
			if msgID, ok := h.trySendExpenseWidgetReply(ctx, b, chatID, text, payload, markup); ok {
				h.rememberUndo(chatID, []int{msgID}, expenses, incomes)
				return []int{msgID}
			}
		} else {
			h.logger.Warn("не удалось загрузить карточку расхода", "user_id", chatID, "error", err)
		}
	}
	var ids []int
	for len(text) > 0 {
		part, rest := nextMessageChunk(text)
		params := &bot.SendMessageParams{ChatID: chatID, Text: part}
		if strings.Contains(part, "<b>") {
			params.ParseMode = models.ParseModeHTML
		}
		if rest == "" {
			params.ReplyMarkup = markup
		}
		sent, err := b.SendMessage(ctx, params)
		if err != nil && ctx.Err() == nil && strings.Contains(err.Error(), "GOAWAY") {
			h.logger.Warn("повтор отправки сообщения после разрыва HTTP/2")
			sent, err = b.SendMessage(ctx, params)
		}
		if err != nil {
			h.logger.Error("не удалось отправить сообщение в Telegram", "error", err)
			break
		}
		ids = append(ids, sent.ID)
		text = rest
	}
	h.rememberUndo(chatID, ids, expenses, incomes)
	h.addUndoFallback(ctx, b, chatID, ids, expenses, incomes, markup, lang)
	return ids
}

func (h *Handler) addUndoFallback(ctx context.Context, b *bot.Bot, chatID int64, ids []int, expenses, incomes []int64, markup models.InlineKeyboardMarkup, lang string) {
	if len(ids) == 0 {
		return
	}
	if _, ok := encodeUndoDirect(expenses, incomes); ok {
		return
	}
	messageID := ids[len(ids)-1]
	if _, ok := h.undoEntry(chatID, messageID); !ok {
		return
	}
	undo := models.InlineKeyboardButton{Text: langText(buttonUndoReply, buttonUndoReplyEN, lang), CallbackData: undoPrefix + strconv.Itoa(messageID)}
	row := []models.InlineKeyboardButton{undo}
	if len(markup.InlineKeyboard) > 0 {
		row = append(row, markup.InlineKeyboard[0]...)
	}
	_, err := b.EditMessageReplyMarkup(ctx, &bot.EditMessageReplyMarkupParams{
		ChatID:      chatID,
		MessageID:   messageID,
		ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{row}},
	})
	if err != nil {
		h.logger.Warn("не удалось добавить кнопку отмены", "error", err)
	}
}

func (h *Handler) undoReplyKeyboard(expenses, incomes []int64, one bool, editToken string, lang string) (models.InlineKeyboardMarkup, bool) {
	total := len(expenses) + len(incomes)
	data, undoOK := encodeUndoDirect(expenses, incomes)
	row := []models.InlineKeyboardButton{}
	if undoOK {
		row = append(row, models.InlineKeyboardButton{
			Text:         langText(buttonUndoReply, buttonUndoReplyEN, lang),
			CallbackData: data,
		})
	}
	if app := h.panelApp(); app != "" {
		path := "?tab=operations"
		if undoOK && one && total == 1 {
			path += "&operation=" + strings.TrimPrefix(data, undoDirectPrefix)
		}
		if total > 1 && editToken != "" {
			path += "&edit-session=" + editToken
		}
		row = append(row, models.InlineKeyboardButton{
			Text:   langText(buttonEditInPanel, buttonEditInPanelEN, lang),
			WebApp: &models.WebAppInfo{URL: app + path},
		})
	}
	if len(row) == 0 {
		return models.InlineKeyboardMarkup{}, false
	}
	return models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{row}}, true
}

func (h *Handler) editSessionToken(ctx context.Context, chatID int64, expenses, incomes []int64) string {
	if h.service == nil || h.panelApp() == "" || chatID <= 0 || len(expenses)+len(incomes) <= 1 {
		return ""
	}
	token, err := h.service.SaveEditSession(ctx, chatID, expenses, incomes)
	if err != nil {
		h.logger.Warn("не удалось создать сессию редактирования", "error", err)
		return ""
	}
	return token
}

func encodeUndoDirect(expenses, incomes []int64) (string, bool) {
	if len(expenses)+len(incomes) == 0 {
		return "", false
	}
	parts := make([]string, 0, len(expenses)+len(incomes))
	for _, id := range expenses {
		if id > 0 {
			parts = append(parts, "e"+strconv.FormatInt(id, 10))
		}
	}
	for _, id := range incomes {
		if id > 0 {
			parts = append(parts, "i"+strconv.FormatInt(id, 10))
		}
	}
	if len(parts) == 0 {
		return "", false
	}
	data := undoDirectPrefix + strings.Join(parts, ",")
	if len(data) > 64 {
		return "", false
	}
	return data, true
}

func parseUndoDirect(data string) (undoEntry, bool) {
	raw, ok := strings.CutPrefix(data, undoDirectPrefix)
	if !ok || raw == "" {
		return undoEntry{}, false
	}
	var entry undoEntry
	for _, token := range strings.Split(raw, ",") {
		if len(token) < 2 {
			return undoEntry{}, false
		}
		id, err := strconv.ParseInt(token[1:], 10, 64)
		if err != nil || id <= 0 {
			return undoEntry{}, false
		}
		switch token[0] {
		case 'e':
			entry.expenses = append(entry.expenses, id)
		case 'i':
			entry.incomes = append(entry.incomes, id)
		default:
			return undoEntry{}, false
		}
	}
	if len(entry.expenses)+len(entry.incomes) == 0 {
		return undoEntry{}, false
	}
	return entry, true
}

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

func (h *Handler) undoEntry(chatID int64, messageID int) (undoEntry, bool) {
	h.undoMu.Lock()
	defer h.undoMu.Unlock()
	entry, ok := h.undo[chatID][messageID]
	if !ok || time.Now().After(entry.until) {
		return undoEntry{}, false
	}
	return entry, true
}

func (h *Handler) forgetUndoByIDs(chatID int64, target undoEntry) {
	h.undoMu.Lock()
	defer h.undoMu.Unlock()
	for id, other := range h.undo[chatID] {
		if slices.Equal(other.expenses, target.expenses) && slices.Equal(other.incomes, target.incomes) {
			delete(h.undo[chatID], id)
		}
	}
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
	entry, ok := h.undoEntry(update.Chat.ID, update.MessageID)
	if !ok {
		return
	}
	lang := h.language(ctx, update.User.ID)
	lines := h.undoLines(ctx, update.User.ID, entry, lang)
	if len(lines) == 0 {
		return
	}
	_, err := b.SendMessage(ctx, &bot.SendMessageParams{
		ChatID:          update.Chat.ID,
		Text:            langText(textUndoAsk, textUndoAskEN, lang) + "\n" + strings.Join(lines, "\n"),
		ReplyParameters: &models.ReplyParameters{MessageID: update.MessageID, AllowSendingWithoutReply: true},
		ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{
			{Style: "danger", Text: langText(buttonUndoDelete, buttonUndoDeleteEN, lang), CallbackData: undoPrefix + strconv.Itoa(update.MessageID)},
			{Text: langText(buttonUndoKeep, buttonUndoKeepEN, lang), CallbackData: undoKeep},
		}}},
	})
	if err != nil {
		h.logger.Warn("не удалось предложить отмену записи", "error", err)
	}
}

func (h *Handler) undoLines(ctx context.Context, userID int64, entry undoEntry, lang string) []string {
	var lines []string
	for _, id := range entry.expenses {
		if e, err := h.service.Get(ctx, id, &userID); err == nil {
			lines = append(lines, undoLine(langText(textUndoExpense, textUndoExpenseEN, lang), e.Comment, string(e.Category), e.Amount))
		}
	}
	for _, id := range entry.incomes {
		if i, err := h.service.GetIncome(ctx, id, &userID); err == nil {
			lines = append(lines, undoLine(langText(textUndoIncome, textUndoIncomeEN, lang), i.Comment, string(i.Category), i.Amount))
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

func (h *Handler) deleteUndoRecords(ctx context.Context, userID int64, entry undoEntry, lang string) (lines []string, lastExpense domain.Expense, failure string) {
	failure = langText(textUndoFailed, textUndoFailedEN, lang)
	undoneExpense := false
	for _, id := range entry.expenses {
		if expense, err := h.service.UndoExpense(ctx, id, userID); errors.Is(err, budget.ErrUndoExpired) {
			failure = langText(textUndoTooOld, textUndoTooOldEN, lang)
		} else if err != nil {
			h.logger.Warn("не удалось отменить расход", "error", err, "id", id)
		} else {
			undoneExpense = true
			lastExpense = expense
			lines = append(lines, undoLine(langText(textUndoExpense, textUndoExpenseEN, lang), expense.Comment, string(expense.Category), expense.Amount))
		}
	}
	if undoneExpense {
		h.recordWidgetEvent(ctx, domain.WidgetEventButtonUndo)
	}
	for _, id := range entry.incomes {
		if income, err := h.service.UndoIncome(ctx, id, userID); errors.Is(err, budget.ErrUndoExpired) {
			failure = langText(textUndoTooOld, textUndoTooOldEN, lang)
		} else if err != nil {
			h.logger.Warn("не удалось отменить доход", "error", err, "id", id)
		} else {
			lines = append(lines, undoLine(langText(textUndoIncome, textUndoIncomeEN, lang), income.Comment, string(income.Category), income.Amount))
		}
	}
	return lines, lastExpense, failure
}

func (h *Handler) handleUndoCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) bool {
	if q.Data != undoKeep && !strings.HasPrefix(q.Data, undoPrefix) && !strings.HasPrefix(q.Data, undoDirectPrefix) {
		return false
	}
	message := q.Message.Message
	if message == nil || message.Chat.Type != models.ChatTypePrivate || message.Chat.ID != q.From.ID {
		h.answer(ctx, b, q.ID, "", false)
		return true
	}
	lang := h.language(ctx, q.From.ID)
	if strings.HasPrefix(q.Data, undoDirectPrefix) {
		entry, ok := parseUndoDirect(q.Data)
		if !ok || h.service == nil {
			h.answer(ctx, b, q.ID, langText(textUndoExpired, textUndoExpiredEN, lang), true)
			return true
		}
		isCaptionMsg := strings.TrimSpace(message.Text) == "" && strings.TrimSpace(message.Caption) != ""
		lines, expense, failure := h.deleteUndoRecords(ctx, q.From.ID, entry, lang)
		if len(lines) == 0 {
			h.answer(ctx, b, q.ID, failure, true)
			return true
		}
		h.forgetUndoByIDs(message.Chat.ID, entry)
		h.syncDashboard(ctx, b, message.Chat.ID, q.From.ID, false)
		h.answer(ctx, b, q.ID, "", false)
		text := langText(textUndoDone, textUndoDoneEN, lang) + "\n" + strings.Join(lines, "\n")
		if isCaptionMsg {
			if len(entry.expenses) == 1 && len(entry.incomes) == 0 {
				if undoneData, err := undoneExpenseWidgetData(expense); err == nil {
					if err := h.editMessageWidgetData(ctx, b, message.Chat.ID, message.ID, undoneData); err != nil {
						h.logger.Warn("не удалось обновить виджет после отмены", "error", err)
					}
				} else {
					h.logger.Warn("не удалось подготовить виджет после отмены", "error", err)
				}
			}
			caption := message.Caption + "\n\n" + text
			if _, err := b.EditMessageCaption(ctx, &bot.EditMessageCaptionParams{ChatID: message.Chat.ID, MessageID: message.ID, Caption: caption}); err != nil {
				h.logger.Warn("не удалось обновить подпись об отмене", "error", err)
			}
			return true
		}
		if strings.TrimSpace(message.Text) != "" {
			text = message.Text + "\n\n" + text
		}
		if _, err := b.EditMessageText(ctx, &bot.EditMessageTextParams{ChatID: message.Chat.ID, MessageID: message.ID, Text: text, ParseMode: undoParseMode(text)}); err != nil {
			h.logger.Warn("не удалось обновить сообщение об отмене", "error", err)
		}
		return true
	}
	text := langText(textUndoKept, textUndoKeptEN, lang)
	if q.Data != undoKeep {
		messageID, err := strconv.Atoi(strings.TrimPrefix(q.Data, undoPrefix))
		entry, ok := h.undoEntry(message.Chat.ID, messageID)
		if err != nil || !ok {
			h.answer(ctx, b, q.ID, langText(textUndoExpired, textUndoExpiredEN, lang), true)
			return true
		}
		lines, _, failure := h.deleteUndoRecords(ctx, q.From.ID, entry, lang)
		if len(lines) == 0 {
			h.answer(ctx, b, q.ID, failure, true)
			return true
		}
		h.forgetUndoByIDs(message.Chat.ID, entry)
		if _, err := b.EditMessageReplyMarkup(ctx, &bot.EditMessageReplyMarkupParams{ChatID: message.Chat.ID, MessageID: messageID}); err != nil {
			h.logger.Warn("не удалось убрать кнопки отмены", "error", err)
		}
		text = langText(textUndoDone, textUndoDoneEN, lang) + "\n" + strings.Join(lines, "\n")
		h.syncDashboard(ctx, b, message.Chat.ID, q.From.ID, false)
	}
	h.answer(ctx, b, q.ID, "", false)
	if _, err := b.EditMessageText(ctx, &bot.EditMessageTextParams{ChatID: message.Chat.ID, MessageID: message.ID, Text: text, ParseMode: undoParseMode(text)}); err != nil {
		h.logger.Warn("не удалось обновить сообщение об отмене", "error", err)
	}
	return true
}

func undoParseMode(text string) models.ParseMode {
	if strings.Contains(text, "<b>") {
		return models.ParseModeHTML
	}
	return ""
}
