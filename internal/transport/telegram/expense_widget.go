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
	expenseWidgetUndoPrefix = "eu:"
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

func (h *Handler) buildExpenseWidgetChatData(ctx context.Context, userID, expenseID int64, toast string) (domain.Expense, string, error) {
	exp, err := h.service.Get(ctx, expenseID, &userID)
	if err != nil {
		return domain.Expense{}, "", err
	}
	what, amountStr := expenseDisplayParts(exp)
	payload := expenseWidgetPayload{
		ID:         exp.ID,
		What:       what,
		Amount:     amountStr,
		Category:   string(exp.Category),
		CatKey:     expenseWidgetCategoryKey(exp.Category),
		Categories: quickExpenseCategories(exp.Category),
		Toast:      truncateRunes(toast, 32),
	}
	if status, ok := h.findCategoryLimitStatus(ctx, userID, exp.Category); ok {
		pct := int((int64(status.Spent) * 100) / int64(status.Limit))
		payload.LimitSpent = shortRubles(status.Spent)
		payload.LimitTotal = shortRubles(status.Limit)
		payload.LimitPct = &pct
	}
	raw, err := marshalExpenseWidgetPayload(payload)
	if err != nil {
		return domain.Expense{}, "", err
	}
	return exp, raw, nil
}

func (h *Handler) undoneExpenseWidgetChatData(ctx context.Context, userID, expenseID int64) string {
	exp := domain.Expense{ID: expenseID}
	if h.service != nil && userID > 0 && expenseID > 0 {
		if current, err := h.service.Get(ctx, expenseID, &userID); err == nil {
			exp = current
		}
	}
	raw, err := undoneExpenseWidgetData(exp)
	if err != nil {
		return ""
	}
	return raw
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

func (h *Handler) expenseWidgetCaption(ctx context.Context, userID int64, exp domain.Expense) string {
	what, amountStr := expenseDisplayParts(exp)
	caption := fmt.Sprintf(textExpenseWidgetUpdated, what, amountStr, exp.Category)
	if status, ok := h.findCategoryLimitStatus(ctx, userID, exp.Category); ok {
		pct := int((int64(status.Spent) * 100) / int64(status.Limit))
		caption += fmt.Sprintf(textExpenseWidgetLimitStatus, exp.Category, shortRubles(status.Spent), shortRubles(status.Limit), pct)
	}
	return caption
}

func (h *Handler) trySendExpenseWidgetReply(ctx context.Context, b *bot.Bot, chatID int64, text string, expenses, incomes []int64, markup models.InlineKeyboardMarkup) (int, bool) {
	if len(expenses) != 1 || len(incomes) != 0 || h.widgets == nil || h.service == nil || b == nil || chatID <= 0 {
		return 0, false
	}
	if utf8.RuneCountInString(text) > 1024 {
		return 0, false
	}
	settings, err := h.widgets.Settings(ctx, chatID)
	if err != nil || !settings.Enabled {
		return 0, false
	}
	_, chatData, err := h.buildExpenseWidgetChatData(ctx, chatID, expenses[0], "")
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
	exp, chatData, err := h.buildExpenseWidgetChatData(ctx, userID, updated.ID, "✓ "+shortExpenseCategoryLabel(newCat))
	if err != nil {
		_ = h.answerWidgetQuery(ctx, b, q.ID, widgetErrorPayload(textWidgetActionFailed))
		return
	}
	_ = h.answerWidgetQuery(ctx, b, q.ID, chatData)
	if q.MessageID > 0 {
		if _, cleanData, err := h.buildExpenseWidgetChatData(ctx, userID, exp.ID, ""); err == nil {
			_ = h.editMessageWidgetData(ctx, b, userID, q.MessageID, cleanData)
		}
		caption := h.expenseWidgetCaption(ctx, userID, exp)
		markup, _ := h.undoReplyKeyboard([]int64{exp.ID}, nil)
		_, _ = b.EditMessageCaption(ctx, &bot.EditMessageCaptionParams{
			ChatID:      userID,
			MessageID:   q.MessageID,
			Caption:     caption,
			ReplyMarkup: markup,
		})
	}
	h.syncDashboard(ctx, b, userID, userID, false)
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
