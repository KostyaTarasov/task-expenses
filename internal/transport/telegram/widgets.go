package telegram

import (
	"context"
	"fmt"
	"html"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/widget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const (
	widgetShowCallback   = "wg:show"
	widgetRetryCallback  = "wg:retry"
	widgetGlobalCallback = "wg:all:"
)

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
	lang := h.language(ctx, q.From.ID)
	message := q.Message.Message
	if h.widgets == nil || !h.auth.IsAdmin(q.From.ID) || message == nil || message.Chat.Type != models.ChatTypePrivate || message.Chat.ID != q.From.ID {
		h.answer(ctx, b, q.ID, langText(textWidgetAdminOnly, textWidgetAdminOnlyEN, lang), true)
		return true
	}
	settings, err := h.widgets.Settings(ctx, q.From.ID)
	if err != nil {
		h.logger.Warn("не удалось загрузить режим карточек", "user_id", q.From.ID, "error", err)
		h.answer(ctx, b, q.ID, langText(textWidgetLoadFailed, textWidgetLoadFailedEN, lang), true)
		return true
	}
	if q.Data == widgetShowCallback {
		h.answer(ctx, b, q.ID, "", false)
		h.sendWidgetSettings(ctx, b, q.From.ID, settings, lang)
		return true
	}
	answerText := ""
	switch {
	case q.Data == widgetRetryCallback:
		h.widgets.ClearAPIPause()
		answerText = langText(textWidgetRetryCleared, textWidgetRetryClearedEN, lang)
	case strings.HasPrefix(q.Data, widgetGlobalCallback):
		target := domain.WidgetMode(strings.TrimPrefix(q.Data, widgetGlobalCallback))
		if target == settings.GlobalMode {
			h.answer(ctx, b, q.ID, langText(textWidgetModeSame, textWidgetModeSameEN, lang), false)
			return true
		}
		if err := h.widgets.SetGlobalMode(ctx, target); err != nil {
			h.logger.Warn("не удалось сменить общий режим карточек", "user_id", q.From.ID, "mode", target, "error", err)
			h.answer(ctx, b, q.ID, langText(textWidgetSaveFailed, textWidgetSaveFailedEN, lang), true)
			return true
		}
	default:
		if domain.WidgetMode(action) == settings.Mode {
			h.answer(ctx, b, q.ID, langText(textWidgetModeSame, textWidgetModeSameEN, lang), false)
			return true
		}
		if err := h.widgets.SetMode(ctx, q.From.ID, domain.WidgetMode(action)); err != nil {
			h.logger.Warn("не удалось сменить режим карточек", "user_id", q.From.ID, "mode", action, "error", err)
			h.answer(ctx, b, q.ID, langText(textWidgetSaveFailed, textWidgetSaveFailedEN, lang), true)
			return true
		}
	}
	if settings, err = h.widgets.Settings(ctx, q.From.ID); err != nil {
		h.logger.Warn("не удалось загрузить режим карточек", "user_id", q.From.ID, "error", err)
		h.answer(ctx, b, q.ID, langText(textWidgetSavedReopen, textWidgetSavedReopenEN, lang), false)
		return true
	}
	h.answer(ctx, b, q.ID, answerText, false)
	params := &bot.EditMessageTextParams{ChatID: q.From.ID, MessageID: message.ID, Text: widgetSettingsText(settings, lang), ParseMode: models.ParseModeHTML, ReplyMarkup: widgetModeButtons(settings, lang)}
	if _, err := b.EditMessageText(ctx, params); err != nil {
		h.logger.Warn("не удалось обновить режим карточек", "user_id", q.From.ID, "error", err)
	}
	return true
}

func (h *Handler) sendWidgetSettings(ctx context.Context, b *bot.Bot, userID int64, settings domain.WidgetSettings, lang string) {
	params := &bot.SendMessageParams{ChatID: userID, Text: widgetSettingsText(settings, lang), ParseMode: models.ParseModeHTML, ReplyMarkup: widgetModeButtons(settings, lang)}
	if _, err := b.SendMessage(ctx, params); err != nil {
		h.logger.Error("не удалось показать режим карточек", "user_id", userID, "error", err)
	}
}

func widgetSettingsText(settings domain.WidgetSettings, lang string) string {
	globalMode := map[domain.WidgetMode]string{
		domain.WidgetModeAuto: langText(textWidgetGlobalAuto, textWidgetGlobalAutoEN, lang),
		domain.WidgetModeOn:   langText(textWidgetGlobalOn, textWidgetGlobalOnEN, lang),
		domain.WidgetModeOff:  langText(textWidgetGlobalOff, textWidgetGlobalOffEN, lang),
	}[settings.GlobalMode]
	mode := map[domain.WidgetMode]string{
		domain.WidgetModeAuto: langText(textWidgetModeAuto, textWidgetModeAutoEN, lang),
		domain.WidgetModeOn:   langText(textWidgetModeOn, textWidgetModeOnEN, lang),
		domain.WidgetModeOff:  langText(textWidgetModeOff, textWidgetModeOffEN, lang),
	}[settings.Mode]
	current := langText(textWidgetCurrentText, textWidgetCurrentTextEN, lang)
	if settings.Enabled {
		current = langText(textWidgetCurrentCards, textWidgetCurrentCardsEN, lang)
	}
	client := langText(textWidgetClientNever, textWidgetClientNeverEN, lang)
	if !settings.SeenAt.IsZero() {
		client = fmt.Sprintf("%s · %s · %s", settings.TelegramVersion, settings.TelegramPlatform, settings.SeenAt.Format("02.01.2006 15:04"))
	}
	text := fmt.Sprintf(langText(textWidgetSettingsHeader, textWidgetSettingsHeaderEN, lang), globalMode, mode, current, client, widget.MinTelegramVersion)
	if settings.SwitchedOff {
		text += langText(textWidgetSwitchedOff, textWidgetSwitchedOffEN, lang)
	}
	if !settings.APIBlockedUntil.IsZero() {
		reason := truncateRunes(settings.APIBlockReason, 64)
		if reason == "" {
			reason = "INPUT_MEDIA_WIDGET_NOT_ALLOWED"
		}
		text += fmt.Sprintf(langText(textWidgetAPIBlocked, textWidgetAPIBlockedEN, lang), html.EscapeString(reason), settings.APIBlockedUntil.Format("02.01 15:04"))
	}
	if settings.GlobalMode == domain.WidgetModeAuto && settings.Mode == domain.WidgetModeAuto && settings.UnseenFallback {
		text += langText(textWidgetUnseenFallback, textWidgetUnseenFallbackEN, lang)
	}
	return text
}

func widgetModeRow(current domain.WidgetMode, prefix string, labels [3]string) []models.InlineKeyboardButton {
	row := make([]models.InlineKeyboardButton, 0, 3)
	modes := [3]domain.WidgetMode{domain.WidgetModeAuto, domain.WidgetModeOn, domain.WidgetModeOff}
	for i, mode := range modes {
		label := labels[i]
		if mode == current {
			label = "✓ " + label
		}
		row = append(row, models.InlineKeyboardButton{Text: label, CallbackData: prefix + string(mode)})
	}
	return row
}

func widgetModeButtons(settings domain.WidgetSettings, lang string) models.InlineKeyboardMarkup {
	rows := [][]models.InlineKeyboardButton{
		widgetModeRow(settings.Mode, "wg:", [3]string{langText(buttonWidgetModeAuto, buttonWidgetModeAutoEN, lang), langText(buttonWidgetModeOn, buttonWidgetModeOnEN, lang), langText(buttonWidgetModeOff, buttonWidgetModeOffEN, lang)}),
		widgetModeRow(settings.GlobalMode, widgetGlobalCallback, [3]string{langText(buttonWidgetGlobalAuto, buttonWidgetGlobalAutoEN, lang), langText(buttonWidgetGlobalOn, buttonWidgetGlobalOnEN, lang), langText(buttonWidgetGlobalOff, buttonWidgetGlobalOffEN, lang)}),
	}
	if !settings.APIBlockedUntil.IsZero() {
		rows = append(rows, []models.InlineKeyboardButton{{Text: langText(buttonWidgetRetry, buttonWidgetRetryEN, lang), CallbackData: widgetRetryCallback}})
	}
	return models.InlineKeyboardMarkup{InlineKeyboard: rows}
}
