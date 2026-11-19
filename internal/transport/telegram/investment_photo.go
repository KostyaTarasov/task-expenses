package telegram

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/assistant"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const (
	investPhotoCallbackPrefix = "invest-photo:"
	investPhotoTTL            = 10 * time.Minute
	maxInvestPhotoPending     = 256
	moneyDecimalUnit          = domain.Price(100_000_000)
)

var (
	investPhotoTickerPattern  = regexp.MustCompile(`^[A-Z0-9]{1,15}$`)
	investPhotoExplicitAcct   = regexp.MustCompile(`(?i)^(.*?)(?:[\s,;—-]+)(?:со?\s+сч[её]та|на\s+сч[её]т|с\s+кошелька|из\s+кошелька|с\s+карты)\s+([«"']?[\p{L}\p{N}][\p{L}\p{N} _-]{0,39}[»"']?)\s*[.!]*$`)
	investPhotoShortAcct      = regexp.MustCompile(`(?i)^(да[\s,]+запиши|запиши(?:\s+покупку)?|записать|сохрани|сделка\s+прошла|подтверждаю)\s+(?:с|со|из)\s+([«"'][\p{L}\p{N}][\p{L}\p{N} _-]{0,38}[»"']|[A-Za-z][A-Za-z0-9_-]{1,30})\s*[.!]*$`)
	investPhotoConfirmTrigger = map[string]bool{
		"да": true, "ага": true, "угу": true,
		"запиши": true, "записать": true, "записывай": true, "сохрани": true, "сохранить": true,
		"подтверждаю": true, "подтвердить": true, "верно": true, "точно": true,
		"прошла": true, "прошло": true, "исполнена": true, "исполнен": true, "исполнилось": true,
		"выполнена": true, "выполнен": true, "состоялась": true, "завершена": true,
		"купил": true, "итоги": true, "итог": true,
	}
	investPhotoConfirmAllowed = map[string]bool{
		"сделка": true, "заявка": true, "ордер": true, "покупка": true, "покупку": true,
		"это": true, "эта": true, "все": true, "уже": true, "я": true,
		"ок": true, "окей": true, "хорошо": true, "ладно": true, "пожалуйста": true,
		"именно": true, "так": true, "есть": true, "как": true,
		"по": true, "скрина": true, "скрину": true, "фото": true, "снимку": true,
		"с": true, "со": true, "этими": true, "суммами": true, "суммой": true, "факт": true, "фактические": true,
	}
	investPhotoFiatCurrencies = map[string]bool{
		"RUB": true, "RUR": true, "USD": true, "EUR": true, "GEL": true, "KZT": true, "AMD": true,
		"TRY": true, "CNY": true, "AED": true, "THB": true, "GBP": true, "CHF": true, "JPY": true,
		"BYN": true, "RSD": true, "UZS": true, "KGS": true, "AZN": true, "CAD": true, "AUD": true,
		"PLN": true, "CZK": true, "ILS": true, "INR": true, "KRW": true, "HKD": true, "SGD": true,
	}
)

type investmentPhotoPurchase struct {
	rawTicker    string
	quantity     domain.Quantity
	cost         domain.Money
	costCurrency domain.Currency
	paidUnit     string
	comment      string
	account      *int64
}

type pendingInvestPhoto struct {
	token      string
	userID     int64
	chatID     int64
	messageID  int
	until      time.Time
	purchase   investmentPhotoPurchase
	processing bool
}

func investmentPhotoText(photo assistant.InvestmentPhoto, confirmable, pickAccount bool) string {
	switch photo.Kind {
	case "journal":
		lines := []string{textPhotoTradeJournal}
		direction := ""
		switch photo.Direction {
		case "buy":
			direction = "Buy"
		case "sell":
			direction = "Sell"
		}
		for _, field := range [][2]string{
			{textPhotoTradeContract, photo.Contract},
			{textPhotoTradeDirection, direction},
			{textPhotoTradeCashFlow, photo.CashFlow},
			{textPhotoTradePosition, photo.Position},
			{textPhotoTradeExecution, photo.UnitPrice},
		} {
			if field[1] != "" {
				lines = append(lines, field[0]+" — "+field[1])
			}
		}
		asset := textPhotoCoins
		if _, currency, ok := strings.Cut(photo.UnitPrice, " "); ok {
			if base, found := strings.CutSuffix(photo.Contract, currency); found && base != "" {
				asset = base
			}
		}
		return strings.Join(append(lines, "", fmt.Sprintf(textPhotoTradeJournalCheck, asset)), "\n")
	case "balances":
		lines := []string{textPhotoBalances}
		for _, item := range photo.Balances {
			if item.Ticker == "" || item.Quantity == "" && item.Value == "" {
				continue
			}
			line := item.Ticker
			for _, value := range []string{item.Quantity, item.Value} {
				if value != "" {
					line += " · " + value
				}
			}
			lines = append(lines, line)
		}
		if len(lines) > 1 {
			return strings.Join(lines, "\n")
		}
	case "buy", "sell":
		if photo.Paid == "" && photo.Received == "" && photo.UnitPrice == "" && photo.Fee == "" {
			return ""
		}
		side := textPhotoBuy
		if photo.Kind == "sell" {
			side = textPhotoSell
		}
		status, next := textPhotoTradeUnknown, textPhotoTradeCheck
		switch photo.Status {
		case "preview":
			status = textPhotoTradePreview
		case "pending":
			status = textPhotoTradePending
		case "filled":
			status, next = textPhotoTradeFilled, textPhotoTradeRecord
		case "closed":
			status, next = textPhotoTradeClosed, ""
		}
		if confirmable {
			switch {
			case pickAccount && photo.Status == "filled":
				next = textPhotoTradePickAccountFilled
			case pickAccount:
				next = textPhotoTradePickAccount
			case photo.Status == "filled":
				next = textPhotoTradeConfirmFilled
			default:
				next = textPhotoTradeConfirm
			}
		}
		lines := []string{side + " · " + status}
		for _, field := range [][2]string{
			{textPhotoTradePaid, photo.Paid},
			{textPhotoTradeReceived, photo.Received},
			{textPhotoTradeUnitPrice, photo.UnitPrice},
			{textPhotoTradeFee, photo.Fee},
		} {
			if field[1] != "" {
				lines = append(lines, field[0]+" — "+field[1])
			}
		}
		if next != "" {
			lines = append(lines, "", next)
		}
		return strings.Join(lines, "\n")
	}
	return ""
}

func (p investmentPhotoPurchase) accountCurrency() string {
	if p.paidUnit == "USDT" {
		return "USDT"
	}
	return "USD"
}

func parseInvestmentPhotoPurchase(photo assistant.InvestmentPhoto) (investmentPhotoPurchase, bool) {
	if photo.Kind != "buy" || photo.Status == "closed" || photo.Received == "" {
		return investmentPhotoPurchase{}, false
	}
	var cost domain.Money
	var costCurrency domain.Currency
	var paidRaw string
	upperPaid := "USD"
	if photo.Paid != "" {
		var paidUnit string
		var ok bool
		paidRaw, paidUnit, ok = strings.Cut(photo.Paid, " ")
		if !ok {
			return investmentPhotoPurchase{}, false
		}
		upperPaid = strings.ToUpper(strings.TrimSpace(paidUnit))
		switch upperPaid {
		case "USD", "$", "USDT", "USDC":
			costCurrency = domain.USD
		case "RUB", "RUR", "₽":
			costCurrency = domain.RUB
		default:
			return investmentPhotoPurchase{}, false
		}
		paidDec, err := domain.ParseDecimal(paidRaw)
		if err != nil || paidDec <= 0 {
			return investmentPhotoPurchase{}, false
		}
		cost = domain.Value(domain.Quantity(paidDec), moneyDecimalUnit)
		if !cost.Valid() {
			return investmentPhotoPurchase{}, false
		}
	} else if photo.Status == "filled" {
		costCurrency = domain.USD
	} else {
		return investmentPhotoPurchase{}, false
	}
	recvRaw, recvTicker, ok := strings.Cut(photo.Received, " ")
	if !ok {
		return investmentPhotoPurchase{}, false
	}
	rawTicker := strings.TrimSpace(recvTicker)
	ticker := strings.ToUpper(rawTicker)
	if !investPhotoTickerPattern.MatchString(ticker) || investPhotoFiatCurrencies[ticker] {
		return investmentPhotoPurchase{}, false
	}
	recvDec, err := domain.ParseDecimal(recvRaw)
	if err != nil || recvDec <= 0 {
		return investmentPhotoPurchase{}, false
	}
	var comment string
	if photo.Paid == "" {
		comment = budget.WithNote(comment, "аллокация")
	}
	if photo.Paid != "" && (upperPaid == "USDT" || upperPaid == "USDC") {
		comment = budget.WithNote(comment, "оплата "+strings.ReplaceAll(paidRaw, ".", ",")+" "+upperPaid)
	}
	if photo.Fee != "" {
		comment = budget.WithNote(comment, "комиссия "+strings.ReplaceAll(photo.Fee, ".", ","))
	}
	return investmentPhotoPurchase{
		rawTicker:    rawTicker,
		quantity:     domain.Quantity(recvDec),
		cost:         cost,
		costCurrency: costCurrency,
		paidUnit:     upperPaid,
		comment:      comment,
	}, true
}

func parseInvestmentPhotoConfirmation(text string) (string, string) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || utf8.RuneCountInString(trimmed) > 80 || strings.ContainsAny(trimmed, "?\n") {
		return "", ""
	}
	normalizedCancel := strings.ToLower(strings.TrimRight(trimmed, ".!"))
	switch normalizedCancel {
	case "отмена", "/cancel", "отменить", "не надо", "не записывай", "не сохраняй":
		return "cancel", ""
	}
	body := trimmed
	account := ""
	if match := investPhotoExplicitAcct.FindStringSubmatch(trimmed); match != nil {
		body = match[1]
		account = strings.Trim(strings.TrimSpace(match[2]), "«»\"'")
	} else if match := investPhotoShortAcct.FindStringSubmatch(trimmed); match != nil {
		body = match[1]
		account = strings.Trim(strings.TrimSpace(match[2]), "«»\"'")
	}
	for _, r := range body {
		if unicode.IsDigit(r) {
			return "", ""
		}
	}
	lower := strings.ReplaceAll(strings.ToLower(body), "ё", "е")
	words := strings.FieldsFunc(lower, func(r rune) bool { return !unicode.IsLetter(r) })
	if len(words) == 0 || len(words) > 7 {
		return "", ""
	}
	triggered := false
	for _, word := range words {
		if investPhotoConfirmTrigger[word] {
			triggered = true
			continue
		}
		if !investPhotoConfirmAllowed[word] {
			return "", ""
		}
	}
	if !triggered {
		return "", ""
	}
	return "save", account
}

func (h *Handler) sendInvestmentPhoto(ctx context.Context, b *bot.Bot, m models.Message, photo assistant.InvestmentPhoto) {
	purchase, confirmable := parseInvestmentPhotoPurchase(photo)
	confirmable = confirmable && h.investments != nil
	var choices []domain.Account
	if confirmable && purchase.costCurrency == domain.USD && h.service != nil {
		accounts, err := h.service.CurrencyAccounts(ctx, m.From.ID, purchase.accountCurrency())
		if err != nil {
			h.logger.Warn("не удалось загрузить счета для покупки по фото", "user_id", m.From.ID, "error", err)
		} else if len(accounts) > 1 {
			choices = accounts
		}
	}
	text := investmentPhotoText(photo, confirmable, len(choices) > 0)
	if strings.TrimSpace(text) == "" {
		text = textPhotoUnreadable
		confirmable = false
	}
	body := textPhotoNotSaved + "\n" + strings.TrimSpace(text)
	if !confirmable {
		h.sendWithMenu(ctx, b, m.Chat.ID, body)
		return
	}
	var random [12]byte
	if _, err := rand.Read(random[:]); err != nil {
		h.logger.Error("не удалось подготовить подтверждение покупки по фото", "error", err)
		h.sendWithMenu(ctx, b, m.Chat.ID, body)
		return
	}
	token := base64.RawURLEncoding.EncodeToString(random[:])
	rows := [][]models.InlineKeyboardButton{{{Text: buttonPhotoTradeSave, CallbackData: investPhotoCallbackPrefix + token + ":save"}}}
	if len(choices) > 0 {
		rows = rows[:0]
		for _, account := range choices {
			rows = append(rows, []models.InlineKeyboardButton{{Text: "✅ " + account.Name, CallbackData: fmt.Sprintf("%s%s:save:%d", investPhotoCallbackPrefix, token, account.ID)}})
		}
	}
	rows = append(rows, []models.InlineKeyboardButton{{Text: buttonPhotoCancel, CallbackData: investPhotoCallbackPrefix + token + ":cancel"}})
	keyboard := models.InlineKeyboardMarkup{InlineKeyboard: rows}
	sent, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: m.Chat.ID, Text: body, ReplyMarkup: keyboard})
	if err != nil {
		h.logger.Warn("не удалось отправить подтверждение покупки по фото", "error", withoutURL(err))
		return
	}
	now := time.Now()
	h.investPhotoMu.Lock()
	if h.investPhotos == nil {
		h.investPhotos = make(map[string]*pendingInvestPhoto)
	}
	if h.investPhotoLatest == nil {
		h.investPhotoLatest = make(map[int64]string)
	}
	for key, pending := range h.investPhotos {
		if !now.Before(pending.until) && !pending.processing {
			delete(h.investPhotos, key)
			if h.investPhotoLatest[pending.userID] == key {
				delete(h.investPhotoLatest, pending.userID)
			}
		}
	}
	if len(h.investPhotos) >= maxInvestPhotoPending {
		var oldestKey string
		var oldestUser int64
		var oldestUntil time.Time
		for key, pending := range h.investPhotos {
			if pending.processing {
				continue
			}
			if oldestKey == "" || pending.until.Before(oldestUntil) {
				oldestKey, oldestUser, oldestUntil = key, pending.userID, pending.until
			}
		}
		if oldestKey != "" {
			delete(h.investPhotos, oldestKey)
			if h.investPhotoLatest[oldestUser] == oldestKey {
				delete(h.investPhotoLatest, oldestUser)
			}
		}
	}
	h.investPhotos[token] = &pendingInvestPhoto{
		token:     token,
		userID:    m.From.ID,
		chatID:    m.Chat.ID,
		messageID: sent.ID,
		until:     now.Add(investPhotoTTL),
		purchase:  purchase,
	}
	h.investPhotoLatest[m.From.ID] = token
	h.investPhotoMu.Unlock()
}

func (h *Handler) clearInvestPhotoText(userID int64) {
	h.investPhotoMu.Lock()
	delete(h.investPhotoLatest, userID)
	h.investPhotoMu.Unlock()
}

func (h *Handler) handleInvestmentPhotoCallback(ctx context.Context, b *bot.Bot, q *models.CallbackQuery) bool {
	if !strings.HasPrefix(q.Data, investPhotoCallbackPrefix) {
		return false
	}
	parts := strings.Split(q.Data, ":")
	if len(parts) < 3 || len(parts) > 4 || parts[2] != "save" && parts[2] != "cancel" || len(parts) == 4 && parts[2] != "save" {
		h.answer(ctx, b, q.ID, textPhotoTradeExpired, true)
		return true
	}
	now := time.Now()
	h.investPhotoMu.Lock()
	pending := h.investPhotos[parts[1]]
	if pending == nil {
		h.investPhotoMu.Unlock()
		h.answer(ctx, b, q.ID, textPhotoTradeExpired, true)
		return true
	}
	validOwner := q.Message.Message != nil && q.Message.Message.Chat.Type == models.ChatTypePrivate &&
		q.From.ID == pending.userID && q.Message.Message.Chat.ID == pending.chatID && q.Message.Message.ID == pending.messageID
	if !validOwner {
		h.investPhotoMu.Unlock()
		h.answer(ctx, b, q.ID, textPhotoAuthorOnly, true)
		return true
	}
	if !now.Before(pending.until) || pending.processing {
		if !now.Before(pending.until) && !pending.processing {
			delete(h.investPhotos, parts[1])
			if h.investPhotoLatest[pending.userID] == parts[1] {
				delete(h.investPhotoLatest, pending.userID)
			}
		}
		h.investPhotoMu.Unlock()
		h.answer(ctx, b, q.ID, textPhotoTradeExpired, true)
		return true
	}
	pending.processing = true
	h.investPhotoMu.Unlock()

	if h.feedbackActive(ctx, q.From.ID) {
		h.investPhotoMu.Lock()
		pending.processing = false
		h.investPhotoMu.Unlock()
		h.answer(ctx, b, q.ID, textPhotoFinishFeedback, true)
		return true
	}

	requestCtx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	h.startingBalancesInput(q.From.ID, 0)
	h.takeDebtStep(q.From.ID)
	if h.agent != nil {
		h.agent.ClearPending(q.From.ID)
	}
	h.answer(requestCtx, b, q.ID, "", false)
	if parts[2] == "cancel" {
		h.finishInvestPhoto(requestCtx, b, pending)
		h.sendWithMenu(requestCtx, b, pending.chatID, textPhotoTradeCanceled)
		return true
	}
	if h.service != nil {
		if err := h.service.UpsertUser(requestCtx, q.From.ID, fullName(q.From.FirstName, q.From.LastName)); err != nil {
			h.investPhotoMu.Lock()
			pending.processing = false
			h.investPhotoMu.Unlock()
			h.logger.Error("не удалось сохранить данные пользователя Telegram", "error", err)
			h.sendWithMenu(requestCtx, b, pending.chatID, textUnavailable)
			return true
		}
	}
	if len(parts) == 4 {
		id, err := strconv.ParseInt(parts[3], 10, 64)
		if err != nil {
			h.investPhotoMu.Lock()
			pending.processing = false
			h.investPhotoMu.Unlock()
			h.sendWithMenu(requestCtx, b, pending.chatID, textPhotoTradeExpired)
			return true
		}
		pending.purchase.account = &id
	}
	h.completeInvestmentPhotoPurchase(requestCtx, b, pending, "")
	return true
}

func (h *Handler) handleInvestmentPhotoText(ctx context.Context, b *bot.Bot, m *models.Message) bool {
	now := time.Now()
	h.investPhotoMu.Lock()
	token := h.investPhotoLatest[m.From.ID]
	candidate := h.investPhotos[token]
	if candidate == nil || candidate.userID != m.From.ID || candidate.chatID != m.Chat.ID || candidate.processing {
		if candidate == nil && token != "" {
			delete(h.investPhotoLatest, m.From.ID)
		}
		h.investPhotoMu.Unlock()
		return false
	}
	if !now.Before(candidate.until) {
		delete(h.investPhotos, token)
		delete(h.investPhotoLatest, m.From.ID)
		h.investPhotoMu.Unlock()
		return false
	}
	action, accountName := parseInvestmentPhotoConfirmation(m.Text)
	if action == "" {
		delete(h.investPhotoLatest, m.From.ID)
		h.investPhotoMu.Unlock()
		return false
	}
	candidate.processing = true
	h.investPhotoMu.Unlock()

	h.startingBalancesInput(m.From.ID, 0)
	h.takeDebtStep(m.From.ID)
	if h.agent != nil {
		h.agent.ClearPending(m.From.ID)
	}
	if action == "cancel" {
		h.finishInvestPhoto(ctx, b, candidate)
		h.sendWithMenu(ctx, b, candidate.chatID, textPhotoTradeCanceled)
		return true
	}
	h.completeInvestmentPhotoPurchase(ctx, b, candidate, accountName)
	return true
}

func (h *Handler) finishInvestPhoto(ctx context.Context, b *bot.Bot, pending *pendingInvestPhoto) {
	h.investPhotoMu.Lock()
	delete(h.investPhotos, pending.token)
	if h.investPhotoLatest[pending.userID] == pending.token {
		delete(h.investPhotoLatest, pending.userID)
	}
	h.investPhotoMu.Unlock()
	if _, err := b.EditMessageReplyMarkup(ctx, &bot.EditMessageReplyMarkupParams{ChatID: pending.chatID, MessageID: pending.messageID}); err != nil {
		h.logger.Warn("не удалось убрать кнопки покупки по фото", "error", withoutURL(err))
	}
}

func (h *Handler) completeInvestmentPhotoPurchase(ctx context.Context, b *bot.Bot, pending *pendingInvestPhoto, accountName string) {
	if h.investments == nil {
		h.finishInvestPhoto(ctx, b, pending)
		h.sendWithMenu(ctx, b, pending.chatID, textUnavailable)
		return
	}
	var accountID *int64
	if accountName != "" {
		if h.service == nil {
			h.investPhotoMu.Lock()
			pending.processing = false
			h.investPhotoMu.Unlock()
			h.sendWithMenu(ctx, b, pending.chatID, textUnavailable)
			return
		}
		account, err := h.service.FindAccount(ctx, pending.userID, accountName)
		if err != nil {
			h.investPhotoMu.Lock()
			pending.processing = false
			h.investPhotoMu.Unlock()
			if errors.Is(err, domain.ErrValidation) {
				h.sendWithMenu(ctx, b, pending.chatID, strings.TrimPrefix(err.Error(), domain.ErrValidation.Error()+": "))
			} else {
				h.logger.Error("не удалось найти счёт для покупки по фото", "error", err, "user_id", pending.userID)
				h.sendWithMenu(ctx, b, pending.chatID, textUnavailable)
			}
			return
		}
		accountID = &account.ID
	} else if pending.purchase.account != nil {
		accountID = pending.purchase.account
	} else if pending.purchase.costCurrency == domain.USD && h.service != nil {
		accounts, err := h.service.CurrencyAccounts(ctx, pending.userID, pending.purchase.accountCurrency())
		if err != nil {
			h.investPhotoMu.Lock()
			pending.processing = false
			h.investPhotoMu.Unlock()
			h.logger.Error("не удалось выбрать счёт для покупки по фото", "error", err, "user_id", pending.userID)
			h.sendWithMenu(ctx, b, pending.chatID, textUnavailable)
			return
		}
		switch len(accounts) {
		case 0:
		case 1:
			accountID = &accounts[0].ID
		default:
			h.investPhotoMu.Lock()
			pending.processing = false
			h.investPhotoMu.Unlock()
			h.sendWithMenu(ctx, b, pending.chatID, textPhotoTradePickAccountText)
			return
		}
	}
	holding, err := h.investments.CreateHoldingOfGuessedType(ctx, domain.CreateHolding{
		UserID:       pending.userID,
		Ticker:       pending.purchase.rawTicker,
		Quantity:     pending.purchase.quantity,
		Cost:         pending.purchase.cost,
		CostCurrency: pending.purchase.costCurrency,
		Comment:      pending.purchase.comment,
		AccountID:    accountID,
	})
	if err != nil {
		if errors.Is(err, domain.ErrDuplicate) {
			h.finishInvestPhoto(ctx, b, pending)
			h.sendWithMenu(ctx, b, pending.chatID, textPhotoTradeDuplicate)
			return
		}
		h.investPhotoMu.Lock()
		pending.processing = false
		h.investPhotoMu.Unlock()
		if errors.Is(err, domain.ErrValidation) {
			h.sendWithMenu(ctx, b, pending.chatID, strings.TrimPrefix(err.Error(), domain.ErrValidation.Error()+": "))
		} else {
			h.logger.Error("не удалось записать покупку по фото", "error", err, "user_id", pending.userID)
			h.sendWithMenu(ctx, b, pending.chatID, textUnavailable)
		}
		return
	}
	h.finishInvestPhoto(ctx, b, pending)
	costStr := money(holding.Cost, string(holding.CostCurrency))
	if holding.AccountID == nil || *holding.AccountID == 0 {
		h.sendWithMenu(ctx, b, pending.chatID, fmt.Sprintf(textPhotoTradeSaved, quantity(holding.Quantity), holding.Ticker, costStr, domain.MainAccountName))
		return
	}
	if h.service != nil {
		account, err := h.service.Account(ctx, pending.userID, holding.AccountID)
		if err == nil && account.Name != "" {
			h.sendWithMenu(ctx, b, pending.chatID, fmt.Sprintf(textPhotoTradeSaved, quantity(holding.Quantity), holding.Ticker, costStr, account.Name))
			return
		}
		if err != nil {
			h.logger.Warn("не удалось загрузить счёт покупки по фото", "user_id", pending.userID, "error", err)
		}
	}
	h.sendWithMenu(ctx, b, pending.chatID, fmt.Sprintf(textPhotoTradeSavedNoAccount, quantity(holding.Quantity), holding.Ticker, costStr))
}
