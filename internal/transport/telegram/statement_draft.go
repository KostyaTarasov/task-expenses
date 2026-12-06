package telegram

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func (h *Handler) prepareBankReview(ctx context.Context, b *bot.Bot, m *models.Message, text string) (string, string, error) {
	lang := h.language(ctx, m.From.ID)
	if m.Chat.Type != models.ChatTypePrivate || m.Chat.ID != m.From.ID || h.panelApp() == "" {
		return langText(textBankDraftPrivate, textBankDraftPrivateEN, lang), "", nil
	}
	draft, err := h.agent.PrepareStatement(ctx, m.From.ID, text, func(wait time.Duration) {
		if wait >= 30*time.Second {
			h.send(ctx, b, m.Chat.ID, fmt.Sprintf(textStatementRetry, formatWait(wait)))
		}
	})
	if err != nil {
		return "", "", err
	}
	if len(draft.Rows) == 0 {
		return langText(textBankDraftEmpty, textBankDraftEmptyEN, lang), "", nil
	}
	storeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
	defer cancel()
	token, err := h.service.SaveStatementDraft(storeCtx, m.From.ID, draft)
	return langText(textBankDraftReady, textBankDraftReadyEN, lang), token, err
}

func (h *Handler) sendBankReview(ctx context.Context, b *bot.Bot, m *models.Message, text, token string) {
	if token == "" {
		h.sendWithMenu(ctx, b, m.Chat.ID, text)
		return
	}
	lang := h.language(ctx, m.From.ID)
	query := url.Values{"tab": {"operations"}, "statement-review": {token}}
	keyboard := models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{
		Text:   langText(buttonBankDraftReview, buttonBankDraftReviewEN, lang),
		WebApp: &models.WebAppInfo{URL: h.panelApp() + "?" + query.Encode()},
	}}}}
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: m.Chat.ID, Text: text, ReplyMarkup: keyboard}); err != nil {
		h.logger.Warn("не удалось открыть черновик выписки из бота", "error", withoutURL(err))
	}
}
