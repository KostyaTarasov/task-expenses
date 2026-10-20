package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/KostyaTarasov/task-expenses/internal/llm"
	"github.com/KostyaTarasov/task-expenses/internal/service"
)

const investmentsPrompt = `
	Инвестиции: крипта (asset_type=crypto, тикеры BTC, ETH, TON, USDT…) и акции Мосбиржи (asset_type=stock, тикеры SBER, LKOH, GAZP, YDEX…). Тикер всегда латиницей. Покупку записывай через add_holding: «купил эфира на 580 долларов» — ticker=ETH, cost=580, cost_currency=USD (валюту сам не конвертируй); если количество не названо и покупка сегодня, не передавай quantity — оно посчитается по текущему курсу. «У меня 2.08 ETH» без цены покупки — передай quantity без cost, стоимость возьмётся по рынку; не требуй цену. Если названа одна общая сумма за несколько активов, не дели её сам — запиши активы без cost. Покупка крипты, акций или открытие вклада никогда не записываются расходом через add_expense, даже если пользователь так просит: это вложение, оно учитывается в капитале. Продажу части оформляй update_holding с новым количеством, полную продажу — delete_holding. Текущие цены, стоимость и прибыль бери только из get_portfolio. Вклады: add_deposit (rate — годовая ставка в процентах, payout — daily/monthly/quarterly/yearly/end; «ежедневно» — daily), list_deposits показывает накопленные проценты и дату следующей выплаты. Для вклада спроси дату открытия, если её не назвали: от неё зависят проценты и дата окончания; сегодняшнюю дату не подставляй. Вклад, открытый до начала учёта, отмечай before_start=true; если пользователь не помнит дату открытия — opened_date_unknown=true. Банк вклада всегда передавай в bank, если он упомянут («в альфа», «на Яндексе»). Если названа дата окончания («до 22 октября 2026»), передай её в maturity_at вместе со сроком — дату открытия не выдумывай. Банк, дату, ставку или срок существующего вклада меняй через update_deposit (id бери из list_deposits), не удаляя вклад. «Открыл вклад», «положил на вклад», «завёл накопительный счёт» — это всегда add_deposit, а не доход и не расход; если не названа ставка, спроси её. Выплаченные проценты по вкладам учитываются автоматически — не записывай их доходом. Покупка крипты или акций — это add_holding, а не расход. На вопросы «сколько у меня всего», «мой капитал» отвечай через get_net_worth. Вложения в акции, крипту и вклады не являются расходами: в бюджете (get_balance) они показаны отдельно как вложено. Стартовые накопления — никогда не доход и никогда не add_income: «стартовые накопления», «на начало учёта у меня…», «начальный остаток», «было до начала учёта» записывай только через set_opening_balance, дату начала учёта не спрашивай. Из накоплений, которые были до начала учёта, деньги на картах и наличные — set_opening_balance, а уже открытые вклады и купленные раньше активы — add_deposit и add_holding с их настоящей датой до начала учёта; если пользователь не помнит дату покупки, не выдумывай её — передай purchase_date_unknown=true. Такие вклады и активы считаются уже имевшимися. Если пользователь называет текущую стоимость актива вместо количества («эфир сейчас на 575 долларов, в плюсе на 13,68»), передай current_value=575, cost_currency=USD и profit=13.68 (убыток со знаком минус); количество и сумма покупки посчитаются сами, ничего не вычисляй сам. Если названо количество и прибыль или убыток («0,0031 BTC, в минусе на 11,34 доллара»), передай quantity и profit=-11.34 с cost_currency=USD. Все покупки из одного сообщения передавай одним вызовом add_holding списком items; для крипты указывай cost_currency=USD, если пользователь называет суммы в долларах. Если дата неполная (названы только год или месяц), уточни день; только если пользователь ответит, что не помнит, возьми первое число и прямо скажи, что дата записана примерно.`

// Инвестиционные инструменты отправляются модели только для сообщений про инвестиции:
// так обычное «кофе 300» не тратит лишние токены и не путает слабую модель.
var investmentStems = []string{
	"крипт", "биткоин", "биток", "битк", "эфир", "ethereum", "bitcoin", "солан", "тезер", "тетер", "монет", "токен", "стейблкоин",
	"акци", "облигац", "бирж", "тикер", "портфел", "инвест", "дивиденд", "котировк", "брокер",
	// Бренды вроде Сбера, Яндекса, МТС, Магнита и Лукойла сюда не входят: это частые обычные траты.
	// «купил 10 акций Сбера» распознаётся по слову «акци», а тикер SBER — по списку ниже.
	"новатэк", "норникел",
	"вклад", "депозит", "банк", "накопительн", "ставк", "процент", "капитал", "всего денег", "сколько у меня всего", "состояни",
	"начальн", "стартов", "накоплен", "накопил", "на руках", "до начала", "актив", "финансов",
}

var investmentTickers = map[string]bool{
	"btc": true, "eth": true, "ton": true, "usdt": true, "usdc": true, "sol": true, "bnb": true, "xrp": true, "doge": true, "trx": true, "ada": true,
	"sber": true, "sberp": true, "lkoh": true, "gazp": true, "ydex": true, "vtbr": true, "rosn": true, "gmkn": true, "nvtk": true,
	"mgnt": true, "tatn": true, "plzl": true, "mtss": true, "aflt": true, "moex": true,
}

func aboutInvestments(text string, history []llm.Message) bool {
	if mentionsInvestments(text) {
		return true
	}
	names := map[string]bool{}
	for _, tool := range investmentTools() {
		names[tool.Function.Name] = true
	}
	for _, message := range history {
		if message.Role == "user" && mentionsInvestments(message.Content) {
			return true
		}
		for _, call := range message.ToolCalls {
			if names[call.Function.Name] {
				return true
			}
		}
	}
	return false
}

func mentionsInvestments(text string) bool {
	if mentionsOpening(text) {
		return true
	}
	lower := strings.ToLower(text)
	for _, stem := range investmentStems {
		if strings.Contains(lower, stem) {
			return true
		}
	}
	for _, word := range strings.FieldsFunc(lower, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if investmentTickers[word] {
			return true
		}
	}
	return false
}

// WithInvestments включает инструменты для крипты, акций и вкладов.
func (a *Agent) WithInvestments(investments *service.Investments) *Agent {
	a.investments = investments
	return a
}

func investmentTools() []llm.Tool {
	function := func(name, description string, parameters jsonSchema) llm.Tool {
		return llm.Tool{Type: "function", Function: llm.ToolFunction{Name: name, Description: description, Parameters: parameters}}
	}
	assetTypes := []string{string(domain.CryptoAsset), string(domain.StockAsset)}
	currencies := []string{string(domain.RUB), string(domain.USD)}
	payouts := []string{string(domain.PayoutDaily), string(domain.PayoutMonthly), string(domain.PayoutQuarterly), string(domain.PayoutYearly), string(domain.PayoutAtEnd)}
	holdingItem := objectSchema(map[string]jsonSchema{
		"asset_type":            {Type: "string", Enum: assetTypes},
		"ticker":                {Type: "string", Description: "Тикер латиницей: ETH, BTC, SBER, LKOH"},
		"cost":                  {Type: "number", Description: "Сколько заплачено всего в валюте cost_currency; если неизвестно — не указывай, возьмём текущую рыночную стоимость"},
		"cost_currency":         {Type: "string", Enum: currencies, Description: "Валюта, в которой названы суммы: для крипты обычно USD, для акций Мосбиржи RUB; доллары не переводи в рубли сам"},
		"quantity":              {Type: "number", Description: "Количество монет или акций, если известно"},
		"current_value":         {Type: "number", Description: "Сколько актив стоит сейчас в валюте cost_currency, если пользователь назвал текущий баланс вместо количества"},
		"profit":                {Type: "number", Description: "Прибыль сейчас в валюте cost_currency, убыток со знаком минус; передавай вместе с current_value или quantity"},
		"purchase_date_unknown": {Type: "boolean", Description: "true, если пользователь не помнит дату покупки; тогда bought_at не передавай"},
		"bought_at":             {Type: "string", Description: "YYYY-MM-DD"},
		"comment":               {Type: "string"},
		"confirm_duplicate":     {Type: "boolean", Description: "true только после подтверждения пользователя, что нужна ещё одна такая же запись"},
	}, "asset_type", "ticker", "cost_currency")
	return []llm.Tool{
		function("add_holding", "Записать покупки криптовалюты или акций; все активы из сообщения передавай одним вызовом", objectSchema(map[string]jsonSchema{
			"items": {Type: "array", Description: "Покупки, по одной на актив", Items: &holdingItem},
		}, "items")),
		function("get_portfolio", "Портфель текущего пользователя с актуальными ценами, стоимостью и прибылью; lots содержат id покупок", objectSchema(map[string]jsonSchema{})),
		function("get_net_worth", "Весь капитал текущего пользователя на сегодня: свободные деньги (доходы минус расходы минус вложения), крипта и акции по текущим ценам, вклады с процентами", objectSchema(map[string]jsonSchema{})),
		function("set_opening_balance", "Записать стартовые деньги на руках (карты, наличные) к началу учёта — то, что накоплено раньше и не является доходом этого месяца", objectSchema(map[string]jsonSchema{
			"amount":     {Type: "number", Description: "Сумма в валюте currency без учёта вкладов и инвестиций"},
			"currency":   {Type: "string", Description: "Код валюты суммы: RUB по умолчанию, GEL для лари, USD, EUR…; сам не конвертируй"},
			"started_at": {Type: "string", Description: "Дата начала учёта YYYY-MM-DD; не передавай, если пользователь её не назвал — останется прежняя"},
		}, "amount")),
		function("update_holding", "Изменить покупку актива текущего пользователя", objectSchema(map[string]jsonSchema{
			"id":            {Type: "integer"},
			"quantity":      {Type: "number"},
			"cost":          {Type: "number", Description: "Сколько заплачено всего в валюте cost_currency"},
			"cost_currency": {Type: "string", Enum: currencies, Description: "Валюта оплаты; передавай вместе с cost, если пользователь назвал валюту"},
			"bought_at":     {Type: "string", Description: "YYYY-MM-DD"},
			"comment":       {Type: "string"},
		}, "id")),
		function("delete_holding", "Удалить покупку актива текущего пользователя", objectSchema(map[string]jsonSchema{
			"id": {Type: "integer"},
		}, "id")),
		function("add_deposit", "Открыть вклад", objectSchema(map[string]jsonSchema{
			"amount":              {Type: "number", Description: "Сумма вклада в рублях"},
			"rate":                {Type: "number", Description: "Годовая ставка в процентах, например 16.5"},
			"payout":              {Type: "string", Enum: payouts, Description: "Как часто выплачиваются проценты, по умолчанию monthly"},
			"capitalization":      {Type: "boolean", Description: "Проценты прибавляются к вкладу"},
			"term_months":         {Type: "integer", Description: "Срок в месяцах; не указывать для накопительного счёта"},
			"opened_at":           {Type: "string", Description: "Дата открытия YYYY-MM-DD; не подставляй сегодняшнюю, если пользователь её не назвал"},
			"bank":                {Type: "string", Description: "Название банка"},
			"before_start":        {Type: "boolean", Description: "true, если вклад был открыт до начала учёта"},
			"opened_date_unknown": {Type: "boolean", Description: "true, если пользователь не помнит дату открытия"},
			"comment":             {Type: "string"},
			"confirm_duplicate":   {Type: "boolean", Description: "true только после подтверждения пользователя, что нужна ещё одна такая же запись"},
		}, "amount", "rate")),
		function("list_deposits", "Вклады текущего пользователя с начисленными процентами; id нужен для изменения", objectSchema(map[string]jsonSchema{})),
		function("update_deposit", "Изменить вклад текущего пользователя: банк, сумму, ставку, дату открытия, срок, выплаты, отметку «был до начала учёта»", objectSchema(map[string]jsonSchema{
			"id":             {Type: "integer"},
			"bank":           {Type: "string"},
			"amount":         {Type: "number", Description: "Сумма вклада в валюте currency"},
			"currency":       {Type: "string", Description: "Код валюты суммы: RUB по умолчанию, GEL, USD…"},
			"rate":           {Type: "number", Description: "Годовая ставка в процентах"},
			"opened_at":      {Type: "string", Description: "YYYY-MM-DD"},
			"term_months":    {Type: "integer"},
			"payout":         {Type: "string", Enum: payouts},
			"capitalization": {Type: "boolean"},
			"before_start":   {Type: "boolean", Description: "true, если вклад был открыт до начала учёта"},
			"comment":        {Type: "string"},
		}, "id")),
		function("delete_deposit", "Удалить (закрыть) вклад текущего пользователя", objectSchema(map[string]jsonSchema{
			"id": {Type: "integer"},
		}, "id")),
	}
}

func (a *Agent) executeInvestment(ctx context.Context, userID int64, call llm.ToolCall) (string, bool) {
	if a.investments == nil {
		return "", false
	}
	raw := call.Function.Arguments
	switch call.Function.Name {
	case "add_holding":
		return a.addHolding(ctx, userID, raw), true
	case "get_portfolio":
		portfolio, err := a.investments.Portfolio(ctx, &userID)
		if err != nil {
			return toolError(err), true
		}
		return encoded(portfolio), true
	case "get_net_worth":
		summary, err := a.expenses.Summary(ctx, domain.SummaryFilter{UserID: &userID})
		if err != nil {
			return toolError(err), true
		}
		worth, err := a.investments.NetWorth(ctx, &userID, summary)
		if err != nil {
			return toolError(err), true
		}
		return encoded(worth), true
	case "set_opening_balance":
		var in struct {
			Amount    json.RawMessage `json:"amount"`
			Currency  string          `json:"currency"`
			StartedAt *string         `json:"started_at"`
		}
		if err := json.Unmarshal([]byte(raw), &in); err != nil {
			return toolError(err), true
		}
		cash, err := domain.ParseMoneyOrZeroJSON(in.Amount)
		if err != nil {
			return toolError(err), true
		}
		date, err := parseToolDate(in.StartedAt, a.expenses)
		if err != nil {
			return toolError(err), true
		}
		if strings.TrimSpace(in.Currency) == "" {
			in.Currency = mentionedCurrency(userText(ctx))
		}
		opening, err := a.investments.SetOpening(ctx, domain.Opening{UserID: userID, Cash: cash, StartedAt: date, Currency: in.Currency})
		if err != nil {
			return toolError(err), true
		}
		return encoded(opening), true
	case "update_holding":
		return a.updateHolding(ctx, userID, raw), true
	case "delete_holding":
		var in struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal([]byte(raw), &in); err != nil {
			return toolError(err), true
		}
		holding, err := a.investments.DeleteHolding(ctx, in.ID, &userID)
		if err != nil {
			return toolError(err), true
		}
		return encoded(map[string]any{"deleted": true, "holding": holding}), true
	case "add_deposit":
		return a.addDeposit(ctx, userID, raw), true
	case "list_deposits":
		deposits, err := a.investments.ListDeposits(ctx, &userID)
		if err != nil {
			return toolError(err), true
		}
		return encoded(map[string]any{"items": deposits}), true
	case "update_deposit":
		return a.updateDeposit(ctx, userID, raw), true
	case "delete_deposit":
		var in struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal([]byte(raw), &in); err != nil {
			return toolError(err), true
		}
		deposit, err := a.investments.DeleteDeposit(ctx, in.ID, &userID)
		if err != nil {
			return toolError(err), true
		}
		return encoded(map[string]any{"deleted": true, "deposit": deposit}), true
	}
	return "", false
}

type addHoldingArgs struct {
	CurrentValue        json.RawMessage  `json:"current_value"`
	Profit              json.RawMessage  `json:"profit"`
	PurchaseDateUnknown bool             `json:"purchase_date_unknown"`
	ConfirmDuplicate    bool             `json:"confirm_duplicate"`
	AssetType           domain.AssetType `json:"asset_type"`
	Ticker              string           `json:"ticker"`
	Cost                json.RawMessage  `json:"cost"`
	CostCurrency        domain.Currency  `json:"cost_currency"`
	Quantity            json.RawMessage  `json:"quantity"`
	BoughtAt            *string          `json:"bought_at"`
	Comment             string           `json:"comment"`
}

func (a *Agent) addHolding(ctx context.Context, userID int64, raw string) string {
	var batch struct {
		Items []addHoldingArgs `json:"items"`
	}
	if err := json.Unmarshal([]byte(raw), &batch); err != nil {
		return toolError(err)
	}
	if len(batch.Items) == 0 {
		var single addHoldingArgs
		if err := json.Unmarshal([]byte(raw), &single); err != nil || single.Ticker == "" {
			return toolError(fmt.Errorf("%w: передай покупки в items", domain.ErrValidation))
		}
		batch.Items = append(batch.Items, single)
	}
	results := make([]json.RawMessage, 0, len(batch.Items))
	for _, item := range batch.Items {
		results = append(results, json.RawMessage(a.addHoldingItem(ctx, userID, item)))
	}
	return encoded(map[string]any{"items": results})
}

func (a *Agent) addHoldingItem(ctx context.Context, userID int64, in addHoldingArgs) string {
	var cost domain.Money
	if len(in.Cost) > 0 && string(in.Cost) != "null" {
		value, err := domain.ParseMoneyJSON(in.Cost)
		if err != nil {
			return toolError(err)
		}
		cost = value
	}
	var err error
	var quantity domain.Quantity
	if len(in.Quantity) > 0 && string(in.Quantity) != "null" {
		if quantity, err = domain.ParseQuantityJSON(in.Quantity); err != nil {
			return toolError(err)
		}
	}
	date, err := parseToolDate(in.BoughtAt, a.expenses)
	if err != nil {
		return toolError(err)
	}
	var currentValue, profit domain.Money
	if len(in.CurrentValue) > 0 && string(in.CurrentValue) != "null" {
		if currentValue, err = domain.ParseMoneyJSON(in.CurrentValue); err != nil {
			return toolError(err)
		}
	}
	if len(in.Profit) > 0 && string(in.Profit) != "null" {
		if profit, err = domain.ParseSignedMoneyJSON(in.Profit); err != nil {
			return toolError(err)
		}
	}
	if in.CostCurrency == "" {
		if currency := domain.Currency(mentionedCurrency(userText(ctx))); currency.Valid() {
			in.CostCurrency = currency
		}
	}
	holding, err := a.investments.CreateHolding(ctx, domain.CreateHolding{UserID: userID, AssetType: in.AssetType, Ticker: in.Ticker, Quantity: quantity, Cost: cost, CostCurrency: in.CostCurrency, BoughtAt: date, Comment: in.Comment, AllowDuplicate: in.ConfirmDuplicate, CurrentValue: currentValue, Profit: profit, DateUnknown: in.PurchaseDateUnknown})
	if err != nil {
		return writeError(err)
	}
	return encoded(holding)
}

type updateHoldingArgs struct {
	ID           int64            `json:"id"`
	Quantity     json.RawMessage  `json:"quantity"`
	Cost         json.RawMessage  `json:"cost"`
	CostCurrency *domain.Currency `json:"cost_currency"`
	BoughtAt     *string          `json:"bought_at"`
	Comment      *string          `json:"comment"`
}

func (a *Agent) updateHolding(ctx context.Context, userID int64, raw string) string {
	var in updateHoldingArgs
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	var update domain.UpdateHolding
	if in.Quantity != nil {
		value, err := domain.ParseQuantityJSON(in.Quantity)
		if err != nil {
			return toolError(err)
		}
		update.Quantity = &value
	}
	if in.Cost != nil {
		value, err := domain.ParseMoneyJSON(in.Cost)
		if err != nil {
			return toolError(err)
		}
		update.Cost = &value
	}
	if in.BoughtAt != nil {
		value, err := parseToolDate(in.BoughtAt, a.expenses)
		if err != nil {
			return toolError(err)
		}
		update.BoughtAt = &value
	}
	update.Comment = in.Comment
	update.CostCurrency = in.CostCurrency
	holding, err := a.investments.UpdateHolding(ctx, in.ID, &userID, update)
	if err != nil {
		return toolError(err)
	}
	return encoded(holding)
}

type addDepositArgs struct {
	MaturityAt        *string         `json:"maturity_at"`
	Currency          string          `json:"currency"`
	BeforeStart       bool            `json:"before_start"`
	OpenedDateUnknown bool            `json:"opened_date_unknown"`
	ConfirmDuplicate  bool            `json:"confirm_duplicate"`
	Amount            json.RawMessage `json:"amount"`
	Rate              json.RawMessage `json:"rate"`
	Payout            domain.Payout   `json:"payout"`
	Capitalization    bool            `json:"capitalization"`
	TermMonths        *int            `json:"term_months"`
	OpenedAt          *string         `json:"opened_at"`
	Bank              string          `json:"bank"`
	Comment           string          `json:"comment"`
}

func (a *Agent) addDeposit(ctx context.Context, userID int64, raw string) string {
	var in addDepositArgs
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	amount, err := domain.ParseMoneyJSON(in.Amount)
	if err != nil {
		return toolError(err)
	}
	rate, err := domain.ParseRateJSON(in.Rate)
	if err != nil {
		return toolError(err)
	}
	date, err := parseToolDate(in.OpenedAt, a.expenses)
	if err != nil {
		return toolError(err)
	}
	if in.TermMonths != nil && *in.TermMonths == 0 {
		in.TermMonths = nil
	}
	var maturity *time.Time
	if in.MaturityAt != nil {
		value, err := parseToolDate(in.MaturityAt, a.expenses)
		if err != nil {
			return toolError(err)
		}
		maturity = &value
	}
	if strings.TrimSpace(in.Bank) == "" {
		in.Bank = mentionedBank(userText(ctx))
	} else if known := mentionedBank(in.Bank); known != "" {
		in.Bank = known
	}
	if strings.TrimSpace(in.Currency) == "" {
		in.Currency = mentionedCurrency(userText(ctx))
	}
	deposit, err := a.investments.CreateDeposit(ctx, domain.CreateDeposit{UserID: userID, MaturityAt: maturity, Bank: in.Bank, Principal: amount, RateBP: rate, OpenedAt: date, TermMonths: in.TermMonths, Payout: in.Payout, Capitalization: in.Capitalization, Comment: in.Comment, AllowDuplicate: in.ConfirmDuplicate, PreStart: in.BeforeStart, OpenedUnknown: in.OpenedDateUnknown, Currency: in.Currency})
	if err != nil {
		return writeError(err)
	}
	return encoded(deposit)
}

type updateDepositArgs struct {
	Currency       string          `json:"currency"`
	ID             int64           `json:"id"`
	Bank           *string         `json:"bank"`
	Amount         json.RawMessage `json:"amount"`
	Rate           json.RawMessage `json:"rate"`
	OpenedAt       *string         `json:"opened_at"`
	TermMonths     *int            `json:"term_months"`
	Payout         *domain.Payout  `json:"payout"`
	Capitalization *bool           `json:"capitalization"`
	BeforeStart    *bool           `json:"before_start"`
	Comment        *string         `json:"comment"`
}

func (a *Agent) updateDeposit(ctx context.Context, userID int64, raw string) string {
	var in updateDepositArgs
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	update := domain.UpdateDeposit{Bank: in.Bank, TermMonths: in.TermMonths, Payout: in.Payout, Capitalization: in.Capitalization, PreStart: in.BeforeStart, Comment: in.Comment, Currency: in.Currency}
	if len(in.Amount) > 0 && string(in.Amount) != "null" {
		amount, err := domain.ParseMoneyJSON(in.Amount)
		if err != nil {
			return toolError(err)
		}
		update.Principal = &amount
	}
	if len(in.Rate) > 0 && string(in.Rate) != "null" {
		rate, err := domain.ParseRateJSON(in.Rate)
		if err != nil {
			return toolError(err)
		}
		update.RateBP = &rate
	}
	if in.OpenedAt != nil {
		date, err := parseToolDate(in.OpenedAt, a.expenses)
		if err != nil {
			return toolError(err)
		}
		update.OpenedAt = &date
	}
	deposit, err := a.investments.UpdateDeposit(ctx, in.ID, &userID, update)
	if err != nil {
		return toolError(err)
	}
	return encoded(deposit)
}

var knownBanks = []struct {
	stems []string
	name  string
}{
	{[]string{"сбер"}, "Сбер"},
	{[]string{"альф"}, "Альфа-Банк"},
	{[]string{"т-банк", "т банк", "тинькоф", "тиньков"}, "Т-Банк"},
	{[]string{"втб"}, "ВТБ"},
	{[]string{"яндекс"}, "Яндекс Банк"},
	{[]string{"газпромбанк"}, "Газпромбанк"},
	{[]string{"озон"}, "Озон Банк"},
	{[]string{"райф"}, "Райффайзенбанк"},
	{[]string{"совком"}, "Совкомбанк"},
	{[]string{"мтс банк", "мтс-банк"}, "МТС Банк"},
	{[]string{"почта банк"}, "Почта Банк"},
	{[]string{"росбанк"}, "Росбанк"},
	{[]string{"bank of georgia", "банк грузии", "банке грузии"}, "Bank of Georgia"},
	{[]string{"tbc", "тбс", "тбц"}, "TBC Bank"},
	{[]string{"liberty", "либерти"}, "Liberty Bank"},
}

func mentionedBank(text string) string {
	lower := strings.ToLower(text)
	found := ""
	for _, bank := range knownBanks {
		for _, stem := range bank.stems {
			if strings.Contains(lower, stem) {
				if found != "" && found != bank.name {
					return ""
				}
				found = bank.name
			}
		}
	}
	return found
}

var currencyWords = []struct {
	code     string
	prefixes []string
	symbols  []string
}{
	{"RUB", []string{"руб"}, []string{"₽"}},
	{"USD", []string{"доллар", "бакс", "usd"}, []string{"$"}},
	{"EUR", []string{"евро", "eur"}, []string{"€"}},
	{"GEL", []string{"лари", "gel"}, []string{"₾"}},
}

func mentionedCurrency(text string) string {
	lower := strings.ToLower(text)
	words := strings.FieldsFunc(lower, func(r rune) bool { return !unicode.IsLetter(r) })
	found := ""
	for _, currency := range currencyWords {
		hit := false
		for _, symbol := range currency.symbols {
			hit = hit || strings.Contains(lower, symbol)
		}
		for _, word := range words {
			for _, prefix := range currency.prefixes {
				if word == prefix || len([]rune(prefix)) >= 3 && strings.HasPrefix(word, prefix) && prefix != "лари" {
					hit = true
				}
			}
		}
		if hit {
			if found != "" {
				return ""
			}
			found = currency.code
		}
	}
	return found
}

var openingPhrases = []string{
	"стартов", "начальный остаток", "начальная сумма", "начальное сальдо", "начальные накопления", "начальный капитал",
	"начало учёта", "начало учета", "начала учёта", "начала учета",
}

func mentionsOpening(text string) bool {
	lower := strings.ToLower(text)
	for _, phrase := range openingPhrases {
		if strings.Contains(lower, phrase) {
			return true
		}
	}
	return false
}

type userTextKey struct{}

func withUserText(ctx context.Context, text string) context.Context {
	return context.WithValue(ctx, userTextKey{}, text)
}

func userText(ctx context.Context) string {
	text, _ := ctx.Value(userTextKey{}).(string)
	return text
}
