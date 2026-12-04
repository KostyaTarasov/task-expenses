package telegram

import (
	"context"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const languageCallbackPrefix = "lang:"

func languagePickerKeyboard() models.InlineKeyboardMarkup {
	return models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{
		{Text: buttonLanguageRussian, CallbackData: languageCallbackPrefix + domain.LanguageRussian},
		{Text: buttonLanguageEnglish, CallbackData: languageCallbackPrefix + domain.LanguageEnglish},
	}}}
}

func (h *Handler) sendLanguagePicker(ctx context.Context, b *bot.Bot, chatID int64) {
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: textLanguagePicker, ReplyMarkup: languagePickerKeyboard()}); err != nil {
		h.logger.Error("не удалось отправить выбор языка", "error", err)
	}
}

func (h *Handler) handleLanguageCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) bool {
	if !strings.HasPrefix(q.Data, languageCallbackPrefix) {
		return false
	}
	h.answer(ctx, b, q.ID, "", false)
	lang := strings.TrimPrefix(q.Data, languageCallbackPrefix)
	if !domain.ValidLanguage(lang) {
		return true
	}
	requestCtx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	userID := q.From.ID
	h.setLanguage(requestCtx, userID, lang)
	h.runMenu(requestCtx, b, userID, userID, actionStart)
	h.offerCurrencyMenu(requestCtx, b, userID, userID)
	return true
}
