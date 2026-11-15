package telegram

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

//go:embed monthly_highlights_widget.html
var monthlyHighlightsWidgetHTML string

const monthlyHighlightsTextCallback = "month:text"

type monthlyHighlightsCard struct {
	Month  string                   `json:"month"`
	Slides []monthlyHighlightsSlide `json:"slides"`
}

type monthlyHighlightsSlide struct {
	Label   string   `json:"label"`
	Value   string   `json:"value"`
	Details []string `json:"details"`
	Share   *int     `json:"share,omitempty"`
}

func makeMonthlyHighlightsCard(report domain.MonthlyHighlights) monthlyHighlightsCard {
	card := monthlyHighlightsCard{Month: fmt.Sprintf("%s %d", capitalizeFirst(months[report.Month.Month()-1]), report.Month.Year())}
	if report.Expense == 0 && report.Income == 0 {
		return card
	}
	card.Slides = []monthlyHighlightsSlide{{
		Label: textMonthlyHighlightsBalance,
		Value: shortRubles(report.Income - report.Expense),
		Details: []string{
			fmt.Sprintf(textMonthlyHighlightsIncome, shortRubles(report.Income)),
			fmt.Sprintf(textMonthlyHighlightsExpense, shortRubles(report.Expense)),
		},
	}}
	if report.Expense == 0 {
		return card
	}
	share := fmt.Sprintf("%d%%", report.TopShare)
	if report.TopShare == 0 {
		share = textMonthlyHighlightsUnderOne
	}
	card.Slides = append(card.Slides, monthlyHighlightsSlide{
		Label:   textMonthlyHighlightsCategory,
		Value:   capitalizeFirst(report.TopCategory.Category),
		Details: []string{fmt.Sprintf(textMonthlyHighlightsCategoryDetails, shortRubles(report.TopCategory.Amount), share)},
		Share:   &report.TopShare,
	}, monthlyHighlightsSlide{
		Label:   textMonthlyHighlightsPeak,
		Value:   fmt.Sprintf("%d %s", report.PeakDay.Date.Day(), monthsGenitive[report.PeakDay.Date.Month()-1]),
		Details: []string{shortRubles(report.PeakDay.Amount)},
	})
	return card
}

func (card monthlyHighlightsCard) text() string {
	header := fmt.Sprintf(textMonthlyHighlightsTitle, card.Month)
	if len(card.Slides) == 0 {
		return header + "\n\n" + textMonthlyHighlightsEmpty
	}
	lines := []string{header, ""}
	for _, slide := range card.Slides {
		lines = append(lines, slide.Label+" — "+slide.Value, strings.Join(slide.Details, " · "), "")
	}
	return strings.Join(lines[:len(lines)-1], "\n")
}

func (h *Handler) handleMonthlyHighlights(ctx context.Context, b *bot.Bot, m *models.Message) bool {
	args := strings.Fields(m.Text)
	if len(args) == 0 {
		return false
	}
	command, username, _ := strings.Cut(args[0], "@")
	if !strings.EqualFold(command, "/month") || username != "" && !strings.EqualFold(username, h.botUsername) {
		return false
	}
	if m.From.ID <= 0 || m.Chat.ID != m.From.ID || m.Chat.Type != models.ChatTypePrivate {
		return true
	}
	request, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	textOnly := len(args) == 2 && strings.EqualFold(args[1], "text")
	if len(args) > 1 && !textOnly {
		h.send(request, b, m.Chat.ID, textMonthlyHighlightsUsage)
		return true
	}
	h.clearPending(m.From.ID)
	if h.service == nil {
		h.send(request, b, m.Chat.ID, textMonthlyHighlightsFailed)
		return true
	}
	report, err := h.service.MonthlyHighlights(request, m.From.ID)
	if err != nil {
		h.logger.Error("не удалось собрать итоги месяца", "user_id", m.From.ID, "error", err)
		h.send(request, b, m.Chat.ID, textMonthlyHighlightsFailed)
		return true
	}
	card := makeMonthlyHighlightsCard(report)
	caption := card.text()
	if !textOnly && len(card.Slides) > 0 && h.tryMonthlyHighlightsWidget(request, b, m.Chat.ID, card, caption) {
		return true
	}
	h.send(request, b, m.Chat.ID, caption)
	return true
}

func (h *Handler) tryMonthlyHighlightsWidget(ctx context.Context, b *bot.Bot, chatID int64, card monthlyHighlightsCard, caption string) bool {
	if h.widgets == nil || utf8.RuneCountInString(caption) > 1024 {
		return false
	}
	widgetCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	settings, err := h.widgets.Settings(widgetCtx, chatID)
	if err != nil || !settings.Enabled {
		return false
	}
	data, err := json.Marshal(card)
	if err != nil || len(data) > maxWidgetChatData {
		return false
	}
	_, err = h.sendWidget(widgetCtx, b, sendWidgetParams{
		ChatID: chatID, HTML: monthlyHighlightsWidgetHTML, ChatData: string(data), Caption: caption,
		ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{
			{Text: buttonMonthlyHighlightsText, CallbackData: monthlyHighlightsTextCallback},
		}}},
	})
	if err != nil {
		h.logger.Warn("не удалось отправить виджет итогов месяца", "user_id", chatID, "error", withoutURL(err))
		return false
	}
	return true
}

func (h *Handler) handleMonthlyHighlightsCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) bool {
	if q.Data != monthlyHighlightsTextCallback {
		return false
	}
	message := q.Message.Message
	if message == nil || message.Chat.Type != models.ChatTypePrivate || message.Chat.ID != q.From.ID || message.Caption == "" {
		h.answer(ctx, b, q.ID, textMonthlyHighlightsUsage, true)
		return true
	}
	h.answer(ctx, b, q.ID, "", false)
	h.send(ctx, b, message.Chat.ID, message.Caption)
	return true
}
