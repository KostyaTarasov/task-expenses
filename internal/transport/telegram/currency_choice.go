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

var currencyButtonNames = map[string]string{
	"RUB": "Рубли",
	"GEL": "Лари",
	"USD": "Доллары",
	"EUR": "Евро",
	"AMD": "Драмы",
	"TRY": "Лиры",
	"KZT": "Тенге",
	"AED": "Дирхамы",
	"GBP": "Фунты",
	"BYN": "Бел. рубли",
}

func currencyButtonLabel(code string) string {
	if name, ok := currencyButtonNames[code]; ok {
		return name + " (" + code + ")"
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

func currencyChoiceKeyboard(token string, currencies []string, defaultOnly, alwaysDefault bool) models.InlineKeyboardMarkup {
	var rows [][]models.InlineKeyboardButton
	if defaultOnly || alwaysDefault {
		for i := 0; i < len(currencies); i += 2 {
			row := []models.InlineKeyboardButton{{
				Text:         currencyButtonLabel(currencies[i]),
				CallbackData: "cur:" + token + ":" + currencies[i] + ":1",
			}}
			if i+1 < len(currencies) {
				row = append(row, models.InlineKeyboardButton{
					Text:         currencyButtonLabel(currencies[i+1]),
					CallbackData: "cur:" + token + ":" + currencies[i+1] + ":1",
				})
			}
			rows = append(rows, row)
		}
		return models.InlineKeyboardMarkup{InlineKeyboard: rows}
	}
	for _, code := range currencies {
		rows = append(rows, []models.InlineKeyboardButton{
			{Text: currencyButtonLabel(code), CallbackData: "cur:" + token + ":" + code + ":0"},
			{Text: textCurrencyAlwaysPrefix + code, CallbackData: "cur:" + token + ":" + code + ":1"},
		})
	}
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

func currencyAccountPromptText(currency string, remember bool) string {
	note := ""
	if remember {
		note = textCurrencyAccountRemember
	}
	return fmt.Sprintf(textCurrencyAccountPrompt, currency, note)
}

func (h *Handler) offerCurrencyChoice(ctx context.Context, b *bot.Bot, chatID, userID int64, choice assistant.CurrencyChoice) {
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
		text = currencyAccountPromptText(choice.Currency, choice.Remember)
		keyboard = accountChoiceKeyboard(token, choice.Accounts)
	} else {
		currencies := choice.Currencies
		if len(currencies) == 0 {
			currencies = []string{"RUB", "GEL", "USD", "EUR"}
		}
		text = textCurrencyChoicePrompt
		if choice.Remember {
			text = textCurrencyChoiceFirst
		}
		keyboard = currencyChoiceKeyboard(token, currencies, false, choice.Remember)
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
	if h.service == nil {
		h.send(ctx, b, chatID, textInputCurrencyHelp)
		return
	}
	currencies := []string{"RUB"}
	foreign, err := h.service.ForeignCurrencies(ctx, userID)
	if err == nil {
		for _, code := range foreign {
			if budget.ValidCurrency(code) && !slices.Contains(currencies, code) {
				currencies = append(currencies, code)
			}
		}
	}
	for _, code := range []string{"GEL", "USD", "EUR"} {
		if !slices.Contains(currencies, code) {
			currencies = append(currencies, code)
		}
	}
	token, err := newChoiceToken()
	if err != nil {
		h.send(ctx, b, chatID, textInputCurrencyHelp)
		return
	}
	keyboard := currencyChoiceKeyboard(token, currencies, true, true)
	sent, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: textInputCurrencyHelp, ReplyMarkup: keyboard})
	if err != nil {
		h.logger.Error("не удалось отправить выбор валюты по команде", "error", err)
		h.send(ctx, b, chatID, textInputCurrencyHelp)
		return
	}
	h.saveCurrencyChoice(userID, chatID, sent.ID, &pendingCurrencyChoice{defaultOnly: true, makeDefault: true}, token)
}

func (h *Handler) offerDefaultAccountChoice(ctx context.Context, b *bot.Bot, chatID, userID int64, code string, accounts []domain.Account) {
	token, err := newChoiceToken()
	if err != nil {
		h.send(ctx, b, chatID, fmt.Sprintf(textInputCurrencySaved, code))
		return
	}
	text := fmt.Sprintf(textInputCurrencyPickAccount, code)
	keyboard := accountChoiceKeyboard(token, accounts)
	sent, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: text, ReplyMarkup: keyboard})
	if err != nil {
		h.logger.Error("не удалось отправить выбор счёта по умолчанию", "error", err)
		h.send(ctx, b, chatID, fmt.Sprintf(textInputCurrencySaved, code))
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
	if strings.HasPrefix(q.Data, "cur:") {
		return h.handleCurrencyCodeCallback(ctx, b, q)
	}
	if strings.HasPrefix(q.Data, "curacc:") {
		return h.handleCurrencyAccountCallback(ctx, b, q)
	}
	return false
}

func (h *Handler) claimCurrencyChoice(ctx context.Context, b *bot.Bot, q *models.CallbackQuery, token string, check func(*pendingCurrencyChoice) bool) (*pendingCurrencyChoice, bool) {
	h.currencyMu.Lock()
	pending := h.currencyChoices[token]
	valid := pending != nil && q.Message.Message != nil && q.Message.Message.Chat.Type == models.ChatTypePrivate &&
		q.From.ID == pending.userID && q.Message.Message.Chat.ID == pending.chatID && q.Message.Message.ID == pending.messageID &&
		time.Now().Before(pending.until) && check(pending)
	if !valid || pending.processing {
		h.currencyMu.Unlock()
		h.answer(ctx, b, q.ID, textCurrencyChoiceExpired, true)
		return nil, false
	}
	pending.processing = true
	h.currencyMu.Unlock()
	return pending, true
}

func (h *Handler) handleCurrencyCodeCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) bool {
	parts := strings.Split(q.Data, ":")
	if len(parts) != 4 || !budget.ValidCurrency(parts[2]) || (parts[3] != "0" && parts[3] != "1") {
		h.answer(ctx, b, q.ID, textCurrencyChoiceInvalid, true)
		return true
	}
	code := parts[2]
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
			if budget.ValidCurrency(account.Currency) {
				candidates = append(candidates, account)
			}
		}
	}
	needAccountPicker := len(candidates) > 1 && (pending.defaultOnly || code != "RUB" || makeDefault)
	if needAccountPicker {
		text := currencyAccountPromptText(code, makeDefault)
		if pending.defaultOnly {
			text = fmt.Sprintf(textInputCurrencyPickAccount, code)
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
	parts := strings.Split(q.Data, ":")
	if len(parts) != 3 {
		h.answer(ctx, b, q.ID, textCurrencyChoiceInvalid, true)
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
	if pending.defaultOnly {
		if h.service == nil {
			h.resetCurrencyChoiceProcessing(pending, token, true)
			h.send(ctx, b, pending.chatID, textInputCurrencyFailed)
			return
		}
		var reply string
		var err error
		if account != nil {
			_, err = h.service.SetDefaultAccount(requestCtx, pending.userID, account.ID)
			reply = fmt.Sprintf(textDefaultAccountSaved, account.Name, account.Currency)
		} else {
			var setting domain.InputCurrency
			setting, err = h.service.SetInputCurrency(requestCtx, pending.userID, code, false)
			reply = fmt.Sprintf(textInputCurrencySaved, setting.Code)
		}
		if err != nil {
			h.resetCurrencyChoiceProcessing(pending, token, false)
			if errors.Is(err, domain.ErrValidation) {
				h.send(ctx, b, pending.chatID, err.Error())
			} else {
				h.logger.Error("не удалось сохранить выбор валюты", "error", err, "user_id", pending.userID)
				h.send(ctx, b, pending.chatID, textInputCurrencyFailed)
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
