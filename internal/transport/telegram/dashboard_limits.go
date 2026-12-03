package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const dashboardLimitsPrefix = "limit:"
const dashboardLimitsPageSize = 5

var defaultDashboardLimitCurrencies = []string{"RUB", "USD", "EUR", "GEL", "KZT", "TRY", "AMD", "CNY", "AED", "THB"}

type dashboardLimitsPage struct {
	Page            int         `json:"p"`
	Pages           int         `json:"n"`
	DefaultCurrency string      `json:"d,omitempty"`
	Currencies      []string    `json:"u,omitempty"`
	Categories      [][4]string `json:"c"`
}

func dashboardLimitCurrencies(defaultCurrency string, items []domain.CategoryLimitStatus, extra []string) []string {
	out := slices.Clone(defaultDashboardLimitCurrencies)
	add := func(code string) {
		code = strings.ToUpper(strings.TrimSpace(code))
		if budget.ValidCurrency(code) && !slices.Contains(out, code) && len(out) < 12 {
			out = append(out, code)
		}
	}
	add(defaultCurrency)
	for _, item := range items {
		add(item.Currency)
	}
	for _, code := range extra {
		add(code)
	}
	return out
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
	lang := h.language(ctx, userID)
	if userID <= 0 || q.Chat == nil || q.Chat.Type != models.ChatTypePrivate || q.Chat.ID != userID || q.MessageID <= 0 {
		return fail(langText(textInvalidButton, textInvalidButtonEN, lang))
	}
	verb, value, _ := strings.Cut(action, ":")
	if verb == "page" {
		page, err := strconv.Atoi(value)
		pages := (len(domain.Categories) + dashboardLimitsPageSize - 1) / dashboardLimitsPageSize
		if err != nil || page < 0 || page >= pages {
			return fail(langText(textInvalidButton, textInvalidButtonEN, lang))
		}
		statuses, err := h.service.CategoryLimitStatuses(ctx, userID)
		if err != nil {
			h.logger.Warn("не удалось загрузить личные лимиты", "user_id", userID, "error", err)
			return fail(langText(textWidgetActionFailed, textWidgetActionFailedEN, lang))
		}
		defaultCurrency := "RUB"
		if setting, err := h.service.InputCurrency(ctx, userID); err == nil && budget.ValidCurrency(setting.Code) {
			defaultCurrency = setting.Code
		}
		accountCurrencies, _ := h.service.ForeignCurrencies(ctx, userID)
		limits := make(map[domain.Category]domain.CategoryLimitStatus, len(statuses.Items))
		for _, item := range statuses.Items {
			limits[item.Category] = item
		}
		start := page * dashboardLimitsPageSize
		result := dashboardLimitsPage{
			Page:            page,
			Pages:           pages,
			DefaultCurrency: defaultCurrency,
			Currencies:      dashboardLimitCurrencies(defaultCurrency, statuses.Items, accountCurrencies),
		}
		for _, category := range domain.Categories[start:min(start+dashboardLimitsPageSize, len(domain.Categories))] {
			amount, currency := "", ""
			if item := limits[category]; item.Limit > 0 {
				amount = item.Limit.String()
				currency = item.Currency
				if currency == "" {
					currency = "RUB"
				}
			}
			result.Categories = append(result.Categories, [4]string{
				expenseWidgetCategoryKey(category), capitalizeFirst(string(category)), amount, currency,
			})
		}
		raw, err := json.Marshal(result)
		if err != nil || len(raw) > maxWidgetChatData {
			return fail(langText(textWidgetActionFailed, textWidgetActionFailedEN, lang))
		}
		h.answerDashboardWidgetQuery(ctx, b, q, string(raw))
		return true
	}
	key, input, hasAmount := strings.Cut(value, ":")
	category := expenseCategoryByKey(key)
	if category == "" {
		return fail(langText(textInvalidButton, textInvalidButtonEN, lang))
	}
	var amount domain.Money
	var currency string
	var toast string
	switch verb {
	case "set":
		amountInput, rawCurrency, _ := strings.Cut(input, ":")
		if strings.Contains(rawCurrency, ":") {
			return fail(langText(textInvalidButton, textInvalidButtonEN, lang))
		}
		var err error
		amount, err = domain.ParseMoney(amountInput)
		if err != nil {
			return fail(langText(textDashboardLimitInvalid, textDashboardLimitInvalidEN, lang))
		}
		currency = rawCurrency
		toast = langText(textDashboardLimitSaved, textDashboardLimitSavedEN, lang)
	case "remove":
		if hasAmount {
			return fail(langText(textInvalidButton, textInvalidButtonEN, lang))
		}
		toast = langText(textDashboardLimitRemoved, textDashboardLimitRemovedEN, lang)
	default:
		return fail(langText(textInvalidButton, textInvalidButtonEN, lang))
	}
	if err := h.service.SetCategoryLimit(ctx, domain.CategoryLimit{UserID: userID, Category: category, Amount: amount, Currency: currency}); err != nil {
		if errors.Is(err, domain.ErrValidation) && currency != "" && !strings.EqualFold(currency, "RUB") {
			return fail(langText(textDashboardLimitRateFailed, textDashboardLimitRateFailedEN, lang))
		}
		h.logger.Warn("не удалось изменить личный лимит", "user_id", userID, "error", err)
		return fail(langText(textWidgetActionFailed, textWidgetActionFailedEN, lang))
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
