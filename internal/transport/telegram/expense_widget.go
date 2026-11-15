package telegram

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

//go:embed expense_widget.html
var expenseWidgetHTML string

const (
	expenseWidgetSeenQuery  = "seen:e"
	expenseWidgetCatPrefix  = "ec2:"
	expenseWidgetLegacyCat  = "ec:"
	expenseWidgetUndoPrefix = "eu2:"
)

type expenseWidgetCat struct {
	Key  string `json:"k"`
	Name string `json:"n"`
}

type expenseWidgetPayload struct {
	ID         int64              `json:"id"`
	What       string             `json:"w,omitempty"`
	Amount     string             `json:"a"`
	Category   string             `json:"c"`
	CatKey     string             `json:"ck,omitempty"`
	Categories []expenseWidgetCat `json:"ks,omitempty"`
	LimitSpent string             `json:"ls,omitempty"`
	LimitTotal string             `json:"ll,omitempty"`
	LimitPct   *int               `json:"lp,omitempty"`
	Undone     bool               `json:"u,omitempty"`
	Toast      string             `json:"t,omitempty"`
}

var defaultQuickExpenseCategories = []domain.Category{
	domain.Food,
	domain.Cafes,
	domain.FastFood,
	domain.Transport,
	domain.Shopping,
	domain.Housing,
}

func shortExpenseCategoryLabel(c domain.Category) string {
	switch c {
	case domain.FastFood:
		return "фастфуд"
	case domain.Cafes:
		return "кафе"
	case domain.Health:
		return "аптека"
	case domain.Shopping:
		return "покупки"
	case domain.Housing:
		return "жильё"
	case domain.Other:
		return "прочее"
	case domain.Clothes:
		return "одежда"
	case domain.Telecom:
		return "связь"
	case domain.Beauty:
		return "уход"
	default:
		return string(c)
	}
}

func expenseWidgetCategoryKey(category domain.Category) string {
	hash := sha256.Sum256([]byte(category))
	return hex.EncodeToString(hash[:16])
}

func quickExpenseCategories(current domain.Category) []expenseWidgetCat {
	candidates := make([]domain.Category, 0, 6)
	if current.Valid() {
		candidates = append(candidates, current)
	}
	for _, cat := range defaultQuickExpenseCategories {
		if len(candidates) >= 5 {
			break
		}
		if !slices.Contains(candidates, cat) {
			candidates = append(candidates, cat)
		}
	}
	out := make([]expenseWidgetCat, 0, len(candidates))
	for _, cat := range candidates {
		out = append(out, expenseWidgetCat{
			Key:  expenseWidgetCategoryKey(cat),
			Name: shortExpenseCategoryLabel(cat),
		})
	}
	return out
}

func expenseDisplayParts(exp domain.Expense) (what string, amount string) {
	what, original := entryParts(exp.Comment, string(exp.Category))
	if original == "" {
		original = shortRubles(exp.Amount)
	}
	return truncateRunes(what, 48), truncateRunes(original, 32)
}

func (h *Handler) findCategoryLimitStatus(ctx context.Context, userID int64, category domain.Category) (domain.CategoryLimitStatus, bool) {
	if h.service == nil || userID <= 0 {
		return domain.CategoryLimitStatus{}, false
	}
	statuses, err := h.service.CategoryLimitStatuses(ctx, userID)
	if err != nil {
		return domain.CategoryLimitStatus{}, false
	}
	for _, item := range statuses.Items {
		if item.Category == category && item.Limit > 0 {
			return item, true
		}
	}
	return domain.CategoryLimitStatus{}, false
}

func (h *Handler) expenseReplyPayload(ctx context.Context, userID int64, exp domain.Expense) expenseWidgetPayload {
	what, amountStr := expenseDisplayParts(exp)
	payload := expenseWidgetPayload{
		ID:         exp.ID,
		What:       what,
		Amount:     amountStr,
		Category:   string(exp.Category),
		CatKey:     expenseWidgetCategoryKey(exp.Category),
		Categories: quickExpenseCategories(exp.Category),
	}
	if status, ok := h.findCategoryLimitStatus(ctx, userID, exp.Category); ok {
		pct := int((int64(status.Spent) * 100) / int64(status.Limit))
		payload.LimitSpent = shortRubles(status.Spent)
		payload.LimitTotal = shortRubles(status.Limit)
		payload.LimitPct = &pct
	}
	return payload
}

func undoneExpenseWidgetData(exp domain.Expense) (string, error) {
	what, amount := expenseDisplayParts(exp)
	return marshalExpenseWidgetPayload(expenseWidgetPayload{
		ID:       exp.ID,
		What:     what,
		Amount:   amount,
		Category: string(exp.Category),
		Undone:   true,
	})
}

func marshalExpenseWidgetPayload(payload expenseWidgetPayload) (string, error) {
	payload.Category = truncateRunes(payload.Category, 32)
	payload.Amount = truncateRunes(payload.Amount, 32)
	payload.LimitSpent = truncateRunes(payload.LimitSpent, 24)
	payload.LimitTotal = truncateRunes(payload.LimitTotal, 24)
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	if len(raw) <= maxWidgetChatData {
		return string(raw), nil
	}
	payload.Toast = ""
	if len(payload.Categories) > 3 {
		payload.Categories = payload.Categories[:3]
	}
	payload.What = truncateRunes(payload.What, 24)
	raw, err = json.Marshal(payload)
	if err != nil {
		return "", err
	}
	if len(raw) > maxWidgetChatData {
		return "", fmt.Errorf("размер chat_data виджета расхода %d превышает %d байт", len(raw), maxWidgetChatData)
	}
	return string(raw), nil
}

func (p expenseWidgetPayload) limitText() string {
	if p.LimitPct == nil {
		return ""
	}
	return fmt.Sprintf(textExpenseWidgetLimitStatus, p.Category, p.LimitSpent, p.LimitTotal, *p.LimitPct)
}

func withExpenseCategoryButtons(markup models.InlineKeyboardMarkup, p expenseWidgetPayload) models.InlineKeyboardMarkup {
	var buttons []models.InlineKeyboardButton
	for _, category := range p.Categories {
		if category.Key != p.CatKey {
			buttons = append(buttons, models.InlineKeyboardButton{
				Text:         "→ " + capitalizeFirst(category.Name),
				CallbackData: fmt.Sprintf("%s%d:%s", expenseWidgetCatPrefix, p.ID, category.Key),
			})
		}
	}
	for row := range slices.Chunk(buttons, 2) {
		markup.InlineKeyboard = append(markup.InlineKeyboard, row)
	}
	return markup
}

func (h *Handler) trySendExpenseWidgetReply(ctx context.Context, b *bot.Bot, chatID int64, text string, payload expenseWidgetPayload, markup models.InlineKeyboardMarkup) (int, bool) {
	if h.widgets == nil || b == nil {
		return 0, false
	}
	if utf8.RuneCountInString(text) > 1024 {
		return 0, false
	}
	settings, err := h.widgets.Settings(ctx, chatID)
	if err != nil || !settings.Enabled {
		return 0, false
	}
	chatData, err := marshalExpenseWidgetPayload(payload)
	if err != nil {
		return 0, false
	}
	msgID, err := h.sendWidget(ctx, b, sendWidgetParams{
		ChatID:       chatID,
		HTML:         expenseWidgetHTML,
		ChatData:     chatData,
		Caption:      text,
		AllowQueries: true,
		ReplyMarkup:  markup,
	})
	if err != nil || msgID <= 0 {
		h.logger.Warn("не удалось отправить карточку расхода виджетом, переключаю на текст", "user_id", chatID, "error", err)
		return 0, false
	}
	if err := h.widgets.RecordSent(ctx, chatID, msgID); err != nil {
		h.logger.Warn("не удалось отметить отправку карточки расхода", "user_id", chatID, "error", err)
	}
	h.recordWidgetEvent(ctx, domain.WidgetEventExpenseSent)
	return msgID, true
}

func parseExpenseCategoryQuery(data string) (int64, domain.Category, bool) {
	rest, ok := strings.CutPrefix(data, expenseWidgetCatPrefix)
	if !ok {
		return 0, "", false
	}
	idStr, key, ok := strings.Cut(rest, ":")
	if !ok || len(key) != 32 {
		return 0, "", false
	}
	expenseID, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || expenseID <= 0 {
		return 0, "", false
	}
	for _, category := range domain.Categories {
		if expenseWidgetCategoryKey(category) == key {
			return expenseID, category, true
		}
	}
	return 0, "", false
}

func parseExpenseUndoQuery(data string) (int64, bool) {
	idStr, ok := strings.CutPrefix(data, expenseWidgetUndoPrefix)
	if !ok {
		return 0, false
	}
	expenseID, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || expenseID <= 0 {
		return 0, false
	}
	return expenseID, true
}

func (h *Handler) handleExpenseWidgetCategoryQuery(ctx context.Context, b *bot.Bot, q *WidgetQuery) {
	userID := q.From.ID
	expenseID, newCat, ok := parseExpenseCategoryQuery(q.Data)
	if !ok {
		_ = h.answerWidgetQuery(ctx, b, q.ID, widgetErrorPayload(textWidgetActionFailed))
		return
	}
	updated, err := h.service.Update(ctx, expenseID, &userID, domain.UpdateExpense{Category: &newCat})
	if err != nil {
		h.logger.Warn("не удалось сменить категорию расхода из виджета", "user_id", userID, "expense_id", expenseID, "error", err)
		_ = h.answerWidgetQuery(ctx, b, q.ID, widgetErrorPayload(textWidgetActionFailed))
		return
	}
	defer h.recordWidgetEvent(ctx, domain.WidgetEventCategoryChanged)
	payload := h.expenseReplyPayload(ctx, userID, updated)
	payload.Toast = truncateRunes("✓ "+shortExpenseCategoryLabel(newCat), 32)
	chatData, err := marshalExpenseWidgetPayload(payload)
	if err != nil {
		_ = h.answerWidgetQuery(ctx, b, q.ID, widgetErrorPayload(textWidgetActionFailed))
		return
	}
	_ = h.answerWidgetQuery(ctx, b, q.ID, chatData)
	payload.Toast = ""
	if q.MessageID > 0 {
		h.refreshExpenseReply(ctx, b, userID, q.MessageID, payload, true)
	}
	h.syncDashboard(ctx, b, userID, userID, false)
}

func (h *Handler) handleExpenseCategoryCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) bool {
	if !strings.HasPrefix(q.Data, expenseWidgetCatPrefix) {
		return false
	}
	message := q.Message.Message
	userID := q.From.ID
	expenseID, category, ok := parseExpenseCategoryQuery(q.Data)
	if !ok || h.service == nil || userID <= 0 || message == nil || message.Chat.Type != models.ChatTypePrivate || message.Chat.ID != userID {
		h.answer(ctx, b, q.ID, textInvalidButton, true)
		return true
	}
	requestCtx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	expense, err := h.service.Update(requestCtx, expenseID, &userID, domain.UpdateExpense{Category: &category})
	if err != nil {
		h.logger.Warn("не удалось сменить категорию расхода кнопкой", "user_id", userID, "expense_id", expenseID, "error", err)
		h.answer(requestCtx, b, q.ID, textWidgetActionFailed, true)
		return true
	}
	h.answer(requestCtx, b, q.ID, "✓ "+shortExpenseCategoryLabel(category), false)
	payload := h.expenseReplyPayload(requestCtx, userID, expense)
	h.refreshExpenseReply(requestCtx, b, userID, message.ID, payload, message.Text == "" && message.Caption != "")
	h.syncDashboard(requestCtx, b, userID, userID, false)
	return true
}

func (h *Handler) refreshExpenseReply(ctx context.Context, b *bot.Bot, userID int64, messageID int, payload expenseWidgetPayload, isWidget bool) {
	markup, _ := h.undoReplyKeyboard([]int64{payload.ID}, nil)
	markup = withExpenseCategoryButtons(markup, payload)
	text := fmt.Sprintf(textExpenseWidgetUpdated, payload.What, payload.Amount, payload.Category) + payload.limitText()
	if isWidget {
		data, err := marshalExpenseWidgetPayload(payload)
		if err == nil {
			err = h.editMessageWidgetData(ctx, b, userID, messageID, data)
		}
		if err != nil && !isNotModifiedError(err) {
			h.logger.Warn("не удалось обновить виджет расхода", "user_id", userID, "error", withoutURL(err))
		}
		_, err = b.EditMessageCaption(ctx, &bot.EditMessageCaptionParams{
			ChatID: userID, MessageID: messageID, Caption: text, ReplyMarkup: markup,
		})
		if err != nil && !isNotModifiedError(err) {
			h.logger.Warn("не удалось обновить подпись расхода", "user_id", userID, "error", withoutURL(err))
		}
		return
	}
	if _, err := b.EditMessageText(ctx, &bot.EditMessageTextParams{
		ChatID: userID, MessageID: messageID, Text: text, ReplyMarkup: markup,
	}); err != nil && !isNotModifiedError(err) {
		h.logger.Warn("не удалось обновить сообщение о расходе", "user_id", userID, "error", withoutURL(err))
	}
}

func (h *Handler) handleExpenseWidgetUndoQuery(ctx context.Context, b *bot.Bot, q *WidgetQuery) {
	userID := q.From.ID
	answer := func(data string) {
		if err := h.answerWidgetQuery(ctx, b, q.ID, data); err != nil {
			h.logger.Warn("не удалось ответить на отмену расхода", "user_id", userID, "error", err)
		}
	}
	expenseID, ok := parseExpenseUndoQuery(q.Data)
	if !ok {
		answer(widgetErrorPayload(textWidgetActionFailed))
		return
	}
	exp, err := h.service.UndoExpense(ctx, expenseID, userID)
	if errors.Is(err, domain.ErrNotFound) {
		answer(widgetErrorPayload(textExpenseWidgetUndoMissing))
		return
	}
	if errors.Is(err, budget.ErrUndoExpired) {
		answer(widgetErrorPayload(textUndoTooOld))
		return
	}
	if err != nil {
		h.logger.Warn("не удалось отменить расход из виджета", "user_id", userID, "error", err)
		answer(widgetErrorPayload(textWidgetActionFailed))
		return
	}
	defer h.recordWidgetEvent(ctx, domain.WidgetEventWidgetUndo)
	h.forgetUndoByIDs(userID, undoEntry{expenses: []int64{expenseID}})
	undoneData, err := undoneExpenseWidgetData(exp)
	if err != nil {
		h.logger.Warn("не удалось подготовить состояние отменённого расхода", "user_id", userID, "error", err)
		answer(widgetErrorPayload(textWidgetActionFailed))
	} else {
		answer(undoneData)
	}
	if q.MessageID > 0 {
		if undoneData != "" {
			if err := h.editMessageWidgetData(ctx, b, userID, q.MessageID, undoneData); err != nil {
				h.logger.Warn("не удалось обновить виджет отменённого расхода", "user_id", userID, "error", err)
			}
		}
		caption := textUndoDone + "\n" + undoLine(textUndoExpense, exp.Comment, string(exp.Category), exp.Amount)
		if _, err := b.EditMessageCaption(ctx, &bot.EditMessageCaptionParams{
			ChatID:    userID,
			MessageID: q.MessageID,
			Caption:   caption,
		}); err != nil {
			h.logger.Warn("не удалось обновить подпись отменённого расхода", "user_id", userID, "error", err)
		}
	}
	h.syncDashboard(ctx, b, userID, userID, false)
}
