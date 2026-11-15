package telegram

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const dashboardLimitsPrefix = "limit:"
const dashboardLimitsPageSize = 5

type dashboardLimitsPage struct {
	Page       int         `json:"p"`
	Pages      int         `json:"n"`
	Categories [][3]string `json:"c"`
}

func (h *Handler) handleDashboardLimitsQuery(ctx context.Context, b *bot.Bot, q *WidgetQuery) bool {
	action, ok := strings.CutPrefix(q.Data, dashboardLimitsPrefix)
	if !ok {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	fail := func(text string) bool {
		h.answerDashboardWidgetQuery(ctx, b, q, widgetErrorPayload(text))
		return true
	}
	userID := q.From.ID
	if userID <= 0 || q.Chat == nil || q.Chat.Type != models.ChatTypePrivate || q.Chat.ID != userID || q.MessageID <= 0 {
		return fail(textInvalidButton)
	}
	verb, value, _ := strings.Cut(action, ":")
	if verb == "page" {
		page, err := strconv.Atoi(value)
		pages := (len(domain.Categories) + dashboardLimitsPageSize - 1) / dashboardLimitsPageSize
		if err != nil || page < 0 || page >= pages {
			return fail(textInvalidButton)
		}
		statuses, err := h.service.CategoryLimitStatuses(ctx, userID)
		if err != nil {
			h.logger.Warn("не удалось загрузить личные лимиты", "user_id", userID, "error", err)
			return fail(textWidgetActionFailed)
		}
		limits := make(map[domain.Category]domain.Money, len(statuses.Items))
		for _, item := range statuses.Items {
			limits[item.Category] = item.Limit
		}
		start := page * dashboardLimitsPageSize
		result := dashboardLimitsPage{Page: page, Pages: pages}
		for _, category := range domain.Categories[start:min(start+dashboardLimitsPageSize, len(domain.Categories))] {
			amount := ""
			if limit := limits[category]; limit > 0 {
				amount = limit.String()
			}
			result.Categories = append(result.Categories, [3]string{
				expenseWidgetCategoryKey(category), capitalizeFirst(string(category)), amount,
			})
		}
		raw, err := json.Marshal(result)
		if err != nil || len(raw) > maxWidgetChatData {
			return fail(textWidgetActionFailed)
		}
		h.answerDashboardWidgetQuery(ctx, b, q, string(raw))
		return true
	}
	key, input, hasAmount := strings.Cut(value, ":")
	category := expenseCategoryByKey(key)
	if category == "" {
		return fail(textInvalidButton)
	}
	var amount domain.Money
	var toast string
	switch verb {
	case "set":
		var err error
		amount, err = domain.ParseMoney(input)
		if err != nil {
			return fail(textDashboardLimitInvalid)
		}
		toast = textDashboardLimitSaved
	case "remove":
		if hasAmount {
			return fail(textInvalidButton)
		}
		toast = textDashboardLimitRemoved
	default:
		return fail(textInvalidButton)
	}
	if err := h.service.SetCategoryLimit(ctx, domain.CategoryLimit{UserID: userID, Category: category, Amount: amount}); err != nil {
		h.logger.Warn("не удалось изменить личный лимит", "user_id", userID, "error", err)
		return fail(textWidgetActionFailed)
	}
	raw, err := json.Marshal(map[string]string{"ok": toast})
	if err != nil {
		h.logger.Warn("не удалось подготовить ответ о лимите", "user_id", userID, "error", err)
	}
	h.answerDashboardWidgetQuery(ctx, b, q, string(raw))
	dash, err := h.service.DailyDashboard(ctx, userID)
	if err != nil {
		h.logger.Warn("не удалось собрать дневную панель после изменения лимита", "user_id", userID, "error", err)
		return true
	}
	h.updateDashboardWidget(ctx, b, q, dash)
	return true
}
