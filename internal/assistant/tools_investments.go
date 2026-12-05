package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

var (
	assetTypes         = names([]domain.AssetType{domain.CryptoAsset, domain.StockAsset})
	holdingCurrencies  = names([]domain.Currency{domain.RUB, domain.USD})
	payouts            = names([]domain.Payout{domain.PayoutDaily, domain.PayoutMonthly, domain.PayoutQuarterly, domain.PayoutYearly, domain.PayoutAtEnd})
	depositDateMention = regexp.MustCompile(`\b(?:сегодня|вчера|позавчера|завтра|понедельник\w*|вторник\w*|сред[ауеуы]\w*|четверг\w*|пятниц\w*|суббот\w*|воскресень\w*|январ\w*|феврал\w*|март\w*|апрел\w*|ма[йя]\w*|июн\w*|июл\w*|август\w*|сентябр\w*|октябр\w*|ноябр\w*|декабр\w*|прошл\w*|позапрошл\w*)\b|\b\d{4}-\d{1,2}-\d{1,2}\b|\b\d{1,2}[./-]\d{1,2}[./-]\d{2,4}\b|\b(?:с|от|за|в|на)\s+\d{1,2}[./-]\d{1,2}\b`)
)

var holdingItem = objectSchema(map[string]jsonSchema{
	"asset_type":            {Type: "string", Enum: assetTypes},
	"ticker":                {Type: "string", Description: "Тикер латиницей: ETH, BTC, SBER, LKOH"},
	"cost":                  {Type: "number", Description: "Сколько заплачено всего в валюте cost_currency; если неизвестно — не указывай, возьмём текущую рыночную стоимость"},
	"cost_currency":         {Type: "string", Enum: holdingCurrencies, Description: "Валюта, в которой названы суммы: для крипты обычно USD, для акций Мосбиржи RUB; доллары не переводи в рубли сам"},
	"quantity":              {Type: "number", Description: "Количество монет или акций, если известно"},
	"current_value":         {Type: "number", Description: "Сколько актив стоит сейчас в валюте cost_currency, если пользователь назвал текущий баланс вместо количества"},
	"profit":                {Type: "number", Description: "Прибыль сейчас в валюте cost_currency, убыток со знаком минус; передавай вместе с current_value или quantity"},
	"purchase_date_unknown": {Type: "boolean", Description: "true, если пользователь не помнит дату покупки; тогда bought_at не передавай"},
	"bought_at":             {Type: "string", Description: "YYYY-MM-DD"},
	"fee_percent":           {Type: "number", Description: "Комиссия брокера или биржи в процентах от суммы покупки, только если пользователь её назвал: 0.05 — это 0,05%"},
	"comment":               {Type: "string"},
	"account":               accountParameter,
	"confirm_duplicate":     {Type: "boolean", Description: "true только после подтверждения пользователя, что нужна ещё одна такая же запись"},
}, "asset_type", "ticker", "cost_currency")

var addHoldingTool = tool{
	spec: function("add_holding", "Записать покупки криптовалюты или акций; все активы из сообщения передавай одним вызовом", objectSchema(map[string]jsonSchema{
		"items": {Type: "array", Description: "Покупки, по одной на актив", Items: &holdingItem},
	}, "items")),
	run: (*Agent).addHolding,
}

var getPortfolioTool = tool{
	spec: function("get_portfolio", "Портфель текущего пользователя с актуальными ценами, стоимостью и прибылью; lots содержат id покупок", objectSchema(map[string]jsonSchema{})),
	run:  (*Agent).portfolio,
}

var getNetWorthTool = tool{
	spec: function("get_net_worth", "Весь капитал текущего пользователя на сегодня: свободные деньги (доходы минус расходы минус вложения, с учётом денег, отданных и взятых в долг), крипта и акции по текущим ценам, вклады с процентами, кто сколько должен пользователю и сколько должен он", objectSchema(map[string]jsonSchema{})),
	run:  (*Agent).netWorth,
}

var setOpeningTool = tool{
	spec: function("set_opening_balance", "Записать стартовые деньги на руках (карты, наличные) к началу учёта — то, что накоплено раньше и не является доходом этого месяца", objectSchema(map[string]jsonSchema{
		"amount":     {Type: "number", Description: "Сумма в валюте currency без учёта вкладов и инвестиций"},
		"currency":   {Type: "string", Description: "Код валюты суммы: RUB по умолчанию, GEL для лари, USD, EUR…; сам не конвертируй"},
		"started_at": {Type: "string", Description: "Дата начала учёта YYYY-MM-DD; не передавай, если пользователь её не назвал — останется прежняя"},
	}, "amount")),
	run: (*Agent).setOpening,
}

var updateHoldingTool = tool{
	spec: function("update_holding", "Изменить покупку актива текущего пользователя", objectSchema(map[string]jsonSchema{
		"id":            {Type: "integer"},
		"quantity":      {Type: "number"},
		"cost":          {Type: "number", Description: "Сколько заплачено всего в валюте cost_currency"},
		"cost_currency": {Type: "string", Enum: holdingCurrencies, Description: "Валюта оплаты; передавай вместе с cost, если пользователь назвал валюту"},
		"bought_at":     {Type: "string", Description: "YYYY-MM-DD"},
		"comment":       {Type: "string"},
		"account":       {Type: "string", Description: "Перенести на счёт с этим названием, если пользователь просит; «Основной» — на основной"},
	}, "id")),
	run: (*Agent).updateHolding,
}

var setHoldingQuantityTool = tool{
	spec: function("set_holding_quantity", "Сверить количество актива, который уже есть в портфеле, с фактическим: «у меня сейчас 0,25 ETH», «на бирже осталось 0,003 BTC», «эфира у меня на 575 $». Сумма покупок не меняется, разница уходит в прибыль или убыток", objectSchema(map[string]jsonSchema{
		"ticker":        {Type: "string", Description: "Тикер латиницей"},
		"asset_type":    {Type: "string", Enum: assetTypes},
		"quantity":      {Type: "number", Description: "Сколько актива сейчас всего"},
		"current_value": {Type: "number", Description: "Сколько актив стоит сейчас в валюте cost_currency, если пользователь назвал стоимость вместо количества"},
		"cost_currency": {Type: "string", Enum: holdingCurrencies, Description: "Валюта current_value"},
	}, "ticker")),
	run: (*Agent).setHoldingQuantity,
}

var deleteHoldingTool = tool{
	spec: function("delete_holding", "Удалить покупку актива текущего пользователя", objectSchema(map[string]jsonSchema{
		"id": {Type: "integer"},
	}, "id")),
	run: (*Agent).deleteHolding,
}

var sellHoldingTool = tool{
	spec: function("sell_holding", "Записать продажу криптовалюты или акций: «продал 0,1 ETH за 300 $», «продал половину эфира», «продал весь биток». Деньги от продажи приходят на счёт, прибыль считается по средней цене покупки; покупки не удаляй и не меняй", objectSchema(map[string]jsonSchema{
		"ticker":            {Type: "string", Description: "Тикер латиницей"},
		"asset_type":        {Type: "string", Enum: assetTypes},
		"quantity":          {Type: "number", Description: "Сколько монет или акций продано, если названо"},
		"share":             {Type: "number", Description: "Доля проданного от того, что было, вместо quantity: 0.5 — половина, 1 — всё"},
		"proceeds":          {Type: "number", Description: "Сколько получено за проданное всего в валюте currency; если не названо и продажа сегодня, не передавай — посчитается по текущей цене"},
		"currency":          {Type: "string", Enum: holdingCurrencies, Description: "Валюта proceeds; сам не конвертируй"},
		"sold_at":           {Type: "string", Description: "Дата продажи YYYY-MM-DD; не передавай, если пользователь её не назвал, — будет сегодня"},
		"comment":           {Type: "string"},
		"fee_percent":       {Type: "number", Description: "Комиссия брокера или биржи в процентах от суммы продажи, только если пользователь её назвал: 0.1 — это 0,1%"},
		"account":           {Type: "string", Description: "Счёт или карта, куда пришли деньги, только если пользователь назвал; иначе не передавай — выберется по валюте"},
		"confirm_duplicate": {Type: "boolean", Description: "true только после подтверждения пользователя, что нужна ещё одна такая же запись"},
	}, "ticker")),
	run: (*Agent).sellHolding,
}

var deleteHoldingSaleTool = tool{
	spec: function("delete_holding_sale", "Удалить ошибочную продажу актива текущего пользователя", objectSchema(map[string]jsonSchema{
		"id": {Type: "integer", Description: "ID продажи из sales в get_portfolio"},
	}, "id")),
	run: (*Agent).deleteHoldingSale,
}

var addDepositTool = tool{
	spec: function("add_deposit", "Открыть вклад", objectSchema(map[string]jsonSchema{
		"amount":              {Type: "number", Description: "Сумма вклада в валюте currency"},
		"currency":            {Type: "string", Description: "Код валюты суммы: RUB, GEL, USD…"},
		"rate":                {Type: "number", Description: "Годовая ставка в процентах, например 16.5"},
		"payout":              {Type: "string", Enum: payouts, Description: "Как часто выплачиваются проценты; обязательно уточни у пользователя, если он не сказал"},
		"capitalization":      {Type: "boolean", Description: "Проценты прибавляются к вкладу; по умолчанию true, false только если пользователь сказал, что проценты приходят на карту или счёт"},
		"term_months":         {Type: "integer", Description: "Срок в месяцах; не указывать для накопительного счёта"},
		"term_days":           {Type: "integer", Description: "Срок в днях, например 14 для двух недель; вместо term_months"},
		"maturity_at":         {Type: "string", Description: "Дата окончания YYYY-MM-DD, если пользователь назвал; срок и дату открытия сервис определит по переданным данным"},
		"opened_at":           {Type: "string", Description: "Дата открытия YYYY-MM-DD; не передавай, если пользователь её не назвал, — будет сегодня"},
		"bank":                {Type: "string", Description: "Название банка"},
		"before_start":        {Type: "boolean", Description: "true, если вклад был открыт до начала учёта"},
		"opened_date_unknown": {Type: "boolean", Description: "true, если пользователь не помнит дату открытия"},
		"comment":             {Type: "string"},
		"account":             {Type: "string", Description: "Счёт или карта, с которых открыт вклад и куда приходят проценты, только если пользователь назвал; иначе не передавай — выберется по валюте вклада"},
		"confirm_duplicate":   {Type: "boolean", Description: "true только после подтверждения пользователя, что нужна ещё одна такая же запись"},
	}, "amount", "rate")),
	run: (*Agent).addDeposit,
}

var listDepositsTool = tool{
	spec: function("list_deposits", "Открытые вклады текущего пользователя с начисленными процентами; id нужен для изменения. Закрытые вклады, с которых деньги уже забраны, не показываются", objectSchema(map[string]jsonSchema{
		"include_closed": {Type: "boolean", Description: "true только если пользователь спрашивает именно про закрытые вклады или просит исправить старую запись закрытого вклада"},
	})),
	run: (*Agent).listDeposits,
}

var updateDepositTool = tool{
	spec: function("update_deposit", "Исправить ошибку в записи вклада текущего пользователя: банк, сумму открытия, ставку, дату открытия, срок, выплаты, отметку «был до начала учёта»; проценты пересчитываются с даты открытия. Пополнение, снятие и смена ставки с какой-то даты — не здесь, а в deposit_operation", objectSchema(map[string]jsonSchema{
		"id":             {Type: "integer"},
		"bank":           {Type: "string"},
		"amount":         {Type: "number", Description: "Сумма вклада в валюте currency"},
		"currency":       {Type: "string", Description: "Код валюты суммы: RUB по умолчанию, GEL, USD…"},
		"rate":           {Type: "number", Description: "Годовая ставка в процентах"},
		"opened_at":      {Type: "string", Description: "YYYY-MM-DD"},
		"term_months":    {Type: "integer"},
		"term_days":      {Type: "integer", Description: "Срок в днях вместо term_months"},
		"maturity_at":    {Type: "string", Description: "Исправить дату окончания YYYY-MM-DD; срок будет рассчитан от даты открытия"},
		"payout":         {Type: "string", Enum: payouts},
		"capitalization": {Type: "boolean"},
		"before_start":   {Type: "boolean", Description: "true, если вклад был открыт до начала учёта"},
		"comment":        {Type: "string"},
		"account":        {Type: "string", Description: "Перенести на счёт с этим названием, если пользователь просит; «Основной» — на основной"},
	}, "id")),
	run: (*Agent).updateDeposit,
}

var depositOperationTool = tool{
	spec: function("deposit_operation", "Пополнение, частичное снятие, новая ставка или смена того, куда идут проценты, у открытого вклада с даты: «пополнил вклад на 50 000», «снял со вклада 20к», «банк поднял ставку до 19%», «теперь проценты идут на вклад». Прошлые проценты не пересчитываются; деньги пополнения списываются со счёта вклада, снятые приходят на него", objectSchema(map[string]jsonSchema{
		"id":     {Type: "integer", Description: "ID вклада из list_deposits"},
		"kind":   {Type: "string", Enum: []string{string(domain.DepositTopUp), string(domain.DepositWithdrawal), string(domain.DepositRateChange), string(domain.DepositCapitalize), string(domain.DepositPayOut)}, Description: "topup — пополнение, withdrawal — снятие части, rate — новая ставка, capitalize — проценты с этой даты прибавляются к вкладу, pay_out — проценты с этой даты выплачиваются на счёт"},
		"amount": {Type: "number", Description: "Сумма пополнения или снятия в валюте вклада"},
		"rate":   {Type: "number", Description: "Новая годовая ставка в процентах для kind=rate"},
		"date":   {Type: "string", Description: "YYYY-MM-DD только если пользователь явно назвал дату; если даты в сообщении нет, не передавай — система использует сегодня. Не подставляй дату открытия вклада или догадку"},
	}, "id", "kind")),
	run: (*Agent).depositOperation,
}

var setDepositBalanceTool = tool{
	spec: function("set_deposit_balance", "Сверить остаток вклада с банком: «на вкладе сейчас 312 400», «в приложении на накопительном 105 тысяч». Поправляет только стоимость вклада, бюджет и счета не трогает; не спрашивай, откуда разница", objectSchema(map[string]jsonSchema{
		"id":      {Type: "integer", Description: "ID вклада из list_deposits"},
		"balance": {Type: "number", Description: "Сколько сейчас на вкладе в его валюте, без начисленных, но ещё не выплаченных процентов"},
	}, "id", "balance")),
	run: (*Agent).setDepositBalance,
}

var deleteDepositOperationTool = tool{
	spec: function("delete_deposit_operation", "Удалить ошибочную операцию по вкладу: пополнение, снятие, смену ставки или поправку остатка", objectSchema(map[string]jsonSchema{
		"id": {Type: "integer", Description: "ID операции из events в list_deposits"},
	}, "id")),
	run: (*Agent).deleteDepositOperation,
}

var deleteDepositTool = tool{
	spec: function("delete_deposit", "Закрыть вклад текущего пользователя, сохранив историю и вернув сумму в свободные деньги", objectSchema(map[string]jsonSchema{
		"id": {Type: "integer"},
	}, "id")),
	run: (*Agent).closeDeposit,
}

var prolongDepositTool = tool{
	spec: function("prolong_deposit", "Банк продлил вклад, у которого закончился срок: «продлил вклад под 15% на 3 месяца», «вклад продлён на тех же условиях». Старый вклад закрывается в день окончания, его сумма с процентами становится новым вкладом с этого дня на том же счёте", objectSchema(map[string]jsonSchema{
		"id":             {Type: "integer", Description: "ID вклада из list_deposits"},
		"rate":           {Type: "number", Description: "Новая годовая ставка в процентах; «на тех же условиях» — текущая ставка вклада"},
		"term_months":    {Type: "integer", Description: "Новый срок в месяцах, если назван"},
		"term_days":      {Type: "integer", Description: "Новый срок в днях вместо term_months; без срока остаётся прежний"},
		"payout":         {Type: "string", Enum: payouts, Description: "Только если пользователь назвал новый период выплат"},
		"capitalization": {Type: "boolean", Description: "Только если пользователь сказал, куда теперь идут проценты"},
	}, "id", "rate")),
	run: (*Agent).prolongDeposit,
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
	Account             string           `json:"account"`
	FeePercent          json.RawMessage  `json:"fee_percent"`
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
	fee, err := feePercent(in.FeePercent)
	if err != nil {
		return toolError(err)
	}
	account, err := a.accountID(ctx, userID, in.Account)
	if err != nil {
		return toolError(err)
	}
	holding, err := a.investments.CreateHolding(ctx, domain.CreateHolding{UserID: userID, AssetType: in.AssetType, Ticker: in.Ticker, Quantity: quantity, Cost: cost, CostCurrency: in.CostCurrency, BoughtAt: date, Comment: in.Comment, AllowDuplicate: in.ConfirmDuplicate, CurrentValue: currentValue, Profit: profit, DateUnknown: in.PurchaseDateUnknown, AccountID: account, FeeRate: fee})
	if err != nil {
		return writeError(ctx, err)
	}
	return encoded(holding)
}

func (a *Agent) portfolio(ctx context.Context, userID int64, _ string) string {
	portfolio, err := a.investments.Portfolio(ctx, &userID)
	if err != nil {
		return toolError(err)
	}
	return encoded(portfolio)
}

func (a *Agent) netWorth(ctx context.Context, userID int64, _ string) string {
	summary, err := a.expenses.Summary(ctx, domain.SummaryFilter{UserID: &userID})
	if err != nil {
		return toolError(err)
	}
	accounts, err := a.expenses.AccountBalances(ctx, &userID)
	if err != nil {
		return toolError(err)
	}
	worth, err := a.investments.NetWorth(ctx, &userID, summary, accounts.Items)
	if err != nil {
		return toolError(err)
	}
	return encoded(worth)
}

func (a *Agent) setOpening(ctx context.Context, userID int64, raw string) string {
	var in struct {
		Amount    json.RawMessage `json:"amount"`
		Currency  string          `json:"currency"`
		StartedAt *string         `json:"started_at"`
	}
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	cash, err := domain.ParseMoneyOrZeroJSON(in.Amount)
	if err != nil {
		return toolError(err)
	}
	date, err := parseToolDate(in.StartedAt, a.expenses)
	if err != nil {
		return toolError(err)
	}
	if strings.TrimSpace(in.Currency) == "" {
		in.Currency = mentionedCurrency(userText(ctx))
	}
	opening, err := a.investments.SetOpening(ctx, domain.Opening{UserID: userID, Cash: cash, StartedAt: domain.Date{Time: date}, Currency: in.Currency})
	if err != nil {
		return toolError(err)
	}
	return encoded(opening)
}

func (a *Agent) deleteHolding(ctx context.Context, userID int64, raw string) string {
	var in struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	holding, err := a.investments.DeleteHolding(ctx, in.ID, &userID)
	if err != nil {
		return toolError(err)
	}
	return encoded(map[string]any{"deleted": true, "holding": holding})
}

func (a *Agent) sellHolding(ctx context.Context, userID int64, raw string) string {
	var in struct {
		Ticker           string           `json:"ticker"`
		AssetType        domain.AssetType `json:"asset_type"`
		Quantity         json.RawMessage  `json:"quantity"`
		Share            json.RawMessage  `json:"share"`
		Proceeds         json.RawMessage  `json:"proceeds"`
		Currency         domain.Currency  `json:"currency"`
		SoldAt           *string          `json:"sold_at"`
		Comment          string           `json:"comment"`
		Account          string           `json:"account"`
		ConfirmDuplicate bool             `json:"confirm_duplicate"`
		FeePercent       json.RawMessage  `json:"fee_percent"`
	}
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	sale := domain.CreateHoldingSale{UserID: userID, Ticker: in.Ticker, AssetType: in.AssetType, Currency: in.Currency, Comment: in.Comment, AllowDuplicate: in.ConfirmDuplicate}
	var err error
	if sale.FeeRate, err = feePercent(in.FeePercent); err != nil {
		return toolError(err)
	}
	if len(in.Quantity) > 0 && string(in.Quantity) != "null" {
		if sale.Quantity, err = domain.ParseQuantityJSON(in.Quantity); err != nil {
			return toolError(err)
		}
	}
	if len(in.Share) > 0 && string(in.Share) != "null" {
		if sale.Share, err = domain.ParseQuantityJSON(in.Share); err != nil {
			return toolError(err)
		}
	}
	if len(in.Proceeds) > 0 && string(in.Proceeds) != "null" {
		if sale.Proceeds, err = domain.ParseMoneyJSON(in.Proceeds); err != nil {
			return toolError(err)
		}
	}
	if sale.Currency == "" && sale.Proceeds > 0 {
		if currency := domain.Currency(mentionedCurrency(userText(ctx))); currency.Valid() {
			sale.Currency = currency
		}
	}
	if sale.SoldAt, err = parseToolDate(in.SoldAt, a.expenses); err != nil {
		return toolError(err)
	}
	if sale.AccountID, err = a.accountID(ctx, userID, in.Account); err != nil {
		return toolError(err)
	}
	result, err := a.investments.SellHolding(ctx, sale)
	if err != nil {
		return writeError(ctx, err)
	}
	return encoded(result)
}

func (a *Agent) deleteHoldingSale(ctx context.Context, userID int64, raw string) string {
	var in struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	sale, err := a.investments.DeleteHoldingSale(ctx, in.ID, &userID)
	if err != nil {
		return toolError(err)
	}
	return encoded(map[string]any{"deleted": true, "sale": sale})
}

func (a *Agent) listDeposits(ctx context.Context, userID int64, raw string) string {
	var in struct {
		IncludeClosed bool `json:"include_closed"`
	}
	if strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &in); err != nil {
			return toolError(err)
		}
	}
	deposits, err := a.investments.ListDeposits(ctx, &userID)
	if err != nil {
		return toolError(err)
	}
	if !in.IncludeClosed {
		deposits = slices.DeleteFunc(deposits, func(deposit domain.DepositView) bool { return deposit.ClosedAt != nil })
	}
	return encoded(map[string]any{"items": deposits})
}

func (a *Agent) closeDeposit(ctx context.Context, userID int64, raw string) string {
	var in struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	deposit, err := a.investments.CloseDeposit(ctx, in.ID, &userID)
	if err != nil {
		return toolError(err)
	}
	return encoded(map[string]any{"closed": true, "deposit": deposit})
}

func (a *Agent) prolongDeposit(ctx context.Context, userID int64, raw string) string {
	var in struct {
		ID             int64           `json:"id"`
		Rate           json.RawMessage `json:"rate"`
		TermMonths     *int            `json:"term_months"`
		TermDays       *int            `json:"term_days"`
		Payout         *domain.Payout  `json:"payout"`
		Capitalization *bool           `json:"capitalization"`
	}
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	prolong := domain.ProlongDeposit{TermMonths: in.TermMonths, TermDays: in.TermDays, Payout: in.Payout, Capitalization: in.Capitalization}
	var err error
	if prolong.RateBP, err = domain.ParseRateJSON(in.Rate); err != nil {
		return toolError(err)
	}
	deposit, err := a.investments.ProlongDeposit(ctx, in.ID, &userID, prolong)
	if err != nil {
		return toolError(err)
	}
	return encoded(map[string]any{"prolonged": true, "new_deposit": deposit})
}

type updateHoldingArgs struct {
	ID           int64            `json:"id"`
	Quantity     json.RawMessage  `json:"quantity"`
	Cost         json.RawMessage  `json:"cost"`
	CostCurrency *domain.Currency `json:"cost_currency"`
	BoughtAt     *string          `json:"bought_at"`
	Comment      *string          `json:"comment"`
	Account      string           `json:"account"`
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
	account, err := a.accountID(ctx, userID, in.Account)
	if err != nil {
		return toolError(err)
	}
	update.AccountID = account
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
	Capitalization    *bool           `json:"capitalization"`
	TermMonths        *int            `json:"term_months"`
	TermDays          *int            `json:"term_days"`
	OpenedAt          *string         `json:"opened_at"`
	Bank              string          `json:"bank"`
	Comment           string          `json:"comment"`
	Account           string          `json:"account"`
}

func (a *Agent) addDeposit(ctx context.Context, userID int64, raw string) string {
	var in addDepositArgs
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	if in.Payout == "" {
		return encoded(map[string]string{"clarification_required": "Как выплачиваются проценты по вкладу: в конце срока, ежемесячно, ежеквартально, ежегодно или ежедневно? Если в конце срока — укажи срок или дату окончания."})
	}
	if in.Payout == domain.PayoutAtEnd && (in.TermMonths == nil || *in.TermMonths < 1) && (in.TermDays == nil || *in.TermDays < 1) && (in.MaturityAt == nil || strings.TrimSpace(*in.MaturityAt) == "") {
		return encoded(map[string]string{"clarification_required": "Какой срок вклада или дата окончания, чтобы начислить проценты в конце срока?"})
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
	account, err := a.accountID(ctx, userID, in.Account)
	if err != nil {
		return toolError(err)
	}
	capitalization := in.Capitalization == nil || *in.Capitalization
	deposit, err := a.investments.CreateDeposit(ctx, domain.CreateDeposit{UserID: userID, AccountID: account, MaturityAt: maturity, Bank: in.Bank, Principal: amount, RateBP: rate, OpenedAt: date, TermMonths: in.TermMonths, TermDays: in.TermDays, Payout: in.Payout, Capitalization: capitalization, Comment: in.Comment, AllowDuplicate: in.ConfirmDuplicate, PreStart: in.BeforeStart, OpenedUnknown: in.OpenedDateUnknown, Currency: in.Currency})
	if err != nil {
		return writeError(ctx, err)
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
	TermDays       *int            `json:"term_days"`
	MaturityAt     *string         `json:"maturity_at"`
	Payout         *domain.Payout  `json:"payout"`
	Capitalization *bool           `json:"capitalization"`
	BeforeStart    *bool           `json:"before_start"`
	Comment        *string         `json:"comment"`
	Account        string          `json:"account"`
}

func (a *Agent) updateDeposit(ctx context.Context, userID int64, raw string) string {
	var in updateDepositArgs
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	update := domain.UpdateDeposit{Bank: in.Bank, TermMonths: in.TermMonths, TermDays: in.TermDays, Payout: in.Payout, Capitalization: in.Capitalization, PreStart: in.BeforeStart, Comment: in.Comment, Currency: in.Currency}
	account, err := a.accountID(ctx, userID, in.Account)
	if err != nil {
		return toolError(err)
	}
	update.AccountID = account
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
	if in.MaturityAt != nil {
		date, err := parseToolDate(in.MaturityAt, a.expenses)
		if err != nil {
			return toolError(err)
		}
		update.MaturityAt = &date
	}
	deposit, err := a.investments.UpdateDeposit(ctx, in.ID, &userID, update)
	if err != nil {
		return toolError(err)
	}
	return encoded(deposit)
}

type setHoldingQuantityArgs struct {
	Ticker       string           `json:"ticker"`
	AssetType    domain.AssetType `json:"asset_type"`
	Quantity     json.RawMessage  `json:"quantity"`
	CurrentValue json.RawMessage  `json:"current_value"`
	CostCurrency domain.Currency  `json:"cost_currency"`
}

func (a *Agent) depositOperation(ctx context.Context, userID int64, raw string) string {
	var in struct {
		ID     int64                   `json:"id"`
		Kind   domain.DepositEventKind `json:"kind"`
		Amount json.RawMessage         `json:"amount"`
		Rate   json.RawMessage         `json:"rate"`
		Date   *string                 `json:"date"`
	}
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	if in.Kind == domain.DepositCorrection {
		return toolError(fmt.Errorf("%w: остаток вклада сверяй через set_deposit_balance", domain.ErrValidation))
	}
	event := domain.CreateDepositEvent{UserID: userID, DepositID: in.ID, Kind: in.Kind}
	var err error
	if in.Kind == domain.DepositRateChange {
		if event.RateBP, err = domain.ParseRateJSON(in.Rate); err != nil {
			return toolError(err)
		}
	} else if in.Kind != domain.DepositCapitalize && in.Kind != domain.DepositPayOut {
		if event.Amount, err = domain.ParseMoneyJSON(in.Amount); err != nil {
			return toolError(err)
		}
	}
	if !depositDateMention.MatchString(strings.ReplaceAll(strings.ToLower(userText(ctx)), "ё", "е")) {
		event.HappenedAt = a.expenses.Today()
	} else if in.Date == nil {
		return encoded(map[string]string{"clarification_required": "Уточни, пожалуйста, дату пополнения вклада."})
	} else if event.HappenedAt, err = parseToolDate(in.Date, a.expenses); err != nil {
		return toolError(err)
	}
	deposit, err := a.investments.AddDepositEvent(ctx, event)
	if err != nil {
		return toolError(err)
	}
	return encoded(deposit)
}

func (a *Agent) setDepositBalance(ctx context.Context, userID int64, raw string) string {
	var in struct {
		ID      int64           `json:"id"`
		Balance json.RawMessage `json:"balance"`
	}
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	balance, err := domain.ParseMoneyOrZeroJSON(in.Balance)
	if err != nil {
		return toolError(err)
	}
	result, err := a.investments.ReconcileDeposit(ctx, userID, in.ID, balance)
	if err != nil {
		return toolError(err)
	}
	return encoded(result)
}

func (a *Agent) deleteDepositOperation(ctx context.Context, userID int64, raw string) string {
	var in struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	event, err := a.investments.DeleteDepositEvent(ctx, in.ID, &userID)
	if err != nil {
		return toolError(err)
	}
	return encoded(map[string]any{"deleted": true, "operation": event})
}

func (a *Agent) setHoldingQuantity(ctx context.Context, userID int64, raw string) string {
	var in setHoldingQuantityArgs
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	var quantity domain.Quantity
	if present(in.Quantity) {
		value, err := domain.ParseQuantityJSON(in.Quantity)
		if err != nil {
			return toolError(err)
		}
		quantity = value
	}
	var currentValue domain.Money
	if present(in.CurrentValue) {
		value, err := domain.ParseMoneyJSON(in.CurrentValue)
		if err != nil {
			return toolError(err)
		}
		currentValue = value
	}
	if quantity == 0 && currentValue == 0 {
		return toolError(fmt.Errorf("укажи quantity или current_value"))
	}
	result, err := a.investments.SetQuantity(ctx, userID, in.AssetType, in.Ticker, quantity, currentValue, in.CostCurrency)
	if err != nil {
		return toolError(err)
	}
	return encoded(result)
}

func feePercent(raw json.RawMessage) (domain.FeeRate, error) {
	text := strings.Trim(strings.TrimSpace(string(raw)), "\"")
	if text == "null" {
		return 0, nil
	}
	return domain.ParseFeePercent(text)
}
