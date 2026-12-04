package telegram

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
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
	boughtAt     time.Time
	paidUnit     string
	comment      string
	account      *int64
}

type investmentPhotoSale struct {
	rawTicker       string
	quantity        domain.Quantity
	proceeds        domain.Money
	currency        domain.Currency
	accountCurrency string
	soldAt          time.Time
	comment         string
	account         *int64
}

type pendingInvestPhoto struct {
	token      string
	userID     int64
	chatID     int64
	messageID  int
	until      time.Time
	purchase   investmentPhotoPurchase
	sale       *investmentPhotoSale
	processing bool
}

func investmentPhotoText(photo assistant.InvestmentPhoto, confirmable, pickAccount bool, lang string) string {
	switch photo.Kind {
	case "journal":
		lines := []string{langText(textPhotoTradeJournal, textPhotoTradeJournalEN, lang)}
		direction := ""
		switch photo.Direction {
		case "buy":
			direction = "Buy"
		case "sell":
			direction = "Sell"
		}
		for _, field := range [][2]string{
			{langText(textPhotoTradeContract, textPhotoTradeContractEN, lang), photo.Contract},
			{langText(textPhotoTradeDirection, textPhotoTradeDirectionEN, lang), direction},
			{langText(textPhotoTradeCashFlow, textPhotoTradeCashFlowEN, lang), photo.CashFlow},
			{langText(textPhotoTradePosition, textPhotoTradePositionEN, lang), photo.Position},
			{langText(textPhotoTradeExecution, textPhotoTradeExecutionEN, lang), photo.UnitPrice},
		} {
			if field[1] != "" {
				lines = append(lines, field[0]+" — "+field[1])
			}
		}
		asset := langText(textPhotoCoins, textPhotoCoinsEN, lang)
		for _, amount := range []string{photo.UnitPrice, photo.CashFlow} {
			if _, currency, ok := strings.Cut(amount, " "); ok {
				if base, found := investmentPhotoContractBase(photo.Contract, currency); found {
					asset = base
					break
				}
			}
		}
		return strings.Join(append(lines, "", fmt.Sprintf(langText(textPhotoTradeJournalCheck, textPhotoTradeJournalCheckEN, lang), asset)), "\n")
	case "balances":
		lines := []string{langText(textPhotoBalances, textPhotoBalancesEN, lang)}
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
		side := langText(textPhotoBuy, textPhotoBuyEN, lang)
		if photo.Kind == "sell" {
			side = langText(textPhotoSell, textPhotoSellEN, lang)
		}
		status, next := langText(textPhotoTradeUnknown, textPhotoTradeUnknownEN, lang), langText(textPhotoTradeCheck, textPhotoTradeCheckEN, lang)
		switch photo.Status {
		case "preview":
			status = langText(textPhotoTradePreview, textPhotoTradePreviewEN, lang)
		case "pending":
			status = langText(textPhotoTradePending, textPhotoTradePendingEN, lang)
		case "filled":
			status, next = langText(textPhotoTradeFilled, textPhotoTradeFilledEN, lang), langText(textPhotoTradeRecord, textPhotoTradeRecordEN, lang)
		case "closed":
			status, next = langText(textPhotoTradeClosed, textPhotoTradeClosedEN, lang), ""
		}
		if confirmable {
			switch {
			case photo.Kind == "sell" && pickAccount && photo.Status == "filled":
				next = langText(textPhotoTradePickSaleAccount, textPhotoTradePickSaleAccountEN, lang)
			case photo.Kind == "sell" && pickAccount:
				next = langText(textPhotoTradePickAccount, textPhotoTradePickAccountEN, lang)
			case photo.Kind == "sell" && photo.Status == "filled":
				next = langText(textPhotoTradeConfirmSaleFilled, textPhotoTradeConfirmSaleFilledEN, lang)
			case pickAccount && photo.Status == "filled":
				next = langText(textPhotoTradePickAccountFilled, textPhotoTradePickAccountFilledEN, lang)
			case pickAccount:
				next = langText(textPhotoTradePickAccount, textPhotoTradePickAccountEN, lang)
			case photo.Status == "filled":
				next = langText(textPhotoTradeConfirmFilled, textPhotoTradeConfirmFilledEN, lang)
			default:
				next = langText(textPhotoTradeConfirm, textPhotoTradeConfirmEN, lang)
			}
		}
		lines := []string{}
		if !confirmable {
			lines = append(lines, side+" · "+status)
		}
		fields := [][2]string{
			{langText(textPhotoTradeDate, textPhotoTradeDateEN, lang), photo.Date},
			{langText(textPhotoTradeUnitPrice, textPhotoTradeUnitPriceEN, lang), photo.UnitPrice},
			{langText(textPhotoTradeFee, textPhotoTradeFeeEN, lang), photo.Fee},
		}
		if photo.Kind == "sell" {
			fields = append([][2]string{{langText(textPhotoTradeSold, textPhotoTradeSoldEN, lang), photo.Paid}, {langText(textPhotoTradeSaleReceived, textPhotoTradeSaleReceivedEN, lang), photo.Received}}, fields...)
		} else {
			fields = append([][2]string{{langText(textPhotoTradePaid, textPhotoTradePaidEN, lang), photo.Paid}, {langText(textPhotoTradeReceived, textPhotoTradeReceivedEN, lang), photo.Received}}, fields...)
		}
		for _, field := range fields {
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
	if photo.Kind != "buy" || photo.Status == "closed" {
		return investmentPhotoPurchase{}, false
	}
	if photo.Received == "" && (photo.Status != "filled" || photo.Paid == "" || photo.UnitPrice == "" || photo.Contract == "") {
		return investmentPhotoPurchase{}, false
	}
	var cost domain.Money
	var costCurrency domain.Currency
	var paidRaw string
	var priceDec int64
	upperPaid := "USD"
	switch {
	case photo.Paid != "":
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
	case photo.Status == "filled" && photo.UnitPrice != "":
		priceRaw, priceUnit, ok := strings.Cut(photo.UnitPrice, " ")
		if !ok {
			return investmentPhotoPurchase{}, false
		}
		upperPaid = strings.ToUpper(strings.TrimSpace(priceUnit))
		switch upperPaid {
		case "USD", "$", "USDT", "USDC":
			costCurrency = domain.USD
		case "RUB", "RUR", "₽":
			costCurrency = domain.RUB
		default:
			return investmentPhotoPurchase{}, false
		}
		var err error
		priceDec, err = domain.ParseDecimal(priceRaw)
		if err != nil || priceDec <= 0 {
			return investmentPhotoPurchase{}, false
		}
	case photo.Status == "filled":
		costCurrency = domain.USD
	default:
		return investmentPhotoPurchase{}, false
	}
	var rawTicker string
	var qty domain.Quantity
	if photo.Received != "" {
		recvRaw, recvTicker, ok := strings.Cut(photo.Received, " ")
		if !ok {
			return investmentPhotoPurchase{}, false
		}
		rawTicker = strings.TrimSpace(recvTicker)
		ticker := strings.ToUpper(rawTicker)
		if !investPhotoTickerPattern.MatchString(ticker) || investPhotoFiatCurrencies[ticker] {
			return investmentPhotoPurchase{}, false
		}
		recvDec, err := domain.ParseDecimal(recvRaw)
		if err != nil || recvDec <= 0 {
			return investmentPhotoPurchase{}, false
		}
		qty = domain.Quantity(recvDec)
	} else {
		priceRaw, priceUnit, ok := strings.Cut(photo.UnitPrice, " ")
		_, paidAccountCurrency, okPaidUnit := investmentPhotoCurrency(upperPaid)
		_, priceAccountCurrency, okPriceUnit := investmentPhotoCurrency(priceUnit)
		if !ok || !okPaidUnit || !okPriceUnit || priceAccountCurrency != paidAccountCurrency {
			return investmentPhotoPurchase{}, false
		}
		rawTicker, ok = investmentPhotoContractBase(photo.Contract, priceUnit)
		if !ok {
			return investmentPhotoPurchase{}, false
		}
		paidRat, okPaid := investmentPhotoDecimal(paidRaw)
		priceRat, okPrice := investmentPhotoDecimal(priceRaw)
		if !okPaid || !okPrice {
			return investmentPhotoPurchase{}, false
		}
		qty, ok = investmentPhotoQuantity(paidRat, priceRat)
		if !ok {
			return investmentPhotoPurchase{}, false
		}
	}
	if priceDec > 0 {
		cost = domain.Value(qty, domain.Price(priceDec))
		if cost <= 0 || !cost.Valid() {
			return investmentPhotoPurchase{}, false
		}
	}
	var comment string
	if photo.Paid == "" && priceDec == 0 {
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
		quantity:     qty,
		cost:         cost,
		costCurrency: costCurrency,
		paidUnit:     upperPaid,
		comment:      comment,
	}, true
}

func parseInvestmentPhotoSale(photo assistant.InvestmentPhoto) (*investmentPhotoSale, bool) {
	if photo.Kind != "sell" || photo.Status != "filled" {
		return nil, false
	}
	if photo.Paid == "" {
		if photo.Received == "" || photo.UnitPrice == "" || photo.Contract == "" {
			return nil, false
		}
	} else if photo.Received == "" && photo.UnitPrice == "" {
		return nil, false
	}
	received := photo.Received
	if received == "" {
		received = photo.UnitPrice
	}
	proceedsRaw, proceedsUnit, ok := strings.Cut(received, " ")
	if !ok {
		return nil, false
	}
	currency, accountCurrency, ok := investmentPhotoCurrency(proceedsUnit)
	if !ok {
		return nil, false
	}
	proceeds, ok := investmentPhotoDecimal(proceedsRaw)
	if !ok {
		return nil, false
	}
	var rawTicker string
	var qty domain.Quantity
	if photo.Paid != "" {
		quantityRaw, tickerRaw, found := strings.Cut(photo.Paid, " ")
		ticker := strings.ToUpper(strings.TrimSpace(tickerRaw))
		if !found || !investPhotoTickerPattern.MatchString(ticker) || investPhotoFiatCurrencies[ticker] {
			return nil, false
		}
		parsedQty, err := domain.ParseDecimal(quantityRaw)
		if err != nil || parsedQty <= 0 {
			return nil, false
		}
		rawTicker = strings.TrimSpace(tickerRaw)
		qty = domain.Quantity(parsedQty)
		if photo.Received == "" {
			quantityRat, valid := investmentPhotoDecimal(quantityRaw)
			if !valid {
				return nil, false
			}
			proceeds.Mul(proceeds, quantityRat)
		}
	} else {
		priceRaw, priceUnit, found := strings.Cut(photo.UnitPrice, " ")
		_, priceAccountCurrency, validUnit := investmentPhotoCurrency(priceUnit)
		if !found || !validUnit || priceAccountCurrency != accountCurrency {
			return nil, false
		}
		rawTicker, ok = investmentPhotoContractBase(photo.Contract, priceUnit)
		if !ok {
			return nil, false
		}
		priceRat, valid := investmentPhotoDecimal(priceRaw)
		if !valid {
			return nil, false
		}
		qty, ok = investmentPhotoQuantity(proceeds, priceRat)
		if !ok {
			return nil, false
		}
	}
	var comment string
	if photo.Fee != "" {
		feeRaw, feeUnit, found := strings.Cut(photo.Fee, " ")
		_, feeAccountCurrency, validFee := investmentPhotoCurrency(feeUnit)
		if !found || !validFee || feeAccountCurrency != accountCurrency {
			return nil, false
		}
		fee, valid := investmentPhotoDecimal(feeRaw)
		if !valid || fee.Cmp(proceeds) >= 0 {
			return nil, false
		}
		proceeds.Sub(proceeds, fee)
		comment = budget.WithNote(comment, "комиссия "+strings.ReplaceAll(photo.Fee, ".", ","))
	}
	proceedsMoney, valid := investmentPhotoMoney(proceeds)
	if !valid {
		return nil, false
	}
	return &investmentPhotoSale{
		rawTicker:       rawTicker,
		quantity:        qty,
		proceeds:        proceedsMoney,
		currency:        currency,
		accountCurrency: accountCurrency,
		comment:         comment,
	}, true
}

func investmentPhotoContractBase(contract, quoteUnit string) (string, bool) {
	contract = strings.ToUpper(strings.TrimSpace(contract))
	quote := strings.ToUpper(strings.TrimSpace(quoteUnit))
	switch quote {
	case "$":
		quote = "USD"
	case "₽", "RUR":
		quote = "RUB"
	}
	if contract == "" || quote == "" {
		return "", false
	}
	base, found := strings.CutSuffix(contract, quote)
	if !found {
		return "", false
	}
	base = strings.TrimRight(base, "/-_")
	if base == "" || base == quote || !investPhotoTickerPattern.MatchString(base) || investPhotoFiatCurrencies[base] {
		return "", false
	}
	return base, true
}

func investmentPhotoQuantity(amount, unitPrice *big.Rat) (domain.Quantity, bool) {
	if amount == nil || unitPrice == nil || amount.Sign() <= 0 || unitPrice.Sign() <= 0 {
		return 0, false
	}
	scaled := new(big.Rat).Quo(amount, unitPrice)
	scaled.Mul(scaled, big.NewRat(int64(moneyDecimalUnit), 1))
	whole, remainder := new(big.Int).QuoRem(scaled.Num(), scaled.Denom(), new(big.Int))
	if new(big.Int).Lsh(remainder, 1).Cmp(scaled.Denom()) >= 0 {
		whole.Add(whole, big.NewInt(1))
	}
	if whole.Sign() <= 0 || !whole.IsInt64() {
		return 0, false
	}
	return domain.Quantity(whole.Int64()), true
}

func investmentPhotoCurrency(unit string) (domain.Currency, string, bool) {
	switch strings.ToUpper(strings.TrimSpace(unit)) {
	case "USD", "$":
		return domain.USD, "USD", true
	case "USDT":
		return domain.USD, "USDT", true
	case "USDC":
		return domain.USD, "USDC", true
	case "RUB", "RUR", "₽":
		return domain.RUB, "RUB", true
	default:
		return "", "", false
	}
}

func investmentPhotoDecimal(value string) (*big.Rat, bool) {
	amount, ok := new(big.Rat).SetString(strings.ReplaceAll(value, ",", "."))
	return amount, ok && amount.Sign() > 0
}

func investmentPhotoMoney(amount *big.Rat) (domain.Money, bool) {
	cents := new(big.Rat).Mul(amount, big.NewRat(100, 1))
	whole, remainder := new(big.Int).QuoRem(cents.Num(), cents.Denom(), new(big.Int))
	if new(big.Int).Lsh(remainder, 1).Cmp(cents.Denom()) >= 0 {
		whole.Add(whole, big.NewInt(1))
	}
	if !whole.IsInt64() {
		return 0, false
	}
	money := domain.Money(whole.Int64())
	return money, money.Valid()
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
	lang := h.language(ctx, m.From.ID)
	purchase, confirmable := parseInvestmentPhotoPurchase(photo)
	var sale *investmentPhotoSale
	if photo.Kind == "sell" {
		sale, confirmable = parseInvestmentPhotoSale(photo)
	}
	confirmable = confirmable && h.investments != nil
	if confirmable && photo.Date != "" {
		date, err := h.investments.ParseDate(photo.Date)
		if err != nil {
			h.sendWithMenu(ctx, b, m.Chat.ID, langText(textPhotoTradeDateUnreadable, textPhotoTradeDateUnreadableEN, lang))
			return
		}
		if sale != nil {
			sale.soldAt = date
		} else {
			purchase.boughtAt = date
		}
	}
	var choices []domain.Account
	var currency domain.Currency
	accountCurrency := ""
	if sale != nil {
		currency, accountCurrency = sale.currency, sale.accountCurrency
	} else {
		currency, accountCurrency = purchase.costCurrency, purchase.accountCurrency()
	}
	if confirmable && currency == domain.USD && h.service != nil {
		accounts, err := h.service.CurrencyAccounts(ctx, m.From.ID, accountCurrency)
		if err != nil {
			h.logger.Warn("не удалось загрузить счета для сделки по фото", "user_id", m.From.ID, "error", err)
		} else if len(accounts) > 1 {
			choices = accounts
		}
	}
	displayPhoto := photo
	if confirmable {
		if sale != nil && displayPhoto.Paid == "" {
			displayPhoto.Paid = "≈ " + sale.quantity.String() + " " + sale.rawTicker
		} else if sale == nil && displayPhoto.Received == "" {
			displayPhoto.Received = "≈ " + purchase.quantity.String() + " " + purchase.rawTicker
		}
	}
	text := investmentPhotoText(displayPhoto, confirmable, len(choices) > 0, lang)
	if strings.TrimSpace(text) == "" {
		text = langText(textPhotoUnreadable, textPhotoUnreadableEN, lang)
		confirmable = false
	}
	body := strings.TrimSpace(text)
	if !confirmable {
		body = langText(textPhotoNotSaved, textPhotoNotSavedEN, lang) + "\n" + body
	}
	if !confirmable {
		h.sendWithMenu(ctx, b, m.Chat.ID, body)
		return
	}
	var random [12]byte
	if _, err := rand.Read(random[:]); err != nil {
		h.logger.Error("не удалось подготовить подтверждение сделки по фото", "error", err)
		h.sendWithMenu(ctx, b, m.Chat.ID, body)
		return
	}
	token := base64.RawURLEncoding.EncodeToString(random[:])
	rows := [][]models.InlineKeyboardButton{{{Text: langText(buttonPhotoTradeSave, buttonPhotoTradeSaveEN, lang), CallbackData: investPhotoCallbackPrefix + token + ":save"}}}
	if len(choices) > 0 {
		rows = rows[:0]
		for _, account := range choices {
			rows = append(rows, []models.InlineKeyboardButton{{Text: "✅ " + account.Name, CallbackData: fmt.Sprintf("%s%s:save:%d", investPhotoCallbackPrefix, token, account.ID)}})
		}
	}
	rows = append(rows, []models.InlineKeyboardButton{{Text: langText(buttonPhotoCancel, buttonPhotoCancelEN, lang), CallbackData: investPhotoCallbackPrefix + token + ":cancel"}})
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
		sale:      sale,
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
	lang := h.language(ctx, q.From.ID)
	if !strings.HasPrefix(q.Data, investPhotoCallbackPrefix) {
		return false
	}
	parts := strings.Split(q.Data, ":")
	if len(parts) < 3 || len(parts) > 4 || parts[2] != "save" && parts[2] != "cancel" || len(parts) == 4 && parts[2] != "save" {
		h.answer(ctx, b, q.ID, langText(textPhotoTradeExpired, textPhotoTradeExpiredEN, lang), true)
		return true
	}
	now := time.Now()
	h.investPhotoMu.Lock()
	pending := h.investPhotos[parts[1]]
	if pending == nil {
		h.investPhotoMu.Unlock()
		h.answer(ctx, b, q.ID, langText(textPhotoTradeExpired, textPhotoTradeExpiredEN, lang), true)
		return true
	}
	validOwner := q.Message.Message != nil && q.Message.Message.Chat.Type == models.ChatTypePrivate &&
		q.From.ID == pending.userID && q.Message.Message.Chat.ID == pending.chatID && q.Message.Message.ID == pending.messageID
	if !validOwner {
		h.investPhotoMu.Unlock()
		h.answer(ctx, b, q.ID, langText(textPhotoAuthorOnly, textPhotoAuthorOnlyEN, lang), true)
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
		h.answer(ctx, b, q.ID, langText(textPhotoTradeExpired, textPhotoTradeExpiredEN, lang), true)
		return true
	}
	pending.processing = true
	h.investPhotoMu.Unlock()

	if h.feedbackActive(ctx, q.From.ID) {
		h.investPhotoMu.Lock()
		pending.processing = false
		h.investPhotoMu.Unlock()
		h.answer(ctx, b, q.ID, langText(textPhotoFinishFeedback, textPhotoFinishFeedbackEN, lang), true)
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
		if pending.sale != nil {
			h.sendWithMenu(requestCtx, b, pending.chatID, langText(textPhotoSaleCanceled, textPhotoSaleCanceledEN, lang))
		} else {
			h.sendWithMenu(requestCtx, b, pending.chatID, langText(textPhotoTradeCanceled, textPhotoTradeCanceledEN, lang))
		}
		return true
	}
	if h.service != nil {
		if err := h.service.UpsertUser(requestCtx, q.From.ID, fullName(q.From.FirstName, q.From.LastName)); err != nil {
			h.investPhotoMu.Lock()
			pending.processing = false
			h.investPhotoMu.Unlock()
			h.logger.Error("не удалось сохранить данные пользователя Telegram", "error", err)
			h.sendWithMenu(requestCtx, b, pending.chatID, langText(textUnavailable, textUnavailableEN, lang))
			return true
		}
	}
	if len(parts) == 4 {
		id, err := strconv.ParseInt(parts[3], 10, 64)
		if err != nil {
			h.investPhotoMu.Lock()
			pending.processing = false
			h.investPhotoMu.Unlock()
			h.sendWithMenu(requestCtx, b, pending.chatID, langText(textPhotoTradeExpired, textPhotoTradeExpiredEN, lang))
			return true
		}
		if pending.sale != nil {
			pending.sale.account = &id
		} else {
			pending.purchase.account = &id
		}
	}
	h.completeInvestmentPhotoTrade(requestCtx, b, pending, "")
	return true
}

func (h *Handler) handleInvestmentPhotoText(ctx context.Context, b *bot.Bot, m *models.Message) bool {
	lang := h.language(ctx, m.From.ID)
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
		if candidate.sale != nil {
			h.sendWithMenu(ctx, b, candidate.chatID, langText(textPhotoSaleCanceled, textPhotoSaleCanceledEN, lang))
		} else {
			h.sendWithMenu(ctx, b, candidate.chatID, langText(textPhotoTradeCanceled, textPhotoTradeCanceledEN, lang))
		}
		return true
	}
	h.completeInvestmentPhotoTrade(ctx, b, candidate, accountName)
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
		h.logger.Warn("не удалось убрать кнопки сделки по фото", "error", withoutURL(err))
	}
}

func (h *Handler) completeInvestmentPhotoTrade(ctx context.Context, b *bot.Bot, pending *pendingInvestPhoto, accountName string) {
	lang := h.language(ctx, pending.userID)
	if h.investments == nil {
		h.finishInvestPhoto(ctx, b, pending)
		h.sendWithMenu(ctx, b, pending.chatID, langText(textUnavailable, textUnavailableEN, lang))
		return
	}
	var accountID *int64
	currency := pending.purchase.costCurrency
	accountCurrency := pending.purchase.accountCurrency()
	requestedAccount := pending.purchase.account
	if pending.sale != nil {
		currency = pending.sale.currency
		accountCurrency = pending.sale.accountCurrency
		requestedAccount = pending.sale.account
	}
	if accountName != "" {
		if h.service == nil {
			h.investPhotoMu.Lock()
			pending.processing = false
			h.investPhotoMu.Unlock()
			h.sendWithMenu(ctx, b, pending.chatID, langText(textUnavailable, textUnavailableEN, lang))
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
				h.logger.Error("не удалось найти счёт для сделки по фото", "error", err, "user_id", pending.userID)
				h.sendWithMenu(ctx, b, pending.chatID, langText(textUnavailable, textUnavailableEN, lang))
			}
			return
		}
		accountID = &account.ID
	} else if requestedAccount != nil {
		accountID = requestedAccount
	} else if currency == domain.USD && h.service != nil {
		accounts, err := h.service.CurrencyAccounts(ctx, pending.userID, accountCurrency)
		if err != nil {
			h.investPhotoMu.Lock()
			pending.processing = false
			h.investPhotoMu.Unlock()
			h.logger.Error("не удалось выбрать счёт для сделки по фото", "error", err, "user_id", pending.userID)
			h.sendWithMenu(ctx, b, pending.chatID, langText(textUnavailable, textUnavailableEN, lang))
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
			if pending.sale != nil {
				h.sendWithMenu(ctx, b, pending.chatID, langText(textPhotoSalePickAccountText, textPhotoSalePickAccountTextEN, lang))
			} else {
				h.sendWithMenu(ctx, b, pending.chatID, langText(textPhotoTradePickAccountText, textPhotoTradePickAccountTextEN, lang))
			}
			return
		}
	}
	var holding domain.Holding
	var sale domain.HoldingSale
	var err error
	if pending.sale != nil {
		sale, err = h.investments.SellHolding(ctx, domain.CreateHoldingSale{
			UserID:    pending.userID,
			Ticker:    pending.sale.rawTicker,
			Quantity:  pending.sale.quantity,
			Proceeds:  pending.sale.proceeds,
			Currency:  pending.sale.currency,
			SoldAt:    pending.sale.soldAt,
			Comment:   pending.sale.comment,
			AccountID: accountID,
		})
	} else {
		holding, err = h.investments.CreateHoldingOfGuessedType(ctx, domain.CreateHolding{
			UserID:       pending.userID,
			Ticker:       pending.purchase.rawTicker,
			Quantity:     pending.purchase.quantity,
			Cost:         pending.purchase.cost,
			CostCurrency: pending.purchase.costCurrency,
			BoughtAt:     pending.purchase.boughtAt,
			Comment:      pending.purchase.comment,
			AccountID:    accountID,
		})
	}
	if err != nil {
		if errors.Is(err, domain.ErrDuplicate) {
			h.finishInvestPhoto(ctx, b, pending)
			if pending.sale != nil {
				h.sendWithMenu(ctx, b, pending.chatID, langText(textPhotoSaleDuplicate, textPhotoSaleDuplicateEN, lang))
			} else {
				h.sendWithMenu(ctx, b, pending.chatID, langText(textPhotoTradeDuplicate, textPhotoTradeDuplicateEN, lang))
			}
			return
		}
		h.investPhotoMu.Lock()
		pending.processing = false
		h.investPhotoMu.Unlock()
		if errors.Is(err, domain.ErrValidation) {
			h.sendWithMenu(ctx, b, pending.chatID, strings.TrimPrefix(err.Error(), domain.ErrValidation.Error()+": "))
		} else {
			if pending.sale != nil {
				h.logger.Error("не удалось записать продажу по фото", "error", err, "user_id", pending.userID)
			} else {
				h.logger.Error("не удалось записать покупку по фото", "error", err, "user_id", pending.userID)
			}
			h.sendWithMenu(ctx, b, pending.chatID, langText(textUnavailable, textUnavailableEN, lang))
		}
		return
	}
	h.finishInvestPhoto(ctx, b, pending)
	accountNameResult := h.investmentPhotoAccountName(ctx, pending.userID, accountID)
	if pending.sale != nil {
		proceeds := money(sale.Proceeds, string(sale.Currency))
		if accountNameResult != "" {
			h.sendWithMenu(ctx, b, pending.chatID, fmt.Sprintf(langText(textPhotoSaleSaved, textPhotoSaleSavedEN, lang), quantity(sale.Quantity), sale.Ticker, proceeds, accountNameResult))
			return
		}
		h.sendWithMenu(ctx, b, pending.chatID, fmt.Sprintf(langText(textPhotoSaleSavedNoAccount, textPhotoSaleSavedNoAccountEN, lang), quantity(sale.Quantity), sale.Ticker, proceeds))
		return
	}
	cost := money(holding.Cost, string(holding.CostCurrency))
	if accountNameResult != "" {
		h.sendWithMenu(ctx, b, pending.chatID, fmt.Sprintf(langText(textPhotoTradeSaved, textPhotoTradeSavedEN, lang), quantity(holding.Quantity), holding.Ticker, cost, accountNameResult))
		return
	}
	h.sendWithMenu(ctx, b, pending.chatID, fmt.Sprintf(langText(textPhotoTradeSavedNoAccount, textPhotoTradeSavedNoAccountEN, lang), quantity(holding.Quantity), holding.Ticker, cost))
}

func (h *Handler) investmentPhotoAccountName(ctx context.Context, userID int64, accountID *int64) string {
	if accountID == nil || *accountID == 0 {
		return domain.MainAccountName
	}
	if h.service == nil {
		return ""
	}
	account, err := h.service.Account(ctx, userID, accountID)
	if err != nil {
		h.logger.Warn("не удалось загрузить счёт сделки по фото", "user_id", userID, "error", err)
		return ""
	}
	return account.Name
}
