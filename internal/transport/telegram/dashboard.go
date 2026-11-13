package telegram

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"mime/multipart"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

//go:embed dashboard_widget.html
var dashboardWidgetHTML string

const (
	quickSpendPrefix       = "qe:"
	quickSpendWidgetPrefix = "qe2:"
	quickSpendRefreshData  = "qe:refresh"
	quickRepeatPrefix      = "qe:repeat:"
	widgetSeenQuery        = "seen"
	maxWidgetChatData      = 1024
)

type WidgetQuery struct {
	ID           string       `json:"id"`
	From         models.User  `json:"from"`
	Chat         *models.Chat `json:"chat,omitempty"`
	MessageID    int          `json:"message_id,omitempty"`
	ChatInstance string       `json:"chat_instance,omitempty"`
	Data         string       `json:"data"`
	WidgetID     string       `json:"widget_id,omitempty"`
}

type widgetQueryKey struct{}

func WithWidgetQuery(ctx context.Context, q *WidgetQuery) context.Context {
	return context.WithValue(ctx, widgetQueryKey{}, q)
}

func widgetQueryFromContext(ctx context.Context) *WidgetQuery {
	q, _ := ctx.Value(widgetQueryKey{}).(*WidgetQuery)
	return q
}

type widgetDashboardPayload struct {
	HasBase bool        `json:"h,omitempty"`
	Title   string      `json:"t,omitempty"`
	Main    string      `json:"b"`
	Sub     string      `json:"m,omitempty"`
	Percent int         `json:"p"`
	Limits  [][3]any    `json:"l,omitempty"`
	Quick   [][2]string `json:"a,omitempty"`
	Toast   string      `json:"ok,omitempty"`
}

func widgetErrorPayload(msg string) string {
	raw, err := json.Marshal(struct {
		Error string `json:"e"`
	}{Error: truncateRunes(msg, 64)})
	if err != nil {
		return ""
	}
	return string(raw)
}

func compressedWidgetLen(raw string) (int, error) {
	var buf bytes.Buffer
	zw, err := zlib.NewWriterLevel(&buf, zlib.BestCompression)
	if err != nil {
		return 0, err
	}
	if _, err := zw.Write([]byte(raw)); err != nil {
		_ = zw.Close()
		return 0, err
	}
	if err := zw.Close(); err != nil {
		return 0, err
	}
	return buf.Len(), nil
}

func shortRubles(m domain.Money) string {
	val := int64(m)
	sign := ""
	if val < 0 {
		sign, val = "−", -val
	}
	if val%100 == 0 {
		return fmt.Sprintf("%s%s ₽", sign, groupDigits(val/100))
	}
	return fmt.Sprintf("%s%s,%02d ₽", sign, groupDigits(val/100), val%100)
}

func dashboardCaption(dash domain.DailyDashboard) string {
	if dash.HasBudgetBase {
		return fmt.Sprintf(textDashboardCaptionBase, shortRubles(dash.CanSpendToday), dash.MonthPercent)
	}
	return fmt.Sprintf(textDashboardCaptionSpent, shortRubles(dash.TodaySpent), shortRubles(dash.MonthSpent))
}

func formatDashboardText(dash domain.DailyDashboard) string {
	lines := []string{"📌 <b>" + html.EscapeString(dashboardCaption(dash)) + "</b>"}
	if dash.HasBudgetBase {
		lines = append(lines, fmt.Sprintf("%s <b>%d%%</b> · %s из %s · %s",
			textProgressBar(dash.MonthPercent),
			dash.MonthPercent,
			html.EscapeString(shortRubles(dash.MonthSpent)),
			html.EscapeString(shortRubles(dash.MonthBase)),
			daysLeftLabel(dash.DaysLeft),
		))
	} else {
		lines = append(lines, textDashboardHintNoBase)
	}
	if len(dash.Limits) > 0 {
		lines = append(lines, "")
		limitCount := min(3, len(dash.Limits))
		for _, lim := range dash.Limits[:limitCount] {
			badge := "•"
			if lim.Percent >= 100 {
				badge = "🚨"
			} else if lim.Percent >= 80 {
				badge = "⚠️"
			}
			lines = append(lines, fmt.Sprintf("%s <b>%s:</b> %s / %s (%d%%)",
				badge,
				html.EscapeString(capitalizeFirst(string(lim.Category))),
				html.EscapeString(shortRubles(lim.Spent)),
				html.EscapeString(shortRubles(lim.Limit)),
				lim.Percent,
			))
		}
	}
	if len(dash.QuickExpenses) > 0 {
		lines = append(lines, "", textDashboardQuickPrompt)
	}
	return strings.Join(lines, "\n")
}

func textProgressBar(pct int) string {
	filled := max(0, min(10, (pct+5)/10))
	return "[" + strings.Repeat("█", filled) + strings.Repeat("░", 10-filled) + "]"
}

func daysLeftLabel(days int) string {
	mod10, mod100 := days%10, days%100
	switch {
	case mod10 == 1 && mod100 != 11:
		return fmt.Sprintf(textDashboardDaysLeftOne, days)
	case mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14):
		return fmt.Sprintf(textDashboardDaysLeftFew, days)
	default:
		return fmt.Sprintf(textDashboardDaysLeftMany, days)
	}
}

func capitalizeFirst(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError || size == 0 {
		return s
	}
	return strings.ToUpper(string(r)) + s[size:]
}

func dashboardChatData(dash domain.DailyDashboard, toast string) (string, error) {
	payload := widgetDashboardPayload{
		Toast: truncateRunes(toast, 36),
	}
	if dash.HasBudgetBase {
		payload.HasBase = true
		payload.Title = textDashboardWidgetTitleBase
		payload.Main = shortRubles(dash.CanSpendToday)
		payload.Sub = fmt.Sprintf(textDashboardWidgetSubBase, shortRubles(dash.MonthSpent), shortRubles(dash.MonthBase), dash.MonthPercent)
		payload.Percent = dash.MonthPercent
	} else {
		payload.Title = textDashboardWidgetTitleDay
		payload.Main = shortRubles(dash.TodaySpent)
		payload.Sub = fmt.Sprintf(textDashboardWidgetSubDay, shortRubles(dash.MonthSpent))
	}
	limitCount := min(3, len(dash.Limits))
	for _, lim := range dash.Limits[:limitCount] {
		payload.Limits = append(payload.Limits, [3]any{
			truncateRunes(capitalizeFirst(string(lim.Category)), 28),
			lim.Percent,
			fmt.Sprintf("%s / %s (%d%%)", shortRubles(lim.Spent), shortRubles(lim.Limit), lim.Percent),
		})
	}
	for _, q := range dash.QuickExpenses {
		payload.Quick = append(payload.Quick, [2]string{truncateRunes(q.Label, 28), budget.QuickExpenseKey(q)})
	}
	for {
		raw, err := json.Marshal(payload)
		if err != nil {
			return "", err
		}
		if len(raw) <= maxWidgetChatData {
			return string(raw), nil
		}
		if len(payload.Limits) > 0 {
			payload.Limits = payload.Limits[:len(payload.Limits)-1]
			continue
		}
		if len(payload.Quick) > 0 {
			payload.Quick = payload.Quick[:len(payload.Quick)-1]
			continue
		}
		payload.Toast = ""
		payload.Sub = ""
		raw, err = json.Marshal(payload)
		if err != nil {
			return "", err
		}
		if len(raw) > maxWidgetChatData {
			return "", fmt.Errorf("размер chat_data панели %d превышает %d байт", len(raw), maxWidgetChatData)
		}
		return string(raw), nil
	}
}

func (h *Handler) dashboardKeyboard(dash domain.DailyDashboard) models.InlineKeyboardMarkup {
	var rows [][]models.InlineKeyboardButton
	for i := 0; i < len(dash.QuickExpenses); i += 2 {
		row := []models.InlineKeyboardButton{{
			Text:         "⚡ " + dash.QuickExpenses[i].Label,
			CallbackData: quickSpendPrefix + budget.QuickExpenseKey(dash.QuickExpenses[i]),
		}}
		if i+1 < len(dash.QuickExpenses) {
			row = append(row, models.InlineKeyboardButton{
				Text:         "⚡ " + dash.QuickExpenses[i+1].Label,
				CallbackData: quickSpendPrefix + budget.QuickExpenseKey(dash.QuickExpenses[i+1]),
			})
		}
		rows = append(rows, row)
	}
	var bottom []models.InlineKeyboardButton
	if app := h.panelApp(); app != "" {
		bottom = append(bottom, models.InlineKeyboardButton{
			Text:   textPanelButton,
			WebApp: &models.WebAppInfo{URL: app},
		})
	}
	bottom = append(bottom, models.InlineKeyboardButton{
		Text:         buttonDashboardRefresh,
		CallbackData: quickSpendRefreshData,
	})
	rows = append(rows, bottom)
	return models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func (h *Handler) activeCreditMonthly(ctx context.Context, userID int64) domain.Money {
	if h.credits == nil {
		return 0
	}
	list, err := h.credits.List(ctx, userID, true)
	if err != nil {
		h.logger.Warn("не удалось загрузить кредиты для панели", "user_id", userID, "error", err)
		return 0
	}
	var total domain.Money
	for _, c := range list {
		if c.Active {
			total += c.Amount
		}
	}
	return total
}

func (h *Handler) buildDashboard(ctx context.Context, userID int64) (domain.DailyDashboard, error) {
	return h.service.DailyDashboard(ctx, userID, h.activeCreditMonthly(ctx, userID))
}

func (h *Handler) syncDashboard(ctx context.Context, b *bot.Bot, chatID, userID int64, pinIfNew bool) {
	if h.widgets == nil || h.service == nil || b == nil || chatID != userID || userID <= 0 {
		return
	}
	settings, err := h.widgets.Settings(ctx, userID)
	if err != nil {
		h.logger.Warn("не удалось загрузить настройки виджета", "user_id", userID, "error", err)
		return
	}
	if !pinIfNew && settings.DashboardMessageID <= 0 {
		return
	}
	if !settings.Enabled && settings.DashboardMessageID <= 0 {
		return
	}
	dash, err := h.buildDashboard(ctx, userID)
	if err != nil {
		h.logger.Warn("не удалось собрать дневную панель", "user_id", userID, "error", err)
		return
	}
	caption := dashboardCaption(dash)
	text := formatDashboardText(dash)
	keyboard := h.dashboardKeyboard(dash)
	chatData, err := dashboardChatData(dash, "")
	if err != nil {
		h.logger.Warn("не удалось подготовить данные виджета", "user_id", userID, "error", err)
		return
	}

	if settings.Enabled {
		if settings.DashboardMessageID > 0 && settings.DashboardIsWidget {
			err := h.editMessageWidgetData(ctx, b, chatID, settings.DashboardMessageID, chatData)
			if err == nil || isNotModifiedError(err) {
				_, _ = b.EditMessageCaption(ctx, &bot.EditMessageCaptionParams{
					ChatID:      chatID,
					MessageID:   settings.DashboardMessageID,
					Caption:     caption,
					ReplyMarkup: keyboard,
				})
				return
			}
			if !pinIfNew {
				if isMessageGoneError(err) {
					_ = h.widgets.SaveDashboard(ctx, userID, 0, false)
				}
				return
			}
		}
		if settings.DashboardMessageID > 0 && !settings.DashboardIsWidget {
			if !pinIfNew {
				_, err := b.EditMessageText(ctx, &bot.EditMessageTextParams{
					ChatID:      chatID,
					MessageID:   settings.DashboardMessageID,
					Text:        text,
					ParseMode:   models.ParseModeHTML,
					ReplyMarkup: keyboard,
				})
				if err != nil && isMessageGoneError(err) {
					_ = h.widgets.SaveDashboard(ctx, userID, 0, false)
				}
				return
			}
			_, _ = b.UnpinChatMessage(ctx, &bot.UnpinChatMessageParams{ChatID: chatID, MessageID: settings.DashboardMessageID})
		}
		msgID, err := h.sendWidget(ctx, b, sendWidgetParams{
			ChatID:              chatID,
			HTML:                dashboardWidgetHTML,
			ChatData:            chatData,
			Caption:             caption,
			AllowQueries:        true,
			DisableNotification: true,
			ReplyMarkup:         keyboard,
		})
		if err == nil && msgID > 0 {
			if err := h.widgets.RecordSent(ctx, userID, msgID); err != nil {
				h.logger.Warn("не удалось отметить отправку виджета", "user_id", userID, "error", err)
			}
			if err := h.widgets.SaveDashboard(ctx, userID, msgID, true); err != nil {
				h.logger.Warn("не удалось сохранить номер виджета", "user_id", userID, "error", err)
			}
			h.recordWidgetEvent(ctx, domain.WidgetEventDashboardSent)
			if _, err := b.PinChatMessage(ctx, &bot.PinChatMessageParams{ChatID: chatID, MessageID: msgID, DisableNotification: true}); err != nil {
				h.logger.Warn("не удалось закрепить виджет", "user_id", userID, "error", err)
			}
			return
		}
		h.logger.Warn("не удалось отправить виджет, переключаю на текст", "user_id", userID, "error", err)
	}

	if settings.DashboardMessageID > 0 && !settings.DashboardIsWidget {
		_, err := b.EditMessageText(ctx, &bot.EditMessageTextParams{
			ChatID:      chatID,
			MessageID:   settings.DashboardMessageID,
			Text:        text,
			ParseMode:   models.ParseModeHTML,
			ReplyMarkup: keyboard,
		})
		if err == nil || isNotModifiedError(err) {
			return
		}
		if !pinIfNew {
			if isMessageGoneError(err) {
				_ = h.widgets.SaveDashboard(ctx, userID, 0, false)
			}
			return
		}
	}
	if settings.DashboardMessageID > 0 && settings.DashboardIsWidget {
		_, _ = b.UnpinChatMessage(ctx, &bot.UnpinChatMessageParams{ChatID: chatID, MessageID: settings.DashboardMessageID})
	}
	sent, err := b.SendMessage(ctx, &bot.SendMessageParams{
		ChatID:              chatID,
		Text:                text,
		ParseMode:           models.ParseModeHTML,
		DisableNotification: true,
		ReplyMarkup:         keyboard,
	})
	if err != nil || sent == nil {
		h.logger.Warn("не удалось отправить дневную панель", "user_id", userID, "error", err)
		return
	}
	if err := h.widgets.SaveDashboard(ctx, userID, sent.ID, false); err != nil {
		h.logger.Warn("не удалось сохранить номер дневной панели", "user_id", userID, "error", err)
	}
	if _, err := b.PinChatMessage(ctx, &bot.PinChatMessageParams{ChatID: chatID, MessageID: sent.ID, DisableNotification: true}); err != nil {
		h.logger.Warn("не удалось закрепить дневную панель", "user_id", userID, "error", err)
	}
	if settings.DashboardIsWidget || settings.Enabled {
		h.recordWidgetEvent(ctx, domain.WidgetEventTextFallback)
	}
}

func (h *Handler) handleWidgetQuery(ctx context.Context, b *bot.Bot, q *WidgetQuery) {
	if q == nil || q.ID == "" {
		return
	}
	requestCtx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	userID := q.From.ID
	if userID <= 0 || h.service == nil {
		_ = h.answerWidgetQuery(requestCtx, b, q.ID, "")
		return
	}
	if key, ok := strings.CutPrefix(q.Data, quickSpendWidgetPrefix); ok {
		h.handleWidgetQuickSpend(requestCtx, b, q, key, true)
		return
	}
	h.confirmWidgetSeen(requestCtx, q)
	if q.Data == expenseWidgetSeenQuery {
		_ = h.answerWidgetQuery(requestCtx, b, q.ID, "")
		h.recordWidgetEvent(requestCtx, domain.WidgetEventExpenseSeen)
		return
	}
	if q.Data == widgetSeenQuery {
		defer h.recordWidgetEvent(requestCtx, domain.WidgetEventDashboardSeen)
	}
	if strings.HasPrefix(q.Data, expenseWidgetCatPrefix) {
		h.handleExpenseWidgetCategoryQuery(requestCtx, b, q)
		return
	}
	if strings.HasPrefix(q.Data, expenseWidgetLegacyCat) {
		h.answerDashboardWidgetQuery(requestCtx, b, q, widgetErrorPayload(textExpenseWidgetLegacyCat))
		return
	}
	if strings.HasPrefix(q.Data, "eu:") {
		h.answerDashboardWidgetQuery(requestCtx, b, q, widgetErrorPayload(textExpenseWidgetLegacyUndo))
		return
	}
	if strings.HasPrefix(q.Data, expenseWidgetUndoPrefix) {
		h.handleExpenseWidgetUndoQuery(requestCtx, b, q)
		return
	}
	if key, ok := strings.CutPrefix(q.Data, quickSpendPrefix); ok && q.Data != quickSpendRefreshData {
		h.handleWidgetQuickSpend(requestCtx, b, q, key, false)
		return
	}
	failData := ""
	if q.Data != widgetSeenQuery {
		failData = widgetErrorPayload(textWidgetActionFailed)
	}
	dash, err := h.buildDashboard(requestCtx, userID)
	if err != nil {
		h.answerDashboardWidgetQuery(requestCtx, b, q, failData)
		return
	}
	chatData, err := dashboardChatData(dash, "")
	if err != nil {
		h.answerDashboardWidgetQuery(requestCtx, b, q, failData)
		return
	}
	h.answerDashboardWidgetQuery(requestCtx, b, q, chatData)
	if q.Data != widgetSeenQuery {
		h.updateDashboardWidget(requestCtx, b, q, dash)
	}
}

func (h *Handler) confirmWidgetSeen(ctx context.Context, q *WidgetQuery) {
	if h.widgets != nil && q.MessageID > 0 {
		if err := h.widgets.ConfirmSeen(ctx, q.From.ID, q.MessageID); err != nil {
			h.logger.Warn("не удалось подтвердить показ виджета", "user_id", q.From.ID, "error", err)
		}
	}
}

func (h *Handler) answerDashboardWidgetQuery(ctx context.Context, b *bot.Bot, q *WidgetQuery, data string) {
	answerCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := h.answerWidgetQuery(answerCtx, b, q.ID, data); err != nil {
		h.logger.Warn("не удалось ответить на запрос виджета", "user_id", q.From.ID, "error", withoutURL(err))
	}
}

func (h *Handler) handleWidgetQuickSpend(ctx context.Context, b *bot.Bot, q *WidgetQuery, key string, compactAnswer bool) {
	userID := q.From.ID
	expense, chosen, err := h.service.QuickSpend(ctx, userID, key)
	response := ""
	switch {
	case errors.Is(err, domain.ErrDuplicate):
		response = widgetErrorPayload(textQuickSpendDuplicate)
	case errors.Is(err, domain.ErrNotFound):
		message := textQuickSpendChanged
		if _, err := strconv.Atoi(key); err == nil && !compactAnswer {
			message = textQuickSpendLegacyWidget
		}
		response = widgetErrorPayload(message)
	case err != nil:
		h.logger.Warn("не удалось записать быструю трату из виджета", "user_id", userID, "error", err)
		response = widgetErrorPayload(textWidgetActionFailed)
	case compactAnswer:
		data, marshalErr := json.Marshal(struct {
			Toast string `json:"ok"`
		}{Toast: truncateRunes("✓ "+chosen.Label, 36)})
		if marshalErr != nil {
			h.logger.Warn("не удалось подготовить ответ о быстрой трате", "error", marshalErr)
		}
		response = string(data)
	}
	if compactAnswer || err != nil {
		h.answerDashboardWidgetQuery(ctx, b, q, response)
	}
	if compactAnswer {
		h.confirmWidgetSeen(ctx, q)
	}
	if err != nil {
		if errors.Is(err, domain.ErrDuplicate) {
			h.offerQuickRepeat(ctx, b, userID, key, chosen.Label)
		}
		if errors.Is(err, domain.ErrNotFound) {
			h.syncDashboard(ctx, b, userID, userID, false)
		}
		return
	}
	defer h.recordWidgetEvent(ctx, domain.WidgetEventWidgetQuick)

	reply := fmt.Sprintf(textQuickSpendRecorded, chosen.Label, chosen.Category)
	if compactAnswer {
		h.sendEntryReply(ctx, b, userID, reply, []int64{expense.ID}, nil)
	}
	panelCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	dash, dashboardErr := h.buildDashboard(panelCtx, userID)
	if !compactAnswer {
		data := widgetErrorPayload(textQuickSpendSavedWithoutPanel)
		if dashboardErr == nil {
			if payload, err := dashboardChatData(dash, "✓ "+chosen.Label); err == nil {
				data = payload
			}
		}
		h.answerDashboardWidgetQuery(ctx, b, q, data)
		h.sendEntryReply(ctx, b, userID, reply, []int64{expense.ID}, nil)
	}
	if dashboardErr != nil {
		h.logger.Warn("не удалось обновить панель после быстрой траты", "user_id", userID, "error", dashboardErr)
		return
	}
	h.updateDashboardWidget(panelCtx, b, q, dash)
}

func (h *Handler) updateDashboardWidget(ctx context.Context, b *bot.Bot, q *WidgetQuery, dash domain.DailyDashboard) {
	userID := q.From.ID
	msgID := q.MessageID
	if msgID <= 0 && h.widgets != nil {
		if settings, err := h.widgets.Settings(ctx, userID); err == nil {
			msgID = settings.DashboardMessageID
		}
	}
	if msgID <= 0 {
		return
	}
	data, err := dashboardChatData(dash, "")
	if err != nil {
		h.logger.Warn("не удалось подготовить состояние дневной панели", "user_id", userID, "error", err)
	} else if err := h.editMessageWidgetData(ctx, b, userID, msgID, data); err != nil && !isNotModifiedError(err) {
		h.logger.Warn("не удалось обновить состояние дневной панели", "user_id", userID, "error", withoutURL(err))
	}
	if _, err := b.EditMessageCaption(ctx, &bot.EditMessageCaptionParams{
		ChatID:      userID,
		MessageID:   msgID,
		Caption:     dashboardCaption(dash),
		ReplyMarkup: h.dashboardKeyboard(dash),
	}); err != nil && !isNotModifiedError(err) {
		h.logger.Warn("не удалось обновить подпись дневной панели", "user_id", userID, "error", withoutURL(err))
	}
}

func (h *Handler) handleDashboardCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) bool {
	if !strings.HasPrefix(q.Data, quickSpendPrefix) {
		return false
	}
	message := q.Message.Message
	if h.service == nil || message == nil || message.Chat.Type != models.ChatTypePrivate || message.Chat.ID != q.From.ID {
		h.answer(ctx, b, q.ID, "", false)
		return true
	}
	requestCtx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	if q.Data == quickSpendRefreshData {
		h.answer(requestCtx, b, q.ID, textDashboardRefreshed, false)
		h.syncDashboard(requestCtx, b, q.From.ID, q.From.ID, false)
		return true
	}
	key := strings.TrimPrefix(q.Data, quickSpendPrefix)
	if key == "" {
		h.answer(requestCtx, b, q.ID, textInvalidButton, true)
		return true
	}
	var expense domain.Expense
	var chosen domain.QuickExpense
	var err error
	if token, repeat := strings.CutPrefix(q.Data, quickRepeatPrefix); repeat {
		key = h.takeQuickRepeat(q.From.ID, token)
		if key == "" {
			h.answer(requestCtx, b, q.ID, textQuickRepeatExpired, true)
			return true
		}
		expense, chosen, err = h.service.RepeatQuickSpend(requestCtx, q.From.ID, key)
	} else {
		expense, chosen, err = h.service.QuickSpend(requestCtx, q.From.ID, key)
	}
	switch {
	case errors.Is(err, domain.ErrDuplicate):
		h.answer(requestCtx, b, q.ID, textQuickSpendDuplicate, false)
		h.offerQuickRepeat(requestCtx, b, q.From.ID, key, chosen.Label)
		return true
	case errors.Is(err, domain.ErrNotFound):
		h.answer(requestCtx, b, q.ID, textQuickSpendChanged, false)
		h.syncDashboard(requestCtx, b, q.From.ID, q.From.ID, false)
		return true
	case err != nil:
		h.logger.Warn("не удалось записать быструю трату по кнопке", "user_id", q.From.ID, "error", err)
		h.answer(requestCtx, b, q.ID, textQuickSpendFailed, true)
		return true
	}
	h.answer(requestCtx, b, q.ID, "✓ "+chosen.Label, false)
	defer h.recordWidgetEvent(requestCtx, domain.WidgetEventButtonQuick)
	h.sendEntryReply(requestCtx, b, q.From.ID, fmt.Sprintf(textQuickSpendRecorded, chosen.Label, chosen.Category), []int64{expense.ID}, nil)
	h.syncDashboard(requestCtx, b, q.From.ID, q.From.ID, false)
	return true
}

type quickRepeat struct {
	token, key string
	until      time.Time
}

func (h *Handler) offerQuickRepeat(ctx context.Context, b *bot.Bot, userID int64, key, label string) {
	var random [12]byte
	if _, err := rand.Read(random[:]); err != nil {
		h.logger.Warn("не удалось подготовить подтверждение повтора", "error", err)
		return
	}
	token := hex.EncodeToString(random[:])
	now := time.Now()
	h.quickRepeatMu.Lock()
	if h.quickRepeats == nil {
		h.quickRepeats = make(map[int64]quickRepeat)
	}
	for user, pending := range h.quickRepeats {
		if !now.Before(pending.until) {
			delete(h.quickRepeats, user)
		}
	}
	h.quickRepeats[userID] = quickRepeat{token, key, now.Add(budget.DuplicateWindow)}
	h.quickRepeatMu.Unlock()
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{
		ChatID: userID,
		Text:   fmt.Sprintf(textQuickRepeatAsk, label),
		ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{
			{Text: buttonQuickRepeat, CallbackData: quickRepeatPrefix + token},
		}}},
	}); err != nil {
		h.logger.Warn("не удалось предложить повтор быстрой траты", "error", err)
	}
}

func (h *Handler) takeQuickRepeat(userID int64, token string) string {
	h.quickRepeatMu.Lock()
	defer h.quickRepeatMu.Unlock()
	pending, ok := h.quickRepeats[userID]
	if !ok || pending.token != token || !time.Now().Before(pending.until) {
		return ""
	}
	delete(h.quickRepeats, userID)
	return pending.key
}

type sendWidgetParams struct {
	ChatID              int64
	HTML                string
	PublicData          string
	ChatData            string
	Caption             string
	AllowQueries        bool
	DisableNotification bool
	ReplyMarkup         any
}

func (h *Handler) sendWidget(ctx context.Context, b *bot.Bot, p sendWidgetParams) (int, error) {
	fields := map[string]string{
		"chat_id": strconv.FormatInt(p.ChatID, 10),
		"html":    p.HTML,
	}
	if p.PublicData != "" {
		fields["public_data"] = p.PublicData
	}
	if p.ChatData != "" {
		fields["chat_data"] = p.ChatData
	}
	if p.Caption != "" {
		fields["caption"] = p.Caption
	}
	if p.AllowQueries {
		fields["allow_queries"] = "true"
	}
	if p.DisableNotification {
		fields["disable_notification"] = "true"
	}
	if p.ReplyMarkup != nil {
		raw, err := json.Marshal(p.ReplyMarkup)
		if err != nil {
			return 0, err
		}
		fields["reply_markup"] = string(raw)
	}
	var msg models.Message
	if err := callBotMultipart(ctx, b, "sendWidget", fields, &msg); err != nil {
		return 0, err
	}
	return msg.ID, nil
}

func (h *Handler) editMessageWidgetData(ctx context.Context, b *bot.Bot, chatID int64, messageID int, chatData string) error {
	fields := map[string]string{
		"chat_id":    strconv.FormatInt(chatID, 10),
		"message_id": strconv.Itoa(messageID),
		"chat_data":  chatData,
	}
	var ok bool
	return callBotMultipart(ctx, b, "editMessageWidgetData", fields, &ok)
}

func (h *Handler) answerWidgetQuery(ctx context.Context, b *bot.Bot, queryID, data string) error {
	fields := map[string]string{
		"widget_query_id": queryID,
	}
	if data != "" {
		fields["data"] = data
	}
	var ok bool
	return callBotMultipart(ctx, b, "answerWidgetQuery", fields, &ok)
}

var widgetHTTPClient = &http.Client{Timeout: 30 * time.Second}

func botBaseURL(b *bot.Bot) string {
	if b == nil {
		return "https://api.telegram.org"
	}
	val := reflect.ValueOf(b)
	if val.Kind() == reflect.Ptr && !val.IsNil() {
		elem := val.Elem()
		if elem.Kind() == reflect.Struct {
			field := elem.FieldByName("url")
			if field.IsValid() && field.Kind() == reflect.String && field.String() != "" {
				return field.String()
			}
		}
	}
	return "https://api.telegram.org"
}

func callBotMultipart(ctx context.Context, b *bot.Bot, method string, fields map[string]string, dest any) error {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for k, v := range fields {
		if err := writer.WriteField(k, v); err != nil {
			return err
		}
	}
	if err := writer.Close(); err != nil {
		return err
	}
	endpoint := strings.TrimRight(botBaseURL(b), "/") + "/bot" + b.Token() + "/" + method
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	resp, err := widgetHTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	var envelope struct {
		OK          bool            `json:"ok"`
		Result      json.RawMessage `json:"result"`
		Description string          `json:"description"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return err
	}
	if !envelope.OK {
		if envelope.Description != "" {
			return fmt.Errorf("%s", envelope.Description)
		}
		return fmt.Errorf("telegram %s error %d", method, resp.StatusCode)
	}
	if dest != nil && len(envelope.Result) > 0 {
		return json.Unmarshal(envelope.Result, dest)
	}
	return nil
}

func isNotModifiedError(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "message is not modified")
}

func isMessageGoneError(err error) bool {
	if err == nil {
		return false
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "message to edit not found") || strings.Contains(lower, "message_id_invalid")
}
