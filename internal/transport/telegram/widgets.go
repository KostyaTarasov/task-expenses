package telegram

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/widget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const widgetShowCallback = "wg:show"

func (h *Handler) WithWidgets(service *widget.Service) *Handler {
	h.widgets = service
	return h
}

func (h *Handler) recordWidgetEvent(ctx context.Context, event domain.WidgetEvent) {
	if h.widgets == nil {
		return
	}
	eventCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if err := h.widgets.RecordEvent(eventCtx, event); err != nil {
		h.logger.Warn("не удалось записать счётчик виджета", "kind", event, "error", err)
	}
}

func (h *Handler) handleWidgetCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) bool {
	action, ok := strings.CutPrefix(q.Data, "wg:")
	if !ok {
		return false
	}
	message := q.Message.Message
	if h.widgets == nil || !h.auth.IsAdmin(q.From.ID) || message == nil || message.Chat.Type != models.ChatTypePrivate || message.Chat.ID != q.From.ID {
		h.answer(ctx, b, q.ID, "Доступно только администратору в личном чате.", true)
		return true
	}
	settings, err := h.widgets.Settings(ctx, q.From.ID)
	if err != nil {
		h.logger.Warn("не удалось загрузить режим карточек", "user_id", q.From.ID, "error", err)
		h.answer(ctx, b, q.ID, "Не удалось загрузить режим карточек, попробуй ещё раз.", true)
		return true
	}
	if q.Data == widgetShowCallback {
		h.answer(ctx, b, q.ID, "", false)
		params := &bot.SendMessageParams{ChatID: q.From.ID, Text: widgetSettingsText(settings), ParseMode: models.ParseModeHTML, ReplyMarkup: widgetModeButtons(settings.Mode)}
		if _, err := b.SendMessage(ctx, params); err != nil {
			h.logger.Error("не удалось показать режим карточек", "user_id", q.From.ID, "error", err)
		}
		return true
	}
	if domain.WidgetMode(action) == settings.Mode {
		h.answer(ctx, b, q.ID, "Этот режим уже выбран.", false)
		return true
	}
	if err := h.widgets.SetMode(ctx, q.From.ID, domain.WidgetMode(action)); err != nil {
		h.logger.Warn("не удалось сменить режим карточек", "user_id", q.From.ID, "mode", action, "error", err)
		h.answer(ctx, b, q.ID, "Не удалось сменить режим карточек, попробуй ещё раз.", true)
		return true
	}
	if settings, err = h.widgets.Settings(ctx, q.From.ID); err != nil {
		h.logger.Warn("не удалось загрузить режим карточек", "user_id", q.From.ID, "error", err)
		h.answer(ctx, b, q.ID, "Режим сохранён, открой его заново.", false)
		return true
	}
	h.answer(ctx, b, q.ID, "", false)
	params := &bot.EditMessageTextParams{ChatID: q.From.ID, MessageID: message.ID, Text: widgetSettingsText(settings), ParseMode: models.ParseModeHTML, ReplyMarkup: widgetModeButtons(settings.Mode)}
	if _, err := b.EditMessageText(ctx, params); err != nil {
		h.logger.Warn("не удалось обновить режим карточек", "user_id", q.From.ID, "error", err)
	}
	return true
}

func widgetSettingsText(settings domain.WidgetSettings) string {
	mode := map[domain.WidgetMode]string{
		domain.WidgetModeAuto: "авто — по версии Telegram из панели",
		domain.WidgetModeOn:   "всегда карточки",
		domain.WidgetModeOff:  "всегда текст",
	}[settings.Mode]
	current := "текст"
	if settings.Enabled {
		current = "карточки"
	}
	client := "панель в Telegram ещё не открывали"
	if !settings.SeenAt.IsZero() {
		client = fmt.Sprintf("%s · %s · %s", settings.TelegramVersion, settings.TelegramPlatform, settings.SeenAt.Format("02.01.2006 15:04"))
	}
	text := fmt.Sprintf("🧩 <b>Живые карточки</b> · видит только администратор\n\nРежим: <b>%s</b>\nСейчас для тебя: <b>%s</b>\nTelegram из панели: %s\nВ режиме «авто» карточки — с версии %s", mode, current, client, widget.MinTelegramVersion)
	if settings.SwitchedOff {
		text += "\n\n⛔ На сервере включён WIDGETS_DISABLED: все получают текст."
	}
	return text
}

func widgetModeButtons(current domain.WidgetMode) models.InlineKeyboardMarkup {
	row := make([]models.InlineKeyboardButton, 0, 3)
	for _, option := range []struct {
		mode  domain.WidgetMode
		label string
	}{{domain.WidgetModeAuto, "Авто"}, {domain.WidgetModeOn, "Вкл"}, {domain.WidgetModeOff, "Выкл"}} {
		label := option.label
		if option.mode == current {
			label = "✓ " + label
		}
		row = append(row, models.InlineKeyboardButton{Text: label, CallbackData: "wg:" + string(option.mode)})
	}
	return models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{row}}
}
