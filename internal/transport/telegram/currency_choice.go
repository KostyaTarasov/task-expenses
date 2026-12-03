package telegram

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/assistant"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const currencyChoiceTTL = 10 * time.Minute

type pendingCurrencyChoice struct {
	choice         assistant.CurrencyChoice
	currencies     []string
	defaultOnly    bool
	userID         int64
	chatID         int64
	messageID      int
	until          time.Time
	processing     bool
	chosenCurrency string
	makeDefault    bool
	accounts       []domain.Account
}

var currencyFlags = map[string]string{
	"RUB": "🇷🇺", "USD": "🇺🇸", "USDT": "🇺🇸", "EUR": "🇪🇺", "GEL": "🇬🇪",
	"AMD": "🇦🇲", "TRY": "🇹🇷", "KZT": "🇰🇿", "AED": "🇦🇪", "GBP": "🇬🇧",
	"BYN": "🇧🇾", "CNY": "🇨🇳", "THB": "🇹🇭", "CHF": "🇨🇭",
}

var currencyOrder = []string{"RUB", "USD", "EUR", "GEL", "AMD", "TRY", "KZT", "AED", "GBP", "BYN", "CNY", "THB", "CHF"}

var quickCurrencyCodes = []string{"RUB", "USD", "GEL"}

func currencyButtonLabel(code string) string {
	if flag, ok := currencyFlags[code]; ok {
		return flag + " " + code
	}
	return code
}

func newChoiceToken() (string, error) {
	var random [12]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(random[:]), nil
}

func (h *Handler) saveCurrencyChoice(userID, chatID int64, messageID int, pending *pendingCurrencyChoice, token string) {
	pending.userID = userID
	pending.chatID = chatID
	pending.messageID = messageID
	pending.until = time.Now().Add(currencyChoiceTTL)
	h.currencyMu.Lock()
	if h.currencyChoices == nil {
		h.currencyChoices = map[string]*pendingCurrencyChoice{}
	}
	for key, existing := range h.currencyChoices {
		if !time.Now().Before(existing.until) || existing.userID == userID && !existing.processing {
			delete(h.currencyChoices, key)
		}
	}
	h.currencyChoices[token] = pending
	h.currencyMu.Unlock()
}

func currencyChoiceFlag(makeDefault bool) string {
	if makeDefault {
		return "1"
	}
	return "0"
}

func currencyChoiceButton(token, code, flag string) models.InlineKeyboardButton {
	return models.InlineKeyboardButton{Text: currencyButtonLabel(code), CallbackData: "cur:" + token + ":" + code + ":" + flag}
}

func currencyChoiceKeyboard(token string, makeDefault bool, lang string) models.InlineKeyboardMarkup {
	flag := currencyChoiceFlag(makeDefault)
	row := make([]models.InlineKeyboardButton, 0, len(quickCurrencyCodes)+1)
	for _, code := range quickCurrencyCodes {
		row = append(row, currencyChoiceButton(token, code, flag))
	}
	row = append(row, models.InlineKeyboardButton{Text: langText(buttonCurrencyOther, buttonCurrencyOtherEN, lang), CallbackData: "curmore:" + token + ":" + flag})
	return models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{row}}
}

func allCurrenciesKeyboard(token string, currencies []string, makeDefault bool, lang string) models.InlineKeyboardMarkup {
	flag := currencyChoiceFlag(makeDefault)
	codes := append([]string(nil), currencyOrder...)
	for _, code := range currencies {
		if !slices.Contains(codes, code) {
			codes = append(codes, code)
		}
	}
	var rows [][]models.InlineKeyboardButton
	for i := 0; i < len(codes); i += 3 {
		row := make([]models.InlineKeyboardButton, 0, 3)
		for _, code := range codes[i:min(i+3, len(codes))] {
			row = append(row, currencyChoiceButton(token, code, flag))
		}
		rows = append(rows, row)
	}
	rows = append(rows, []models.InlineKeyboardButton{{Text: langText(buttonCurrencyBack, buttonCurrencyBackEN, lang), CallbackData: "curback:" + token + ":" + flag}})
	return models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func accountChoiceKeyboard(token string, accounts []domain.Account) models.InlineKeyboardMarkup {
	rows := make([][]models.InlineKeyboardButton, 0, len(accounts))
	for _, account := range accounts {
		rows = append(rows, []models.InlineKeyboardButton{{
			Text:         fmt.Sprintf("%s (%s)", account.Name, account.Currency),
			CallbackData: fmt.Sprintf("curacc:%s:%d", token, account.ID),
		}})
	}
	return models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func currencyAccountPromptText(currency string, remember bool, lang string) string {
	note := ""
	if remember {
		note = langText(textCurrencyAccountRemember, textCurrencyAccountRememberEN, lang)
	}
	return fmt.Sprintf(langText(textCurrencyAccountPrompt, textCurrencyAccountPromptEN, lang), currency, note)
}

func (h *Handler) offerCurrencyChoice(ctx context.Context, b *bot.Bot, chatID, userID int64, choice assistant.CurrencyChoice) {
	lang := h.language(ctx, userID)
	token, err := newChoiceToken()
	if err != nil {
		h.logger.Error("не удалось подготовить выбор валюты", "error", err)
		h.send(ctx, b, chatID, textUnavailable)
		return
	}
	var text string
	var keyboard models.InlineKeyboardMarkup
	pending := &pendingCurrencyChoice{
		choice:         choice,
		chosenCurrency: choice.Currency,
		makeDefault:    choice.Remember,
		accounts:       choice.Accounts,
	}
	if choice.Currency != "" && len(choice.Accounts) > 1 {
		text = currencyAccountPromptText(choice.Currency, choice.Remember, lang)
		keyboard = accountChoiceKeyboard(token, choice.Accounts)
	} else {
		currencies := choice.Currencies
		if len(currencies) == 0 {
			currencies = []string{"RUB", "GEL", "USD", "EUR"}
		}
		pending.currencies = currencies
		text = langText(textCurrencyChoicePrompt, textCurrencyChoicePromptEN, lang)
		if choice.Remember {
			text = langText(textCurrencyChoiceFirst, textCurrencyChoiceFirstEN, lang)
		}
		keyboard = currencyChoiceKeyboard(token, choice.Remember, lang)
	}
	sent, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: text, ReplyMarkup: keyboard})
	if err != nil {
		h.logger.Error("не удалось отправить выбор валюты", "error", err)
		h.send(ctx, b, chatID, textUnavailable)
		return
	}
	h.saveCurrencyChoice(userID, chatID, sent.ID, pending, token)
}

func (h *Handler) offerCurrencyMenu(ctx context.Context, b *bot.Bot, chatID, userID int64) {
	lang := h.language(ctx, userID)
	if h.service == nil {
		h.send(ctx, b, chatID, langText(textInputCurrencyHelp, textInputCurrencyHelpEN, lang))
		return
	}
	currencies := h.service.CurrencyChoices(ctx, userID, true)
	token, err := newChoiceToken()
	if err != nil {
		h.send(ctx, b, chatID, langText(textInputCurrencyHelp, textInputCurrencyHelpEN, lang))
		return
	}
	keyboard := currencyChoiceKeyboard(token, true, lang)
	sent, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: langText(textInputCurrencyHelp, textInputCurrencyHelpEN, lang), ReplyMarkup: keyboard})
	if err != nil {
		h.logger.Error("не удалось отправить выбор валюты по команде", "error", err)
		h.send(ctx, b, chatID, langText(textInputCurrencyHelp, textInputCurrencyHelpEN, lang))
		return
	}
	h.saveCurrencyChoice(userID, chatID, sent.ID, &pendingCurrencyChoice{currencies: currencies, defaultOnly: true, makeDefault: true}, token)
}

func (h *Handler) offerDefaultAccountChoice(ctx context.Context, b *bot.Bot, chatID, userID int64, code string, accounts []domain.Account) {
	lang := h.language(ctx, userID)
	token, err := newChoiceToken()
	if err != nil {
		h.send(ctx, b, chatID, fmt.Sprintf(langText(textInputCurrencySaved, textInputCurrencySavedEN, lang), code))
		return
	}
	text := fmt.Sprintf(langText(textInputCurrencyPickAccount, textInputCurrencyPickAccountEN, lang), code)
	keyboard := accountChoiceKeyboard(token, accounts)
	sent, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: text, ReplyMarkup: keyboard})
	if err != nil {
		h.logger.Error("не удалось отправить выбор счёта по умолчанию", "error", err)
		h.send(ctx, b, chatID, fmt.Sprintf(langText(textInputCurrencySaved, textInputCurrencySavedEN, lang), code))
		return
	}
	h.saveCurrencyChoice(userID, chatID, sent.ID, &pendingCurrencyChoice{
		defaultOnly:    true,
		chosenCurrency: code,
		makeDefault:    true,
		accounts:       accounts,
	}, token)
}

func (h *Handler) handleCurrencyChoice(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) bool {
	if strings.HasPrefix(q.Data, "curmore:") || strings.HasPrefix(q.Data, "curback:") {
		return h.handleCurrencyListCallback(ctx, b, q)
	}
	if strings.HasPrefix(q.Data, "cur:") {
		return h.handleCurrencyCodeCallback(ctx, b, q)
	}
	if strings.HasPrefix(q.Data, "curacc:") {
		return h.handleCurrencyAccountCallback(ctx, b, q)
	}
	return false
}

func (h *Handler) claimCurrencyChoice(ctx context.Context, b *bot.Bot, q *models.CallbackQuery, token string, check func(*pendingCurrencyChoice) bool) (*pendingCurrencyChoice, bool) {
	lang := h.language(ctx, q.From.ID)
	h.currencyMu.Lock()
	pending := h.currencyChoices[token]
	valid := pending != nil && q.Message.Message != nil && q.Message.Message.Chat.Type == models.ChatTypePrivate &&
		q.From.ID == pending.userID && q.Message.Message.Chat.ID == pending.chatID && q.Message.Message.ID == pending.messageID &&
		time.Now().Before(pending.until) && check(pending)
	if !valid || pending.processing {
		h.currencyMu.Unlock()
		h.answer(ctx, b, q.ID, langText(textCurrencyChoiceExpired, textCurrencyChoiceExpiredEN, lang), true)
		return nil, false
	}
	pending.processing = true
	h.currencyMu.Unlock()
	return pending, true
}

func (h *Handler) handleCurrencyListCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) bool {
	lang := h.language(ctx, q.From.ID)
	parts := strings.Split(q.Data, ":")
	if len(parts) != 3 || (parts[2] != "0" && parts[2] != "1") {
		h.answer(ctx, b, q.ID, langText(textCurrencyChoiceInvalid, textCurrencyChoiceInvalidEN, lang), true)
		return true
	}
	pending, ok := h.claimCurrencyChoice(ctx, b, q, parts[1], func(p *pendingCurrencyChoice) bool {
		return p.chosenCurrency == ""
	})
	if !ok {
		return true
	}
	h.answer(ctx, b, q.ID, "", false)
	var keyboard models.InlineKeyboardMarkup
	if parts[0] == "curmore" {
		keyboard = allCurrenciesKeyboard(parts[1], pending.currencies, parts[2] == "1", lang)
	} else {
		keyboard = currencyChoiceKeyboard(parts[1], parts[2] == "1", lang)
	}
	if _, err := b.EditMessageReplyMarkup(ctx, &bot.EditMessageReplyMarkupParams{
		ChatID:      pending.chatID,
		MessageID:   pending.messageID,
		ReplyMarkup: keyboard,
	}); err != nil {
		h.logger.Warn("не удалось обновить список валют", "error", err)
	}
	h.resetCurrencyChoiceProcessing(pending, parts[1], false)
	return true
}

func (h *Handler) handleCurrencyCodeCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) bool {
	lang := h.language(ctx, q.From.ID)
	parts := strings.Split(q.Data, ":")
	if len(parts) != 4 || (!budget.ValidCurrency(parts[2]) && parts[2] != "USDT") || (parts[3] != "0" && parts[3] != "1") {
		lang := h.language(ctx, q.From.ID)
		h.answer(ctx, b, q.ID, langText(textCurrencyChoiceInvalid, textCurrencyChoiceInvalidEN, lang), true)
		return true
	}
	code := parts[2]
	if code == "USDT" {
		code = "USD"
	}
	makeDefault := parts[3] == "1"
	pending, ok := h.claimCurrencyChoice(ctx, b, q, parts[1], func(p *pendingCurrencyChoice) bool {
		return p.chosenCurrency == ""
	})
	if !ok {
		return true
	}
	h.answer(ctx, b, q.ID, "", false)
	requestCtx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()

	var candidates []domain.Account
	if h.service != nil {
		list, err := h.service.DefaultAccountCandidates(requestCtx, pending.userID, code)
		if err != nil {
			h.resetCurrencyChoiceProcessing(pending, parts[1], false)
			h.logger.Error("не удалось загрузить счета для выбора валюты", "error", err, "user_id", pending.userID)
			h.send(ctx, b, pending.chatID, textUnavailable)
			return true
		}
		for _, account := range list {
			if budget.ValidCurrency(account.Currency) || account.Currency == "USDT" {
				candidates = append(candidates, account)
			}
		}
	}
	needAccountPicker := len(candidates) > 1 && (pending.defaultOnly || code != "RUB" || makeDefault)
	if needAccountPicker {
		text := currencyAccountPromptText(code, makeDefault, lang)
		if pending.defaultOnly {
			text = fmt.Sprintf(langText(textInputCurrencyPickAccount, textInputCurrencyPickAccountEN, lang), code)
		}
		keyboard := accountChoiceKeyboard(parts[1], candidates)
		edited, err := b.EditMessageText(ctx, &bot.EditMessageTextParams{
			ChatID:      pending.chatID,
			MessageID:   pending.messageID,
			Text:        text,
			ReplyMarkup: keyboard,
		})
		messageID := pending.messageID
		if err != nil {
			h.logger.Warn("не удалось обновить сообщение выбора валюты на выбор счёта", "error", err)
			sent, sendErr := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: pending.chatID, Text: text, ReplyMarkup: keyboard})
			if sendErr != nil {
				h.resetCurrencyChoiceProcessing(pending, parts[1], true)
				h.send(ctx, b, pending.chatID, textUnavailable)
				return true
			}
			messageID = sent.ID
		} else if edited != nil && edited.ID > 0 {
			messageID = edited.ID
		}
		h.currencyMu.Lock()
		pending.chosenCurrency = code
		pending.makeDefault = makeDefault
		pending.accounts = candidates
		pending.messageID = messageID
		pending.processing = false
		h.currencyMu.Unlock()
		return true
	}
	h.finishCurrencySelection(ctx, requestCtx, b, pending, parts[1], code, makeDefault, nil)
	return true
}

func (h *Handler) handleCurrencyAccountCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) bool {
	lang := h.language(ctx, q.From.ID)
	parts := strings.Split(q.Data, ":")
	if len(parts) != 3 {
		h.answer(ctx, b, q.ID, langText(textCurrencyChoiceInvalid, textCurrencyChoiceInvalidEN, lang), true)
		return true
	}
	accountID, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || accountID < 0 {
		h.answer(ctx, b, q.ID, textCurrencyChoiceInvalid, true)
		return true
	}
	var chosen domain.Account
	pending, ok := h.claimCurrencyChoice(ctx, b, q, parts[1], func(p *pendingCurrencyChoice) bool {
		for _, account := range p.accounts {
			if account.ID == accountID {
				chosen = account
				return true
			}
		}
		return false
	})
	if !ok {
		return true
	}
	h.answer(ctx, b, q.ID, "", false)
	requestCtx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	code := pending.chosenCurrency
	if code == "" {
		code = chosen.Currency
	}
	h.finishCurrencySelection(ctx, requestCtx, b, pending, parts[1], code, pending.makeDefault, &chosen)
	return true
}

func (h *Handler) finishCurrencySelection(ctx, requestCtx context.Context, b *bot.Bot, pending *pendingCurrencyChoice, token, code string, makeDefault bool, account *domain.Account) {
	lang := h.language(ctx, pending.userID)
	if pending.defaultOnly {
		if h.service == nil {
			h.resetCurrencyChoiceProcessing(pending, token, true)
			h.send(ctx, b, pending.chatID, langText(textInputCurrencyFailed, textInputCurrencyFailedEN, lang))
			return
		}
		var reply string
		var err error
		if account != nil {
			_, err = h.service.SetDefaultAccount(requestCtx, pending.userID, account.ID)
			reply = fmt.Sprintf(langText(textDefaultAccountSaved, textDefaultAccountSavedEN, lang), account.Name, account.Currency)
		} else {
			var setting domain.InputCurrency
			setting, err = h.service.SetInputCurrency(requestCtx, pending.userID, code, false)
			reply = fmt.Sprintf(langText(textInputCurrencySaved, textInputCurrencySavedEN, lang), setting.Code)
		}
		if err != nil {
			h.resetCurrencyChoiceProcessing(pending, token, false)
			if errors.Is(err, domain.ErrValidation) {
				h.send(ctx, b, pending.chatID, err.Error())
			} else {
				h.logger.Error("не удалось сохранить выбор валюты", "error", err, "user_id", pending.userID)
				h.send(ctx, b, pending.chatID, langText(textInputCurrencyFailed, textInputCurrencyFailedEN, lang))
			}
			return
		}
		h.resetCurrencyChoiceProcessing(pending, token, true)
		if _, err := b.EditMessageReplyMarkup(ctx, &bot.EditMessageReplyMarkupParams{ChatID: pending.chatID, MessageID: pending.messageID}); err != nil {
			h.logger.Warn("не удалось убрать кнопки выбора валюты", "error", err)
		}
		h.send(ctx, b, pending.chatID, reply)
		return
	}

	if h.agent == nil {
		h.resetCurrencyChoiceProcessing(pending, token, true)
		h.send(ctx, b, pending.chatID, textUnavailable)
		return
	}
	var accountID *int64
	if account != nil {
		id := account.ID
		accountID = &id
	}
	execCtx, created := assistant.WithCreatedEntries(requestCtx)
	reply, createdDebts, err := h.agent.ApplyCurrencyChoice(execCtx, pending.userID, pending.choice, code, makeDefault, accountID)
	if err != nil {
		h.resetCurrencyChoiceProcessing(pending, token, false)
		if errors.Is(err, domain.ErrValidation) {
			h.send(ctx, b, pending.chatID, err.Error())
		} else {
			h.logger.Error("не удалось применить выбор валюты", "error", err, "user_id", pending.userID)
			h.send(ctx, b, pending.chatID, textUnavailable)
		}
		return
	}
	h.resetCurrencyChoiceProcessing(pending, token, true)
	if _, err := b.EditMessageReplyMarkup(ctx, &bot.EditMessageReplyMarkupParams{ChatID: pending.chatID, MessageID: pending.messageID}); err != nil {
		h.logger.Warn("не удалось убрать кнопки выбора валюты", "error", err)
	}
	expenses, incomes := created.IDs()
	h.sendEntryReply(ctx, b, pending.chatID, reply, expenses, incomes)
	if len(expenses)+len(incomes) > 0 {
		h.syncDashboard(requestCtx, b, pending.chatID, pending.userID, true)
	}
	h.offerInvites(requestCtx, b, pending.chatID, pending.userID, createdDebts)
}

func (h *Handler) resetCurrencyChoiceProcessing(pending *pendingCurrencyChoice, token string, remove bool) {
	h.currencyMu.Lock()
	if remove {
		delete(h.currencyChoices, token)
	} else {
		pending.processing = false
	}
	h.currencyMu.Unlock()
}
