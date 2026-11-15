package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const (
	replyTransferSource              = "С какого счёта списать деньги?"
	replyTransferMissingSource       = "Не нашёл счёт списания. Укажи существующий счёт или сначала заведи его с верным остатком."
	replyTransferDestination         = "На какой счёт зачислить деньги? Если его ещё нет, укажи название и валюту."
	replyTransferDestinationCurrency = "Не нашёл счёт зачисления. В какой валюте его завести?"
	replyTransferCreateAccount       = "Счёта «%s» (%s) ещё нет. Создать его и записать перевод: %s с «%s» → %s?%s\nОтветь «Да» или «Отмена». Пока ничего не записано."
	replyTransferNoPending           = "Нет перевода, для которого нужно создать счёт. Пришли данные перевода ещё раз."
	replyTransferCanceled            = "Счёт и перевод не созданы."
	replyTransferInvalid             = "Перевод не записан: %s"
	replyTransferSaved               = "Перевод записан: «%s» · %s → «%s» · %s."
	replyTransferFee                 = "\nКомиссия: %s."
	replyTransferDifference          = "\nКурсовая разница с учётом комиссии: %s."
	replyTransferUSDTAsUSD           = "\nUSDT учтён на долларовом счёте 1:1."
	replyTransferUSDTCredit          = "%s (на счёте %s)"
	replyTransferAmounts             = "Укажи положительные суммы списания и зачисления с точностью до двух знаков после запятой."
	replyTransferFeeCurrency         = "Укажи точную комиссию в валюте счёта списания или суммы, которые фактически списали и зачислили."
)

var transferAmountPattern = regexp.MustCompile(`(?i)([₽$€₾₸֏₺฿£])?[ \t]*([-−]?\d+(?:[ \x{00a0}\x{202f}]\d{3})*(?:[.,]\d+)?)(?:[ \t]*([кk])[ \t]+)?[ \t]*([₽$€₾₸֏₺฿£]|[\p{L}₮]+)?`)
var exchangeTarget = regexp.MustCompile(`(?i)(?:^|\s)на\s+(?:(?:сч[её]т|кошел[её]к)\s+)?([^,;:→]+?)\s*(?:[,;:→]|\s+получ\p{L}*|\s+пришло|\s+зачисл\p{L}*|\s+за\s*$|$)`)
var exchangeSource = regexp.MustCompile(`(?i)\s(?:со?|из)\s+(?:(?:сч[её]та|кошелька|карты)\s+)?([^,;:→]+?)\s*$`)
var transferFeePrefix = regexp.MustCompile(`(?i)(?:комисси\p{L}*|сбор)\s*[:=]?\s*$`)
var transferRatePrefix = regexp.MustCompile(`(?i)курс\p{L}*\s*[:=]?\s*$`)
var extraTransferInstruction = regexp.MustCompile(`(?i)(?:^|[ ,])(?:и|ещ[её])\s+(?:запиш|добав|купил|потрат|оплат|перев|обмен|поменял)`)

type transferAmount struct {
	amount   domain.Money
	currency string
	start    int
	end      int
}

func transferCurrency(text string) string {
	switch strings.ToLower(text) {
	case "usdt", "usd₮", "тезер", "тетер", "юсдт":
		return "USDT"
	}
	if c := mentionedCurrency(text); c != "" {
		return c
	}
	if text == strings.ToUpper(text) && budget.ValidCurrency(text) {
		return text
	}
	return ""
}

func transferAmounts(text string) ([]transferAmount, []transferAmount) {
	var amounts []transferAmount
	var fees []transferAmount
	last := 0
	for _, match := range transferAmountPattern.FindAllStringSubmatchIndex(text, -1) {
		part := func(i int) string {
			if match[2*i] < 0 {
				return ""
			}
			return text[match[2*i]:match[2*i+1]]
		}
		code := transferCurrency(part(1))
		if code == "" {
			code = transferCurrency(part(4))
		}
		prefix := text[last:match[0]]
		last = match[1]
		amount, err := domain.ParseMoneyOrZeroJSON(json.RawMessage(part(2) + part(3)))
		if err != nil {
			amount = -1
		}
		end := match[5]
		if match[9] >= 0 && transferCurrency(part(4)) != "" {
			end = match[9]
		}
		start := match[4]
		if match[2] >= 0 {
			start = match[2]
		}
		entry := transferAmount{amount: amount, currency: code, start: start, end: end}
		if transferFeePrefix.MatchString(prefix) {
			fees = append(fees, entry)
		} else if code != "" && !transferRatePrefix.MatchString(prefix) {
			amounts = append(amounts, entry)
		}
	}
	return amounts, fees
}

func singleExchange(text string, amounts []transferAmount) bool {
	return len(amounts) == 2 && amounts[0].currency != amounts[1].currency &&
		!strings.ContainsAny(text, "\n;?") &&
		!extraTransferInstruction.MatchString(text) &&
		containsStem(text, []string{"перев", "обмен", "поменял", "конверт"})
}

func statedTransferCurrency(text, hint string, amount domain.Money, amounts []transferAmount) string {
	hint = strings.ToUpper(strings.TrimSpace(hint))
	var found string
	for _, entry := range amounts {
		if entry.amount != amount {
			continue
		}
		if found != "" && entry.currency != found {
			return ""
		}
		found = entry.currency
	}
	if found != "" {
		return found
	}
	words := currencyTokens(text)
	for _, word := range words {
		if hint == "USDT" && transferCurrency(word) == hint {
			return hint
		}
	}
	if budget.ValidCurrency(hint) && currencyMentioned(text, words, hint) {
		return hint
	}
	return ""
}

func transferAccountName(text, name, currency string) string {
	words := func(s string) string {
		return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		}), " ")
	}
	if strings.EqualFold(name, domain.MainAccountName) && containsStem(text, []string{"основн"}) {
		return domain.MainAccountName
	}
	if strings.TrimSpace(name) == "" || strings.EqualFold(name, currency) {
		return ""
	}
	if strings.Contains(" "+words(text)+" ", " "+words(name)+" ") {
		return name
	}
	return ""
}

type transferDraft struct {
	input     domain.CreateTransfer
	usdtAsUSD bool
}

type recordedTransfer struct {
	domain.TransferResult
	USDTAsUSD bool `json:"usdt_as_usd,omitempty"`
}

type transferKey struct {
	from, to              int64
	amount, received, fee domain.Money
	date                  string
}

func savedTransferKey(tr domain.Transfer) transferKey {
	key := transferKey{amount: tr.Amount, received: tr.Received, fee: tr.Fee, date: tr.MadeAt.String()}
	if tr.FromAccountID != nil {
		key.from = *tr.FromAccountID
	}
	if tr.ToAccountID != nil {
		key.to = *tr.ToAccountID
	}
	return key
}

func (a *Agent) recordTransfer(ctx context.Context, args addTransferArgs, input domain.CreateTransfer) string {
	state := securityFrom(ctx)
	current := ownWords(userText(ctx))
	text := current
	if state != nil && state.transferText != "" {
		text = state.transferText
	}
	amounts, fees := transferAmounts(text)
	for _, amount := range amounts {
		if !amount.amount.Valid() {
			return askTransfer(state, text, replyTransferAmounts)
		}
	}
	fromCurrency := statedTransferCurrency(text, args.FromCurrency, input.Amount, amounts)
	toCurrency := statedTransferCurrency(text, args.ToCurrency, input.Received, amounts)
	if singleExchange(text, amounts) {
		from, to := amounts[0], amounts[1]
		if containsStem(text[:from.start], []string{"получил", "пришло", "зачисли"}) {
			from, to = to, from
		}
		input.Amount, input.Received = from.amount, to.amount
		fromCurrency, toCurrency = from.currency, to.currency
		fromClarified := text != current && transferAccountName(current, args.FromAccount, fromCurrency) != ""
		if source := exchangeSource.FindStringSubmatch(text[:from.start]); source != nil && !fromClarified {
			name := strings.Trim(strings.TrimSpace(source[1]), "«»\"")
			if strings.HasPrefix(strings.ToLower(name), "основн") {
				name = domain.MainAccountName
			}
			if name != "" && transferCurrency(name) != fromCurrency {
				args.FromAccount = name
			}
		}
		targetArea := text[amounts[0].end:amounts[1].start]
		toClarified := text != current && transferAccountName(current, args.ToAccount, toCurrency) != ""
		if target := exchangeTarget.FindStringSubmatch(targetArea); target != nil && !toClarified {
			name := strings.Trim(strings.TrimSpace(target[1]), "«»\"")
			if name != "" && transferCurrency(name) != toCurrency {
				args.ToAccount = name
			}
		}
	}
	fromName := transferAccountName(text, args.FromAccount, fromCurrency)
	toName := transferAccountName(text, args.ToAccount, toCurrency)
	if fromName == "" && fromCurrency == "" {
		return askTransfer(state, text, replyTransferSource)
	}
	from, err := a.expenses.ResolveTransferAccount(ctx, input.UserID, fromName, fromCurrency)
	if errors.Is(err, domain.ErrAccountNotFound) {
		return askTransfer(state, text, replyTransferMissingSource)
	}
	if err != nil {
		return transferFailure(state, text, err)
	}
	input.FromAccountID = from.ID
	if toName == "" && toCurrency == "" {
		return askTransfer(state, text, replyTransferDestination)
	}
	to, err := a.expenses.ResolveTransferAccount(ctx, input.UserID, toName, toCurrency)
	if errors.Is(err, domain.ErrAccountNotFound) {
		if toCurrency == "" {
			return askTransfer(state, text, replyTransferDestinationCurrency)
		}
		destinationCurrency := toCurrency
		if destinationCurrency == "USDT" {
			destinationCurrency = "USD"
		}
		if toName == "" {
			toName = destinationCurrency
		}
		input.Destination = &domain.CreateAccount{Name: toName, Currency: destinationCurrency}
		to.Currency = destinationCurrency
	} else if err != nil {
		return transferFailure(state, text, err)
	} else {
		input.ToAccountID = to.ID
	}
	if input.Received > 0 && !containsStem(text, []string{"курс"}) {
		input.Rate = 0
	}
	input.Fee = 0
	if len(fees) > 0 {
		fee := fees[0]
		if len(fees) != 1 || fee.amount < 0 || fee.currency != "" && fee.currency != from.Currency && fee.currency != fromCurrency {
			return askTransfer(state, text, replyTransferFeeCurrency)
		}
		input.Fee = fee.amount
		if containsStem(text, []string{"включая комис", "в том числе комис", "с учётом комис", "с учетом комис"}) {
			input.Amount -= fee.amount
		}
	} else if present(args.Fee) && containsStem(text, []string{"комисси", "сбор"}) &&
		!containsStem(text, []string{"без комисси", "без сбор"}) {
		return askTransfer(state, text, replyTransferFeeCurrency)
	}
	prepared, err := a.expenses.PrepareTransfer(ctx, input)
	if err != nil {
		return transferFailure(state, text, err)
	}
	input.MadeAt = prepared.MadeAt
	usdtAsUSD := fromCurrency == "USDT" && from.Currency == "USD" || toCurrency == "USDT" && to.Currency == "USD"
	if input.Destination != nil {
		if state == nil {
			return toolError(errors.New("создание счёта требует подтверждения"))
		}
		input.Received = prepared.Received
		state.next.transfer = &transferDraft{input: input, usdtAsUSD: usdtAsUSD}
		received := domain.MoneyText(prepared.Received, prepared.Destination.Currency)
		if toCurrency == "USDT" {
			received = fmt.Sprintf(replyTransferUSDTCredit, domain.MoneyText(prepared.Received, toCurrency), received)
		}
		return askTransfer(state, text, fmt.Sprintf(replyTransferCreateAccount,
			prepared.Destination.Name, prepared.Destination.Currency,
			domain.MoneyText(prepared.Amount, from.Currency), from.Name,
			received, transferFeeText(prepared.Fee, from.Currency)))
	}
	key := transferKey{from: input.FromAccountID, to: input.ToAccountID, amount: prepared.Amount,
		received: prepared.Received, fee: prepared.Fee, date: prepared.MadeAt.Format(domain.DateLayout)}
	if state != nil && state.transfers[key] {
		return encoded(map[string]bool{"transfer_duplicate": true})
	}
	result, err := a.expenses.CreateTransfer(ctx, input)
	if err != nil {
		return transferFailure(state, text, err)
	}
	return encoded(recordedTransfer{TransferResult: result, USDTAsUSD: usdtAsUSD})
}

func askTransfer(state *turnSecurity, text, reply string) string {
	if state != nil {
		state.transferReply = reply
		state.next.transferText = text
	}
	return toolError(errors.New(reply))
}

func transferFailure(state *turnSecurity, text string, err error) string {
	if errors.Is(err, domain.ErrValidation) {
		message := strings.TrimPrefix(err.Error(), domain.ErrValidation.Error()+": ")
		return askTransfer(state, text, fmt.Sprintf(replyTransferInvalid, message))
	}
	return toolError(err)
}

func transferFeeText(fee domain.Money, currency string) string {
	if fee != 0 {
		return fmt.Sprintf(replyTransferFee, domain.MoneyText(fee, currency))
	}
	return ""
}

func transferResultText(result recordedTransfer) string {
	tr := result.Transfer
	text := fmt.Sprintf(replyTransferSaved, tr.FromName, domain.MoneyText(tr.Amount, tr.FromCurrency), tr.ToName, domain.MoneyText(tr.Received, tr.ToCurrency))
	text += transferFeeText(tr.Fee, tr.FromCurrency)
	if tr.Loss != 0 {
		text += fmt.Sprintf(replyTransferDifference, domain.MoneyText(-tr.Loss, "RUB"))
	}
	if result.USDTAsUSD {
		text += replyTransferUSDTAsUSD
	}
	return text
}

func (a *Agent) confirmTransfer(ctx context.Context, userID int64, text string, state *turnSecurity, history []llm.Message, now time.Time) (string, bool) {
	confirmation := normalizedSelection(text)
	explicit := confirmation == "создай счет и запиши перевод"
	draft := state.transfer
	if !explicit && (draft == nil || confirmation != "да" && confirmation != "создай счет" &&
		confirmation != "да создай счет" && !cancelsDeletion(text)) {
		return "", false
	}
	messages := append(append([]llm.Message(nil), history...), llm.Message{Role: "user", Content: text})
	if draft == nil {
		return a.saveReply(userID, messages, replyTransferNoPending, now), true
	}
	if cancelsDeletion(text) {
		return a.saveReply(userID, messages, replyTransferCanceled, now), true
	}
	input := draft.input
	raw := a.persistentEffect(ctx, userID, "confirm_transfer:"+encoded(input), func(effectCtx context.Context) string {
		result, err := a.expenses.CreateTransfer(effectCtx, input)
		if err != nil {
			return toolError(err)
		}
		return encoded(recordedTransfer{TransferResult: result, USDTAsUSD: draft.usdtAsUSD})
	})
	var result recordedTransfer
	if err := json.Unmarshal([]byte(raw), &result); err == nil && result.Transfer.ID > 0 {
		state.observe(llm.ToolCall{Function: llm.Function{Name: "add_transfer"}}, raw)
		return a.saveReply(userID, messages, transferResultText(result), now), true
	}
	var failure struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal([]byte(raw), &failure); err == nil &&
		strings.Contains(failure.Error, domain.ErrValidation.Error()+": ") {
		_, message, _ := strings.Cut(failure.Error, domain.ErrValidation.Error()+": ")
		return a.saveReply(userID, messages, fmt.Sprintf(replyTransferInvalid, message), now), true
	}
	return a.saveReply(userID, messages, replyNotSaved, now), true
}
