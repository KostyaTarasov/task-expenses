package telegram

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/assistant"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const (
	startingBalancesCallback = "starting-balances:"
	startingBalancesTTL      = 10 * time.Minute
)

type startingBalancesDraft struct {
	until     time.Time
	plan      domain.StartingBalances
	previewID int
	voiceID   int
}

func (h *Handler) startingBalancesEnabled() bool {
	return h.media.Hears() && h.agent.CanSetStartingBalances()
}

func startingBalancesButton(lang string) models.InlineKeyboardButton {
	return models.InlineKeyboardButton{Text: langText(buttonStartingBalances, buttonStartingBalancesEN, lang), CallbackData: startingBalancesCallback + "start"}
}

func (h *Handler) handleStartingBalancesCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) bool {
	action, ok := strings.CutPrefix(q.Data, startingBalancesCallback)
	if !ok {
		return false
	}
	lang := h.language(ctx, q.From.ID)
	m := q.Message.Message
	if !h.startingBalancesEnabled() || m == nil || m.Chat.Type != models.ChatTypePrivate || m.Chat.ID != q.From.ID || q.From.ID <= 0 {
		h.answer(ctx, b, q.ID, langText(textStartingBalancesExpired, textStartingBalancesExpiredEN, lang), true)
		return true
	}
	ctx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	userID := q.From.ID
	if action == "start" {
		h.clearPending(userID)
		h.answer(ctx, b, q.ID, "", false)
		h.startStartingBalances(ctx, b, userID)
		return true
	}

	h.startingBalancesMu.Lock()
	draft := h.startingBalances[userID]
	valid := (action == "save" || action == "cancel") && draft != nil && draft.previewID > 0 &&
		draft.previewID == m.ID && time.Now().Before(draft.until)
	if valid {
		delete(h.startingBalances, userID)
	}
	h.startingBalancesMu.Unlock()
	if !valid {
		h.answer(ctx, b, q.ID, langText(textStartingBalancesExpired, textStartingBalancesExpiredEN, lang), true)
		return true
	}

	h.answer(ctx, b, q.ID, "", false)
	result := langText(textStartingBalancesCanceled, textStartingBalancesCanceledEN, lang)
	if action == "save" {
		result = langText(textStartingBalancesSaved, textStartingBalancesSavedEN, lang)
		if err := h.agent.SaveStartingBalances(ctx, userID, draft.plan); err != nil {
			result = startingBalancesError(err, lang)
		}
	}
	if _, err := b.EditMessageReplyMarkup(ctx, &bot.EditMessageReplyMarkupParams{ChatID: userID, MessageID: m.ID}); err != nil {
		h.logger.Warn("не удалось убрать кнопки стартовых остатков", "user_id", userID, "error", err)
	}
	h.send(ctx, b, userID, result)
	return true
}

func (h *Handler) startStartingBalances(ctx context.Context, b *bot.Bot, userID int64) {
	now := time.Now()
	h.startingBalancesMu.Lock()
	if h.startingBalances == nil {
		h.startingBalances = make(map[int64]*startingBalancesDraft)
	}
	for owner, draft := range h.startingBalances {
		if !now.Before(draft.until) {
			delete(h.startingBalances, owner)
		}
	}
	h.startingBalances[userID] = &startingBalancesDraft{until: now.Add(startingBalancesTTL)}
	h.startingBalancesMu.Unlock()
	h.send(ctx, b, userID, langText(textStartingBalancesAsk, textStartingBalancesAskEN, h.language(ctx, userID)))
}

func (h *Handler) startingBalancesInput(userID int64, voiceID int) *startingBalancesDraft {
	h.startingBalancesMu.Lock()
	defer h.startingBalancesMu.Unlock()
	draft := h.startingBalances[userID]
	if voiceID == 0 || draft != nil && !time.Now().Before(draft.until) {
		delete(h.startingBalances, userID)
	} else if draft != nil && voiceID > draft.voiceID {
		draft = &startingBalancesDraft{until: draft.until, voiceID: voiceID}
		h.startingBalances[userID] = draft
	}
	return draft
}

func (h *Handler) previewStartingBalances(ctx context.Context, b *bot.Bot, m *models.Message, draft *startingBalancesDraft, text string) error {
	userID := m.From.ID
	lang := h.language(ctx, userID)
	if !time.Now().Before(draft.until) {
		h.send(ctx, b, userID, langText(textStartingBalancesExpired, textStartingBalancesExpiredEN, lang))
		return nil
	}
	if draft.voiceID != m.ID || draft.previewID > 0 {
		return nil
	}
	plan, err := h.agent.ReadStartingBalances(ctx, userID, text)
	if err != nil {
		return fmt.Errorf("подготовить предпросмотр стартовых остатков: %w", err)
	}
	keyboard := models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{
		{Text: langText(buttonStartingBalancesSave, buttonStartingBalancesSaveEN, lang), CallbackData: startingBalancesCallback + "save"},
		{Text: langText(buttonStartingBalancesCancel, buttonStartingBalancesCancelEN, lang), CallbackData: startingBalancesCallback + "cancel"},
	}}}
	sent, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: userID, Text: startingBalancesPreview(plan, lang), ReplyMarkup: keyboard})
	if err != nil {
		return fmt.Errorf("отправить предпросмотр стартовых остатков: %w", err)
	}
	h.startingBalancesMu.Lock()
	if h.startingBalances[userID] == draft {
		h.startingBalances[userID] = &startingBalancesDraft{
			until: time.Now().Add(startingBalancesTTL), plan: plan, previewID: sent.ID, voiceID: m.ID,
		}
	}
	h.startingBalancesMu.Unlock()
	return nil
}

func startingBalancesError(err error, lang string) string {
	if errors.Is(err, domain.ErrValidation) || errors.Is(err, domain.ErrDuplicate) {
		return fmt.Sprintf(langText(textStartingBalancesValidation, textStartingBalancesValidationEN, lang), err)
	}
	if errors.Is(err, assistant.ErrStartingBalances) {
		return langText(textStartingBalancesUnclear, textStartingBalancesUnclearEN, lang)
	}
	return langText(textStartingBalancesFailed, textStartingBalancesFailedEN, lang)
}

func startingBalancesPreview(plan domain.StartingBalances, lang string) string {
	accountLine, payouts := langText(textStartingBalanceAccount, textStartingBalanceAccountEN, lang), startingPayoutLabels
	if lang == domain.LanguageEnglish {
		payouts = startingPayoutLabelsEN
	}
	var text strings.Builder
	text.WriteString(langText(textStartingBalancesPreview, textStartingBalancesPreviewEN, lang))
	if opening := plan.Opening; opening != nil {
		fmt.Fprintf(&text, accountLine, domain.MainAccountName, money(opening.Cash, "RUB"), opening.StartedAt.String())
	}
	for _, account := range plan.Accounts {
		fmt.Fprintf(&text, accountLine, account.Name, money(account.OpeningBalance, account.Currency), account.OpenedAt.Format(domain.DateLayout))
	}
	for _, deposit := range plan.Deposits {
		capitalization := langText(textStartingNoCapitalization, textStartingNoCapitalizationEN, lang)
		if deposit.Capitalization {
			capitalization = langText(textStartingCapitalization, textStartingCapitalizationEN, lang)
		}
		payout := payouts[deposit.Payout] + capitalization
		fmt.Fprintf(&text, langText(textStartingBalanceDeposit, textStartingBalanceDepositEN, lang), deposit.Bank, money(deposit.Principal, deposit.Currency), deposit.RateBP/100, deposit.RateBP%100, payout, deposit.OpenedAt.Format(domain.DateLayout))
		term := domain.Deposit{OpenedAt: domain.Date{Time: deposit.OpenedAt}, TermDays: deposit.TermDays, TermMonths: deposit.TermMonths}
		if end := term.MaturityAt(); end != nil {
			fmt.Fprintf(&text, langText(textStartingBalanceMaturity, textStartingBalanceMaturityEN, lang), end.Format(domain.DateLayout))
		}
		if deposit.Comment != "" {
			fmt.Fprintf(&text, "\n  %s", deposit.Comment)
		}
	}
	text.WriteString(langText(textStartingBalancesConfirm, textStartingBalancesConfirmEN, lang))
	return text.String()
}
