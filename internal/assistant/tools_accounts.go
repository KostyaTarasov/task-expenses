package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

var accountParameter = jsonSchema{Type: "string", Description: "Название счёта или карты, только если пользователь его назвал («с TBC», «на основную»); иначе не передавай — счёт выберется по валюте суммы"}

var listAccountsTool = tool{
	spec: function("list_accounts", "Счета текущего пользователя с остатками (основной рублёвый и дополнительные в любой валюте) и последние переводы между ними с id", objectSchema(map[string]jsonSchema{})),
	run:  (*Agent).listAccounts,
}

var setAccountBalanceTool = tool{
	spec: function("set_account_balance", "Сверить остаток счёта или карты с фактическим, когда пользователь называет, сколько на нём сейчас; в боте пользователь выберет кнопкой корректировку бюджета или исправление стартового остатка. Остаток вклада сверяется через set_deposit_balance", objectSchema(map[string]jsonSchema{
		"account":     {Type: "string", Description: "Название счёта или карты; «Основной» — рублёвый счёт по умолчанию; не передавай, если пользователь не назвал"},
		"balance":     {Type: "number", Description: "Сколько сейчас на счёте фактически, в валюте счёта; минус — если счёт в минусе"},
		"fix_opening": {Type: "boolean", Description: "true только если пользователь сказал, что ошибся в стартовой сумме: стартовых накоплениях или остатке при заведении счёта; тогда бюджет месяца не меняется"},
	}, "balance")),
	run: (*Agent).setAccountBalance,
}

var addAccountTool = tool{
	spec: function("add_account", "Завести новый счёт или карту, например в лари или долларах", objectSchema(map[string]jsonSchema{
		"name":         {Type: "string", Description: "Название: банк или назначение, например «TBC» или «Доллары наличными»"},
		"currency":     {Type: "string", Description: "Код валюты счёта: GEL для лари, USD, EUR, RUB…"},
		"balance":      {Type: "number", Description: "Сколько сейчас на счёте в его валюте"},
		"balance_date": {Type: "string", Description: "YYYY-MM-DD, на какую дату названный остаток; не передавай, если это остаток на сегодня"},
		"new_money":    {Type: "boolean", Description: "true только если пользователь прямо сказал, что эти деньги раньше нигде не учитывались; по умолчанию остаток переносится с основного счёта"},
	}, "name", "currency")),
	run: (*Agent).addAccount,
}

var updateAccountTool = tool{
	spec: function("update_account", "Переименовать счёт, исправить его стартовый остаток или убрать в архив", objectSchema(map[string]jsonSchema{
		"account":      {Type: "string", Description: "Текущее название счёта"},
		"new_name":     {Type: "string"},
		"balance":      {Type: "number", Description: "Новый стартовый остаток в валюте счёта"},
		"balance_date": {Type: "string", Description: "YYYY-MM-DD"},
		"archived":     {Type: "boolean", Description: "true — убрать счёт в архив, false — вернуть"},
	}, "account")),
	run: (*Agent).updateAccount,
}

var addTransferTool = tool{
	spec: function("add_transfer", "Перевод между своими счетами или обмен валюты; сервис учтёт курсовую разницу и комиссию", objectSchema(map[string]jsonSchema{
		"from_account":  {Type: "string", Description: "Название исходного счёта, если назван"},
		"to_account":    {Type: "string", Description: "Название счёта назначения, если назван"},
		"from_currency": {Type: "string", Description: "Валюта списания, если названа"},
		"to_currency":   {Type: "string", Description: "Валюта зачисления, если названа, включая USDT"},
		"amount":        {Type: "number", Description: "Сколько отправлено в валюте счёта-источника, без комиссии"},
		"received":      {Type: "number", Description: "Сколько пришло в валюте счёта-получателя, если пользователь назвал"},
		"rate":          {Type: "number", Description: "Курс обмена, как назвал пользователь; сам не пересчитывай и не переворачивай"},
		"fee":           {Type: "number", Description: "Комиссия в валюте счёта-источника, списанная сверху"},
		"made_at":       {Type: "string", Description: "YYYY-MM-DD"},
		"comment":       {Type: "string"},
	}, "amount")),
	run: (*Agent).addTransfer,
}

var deleteTransferTool = tool{
	spec: function("delete_transfer", "Удалить перевод вместе с его курсовой разницей; id бери из list_accounts", objectSchema(map[string]jsonSchema{
		"id": {Type: "integer"},
	}, "id")),
	run: (*Agent).deleteTransfer,
}

var errMainAccount = errors.New("основной счёт менять не нужно: его остаток считается сам, а стартовая сумма — это стартовые накопления")

// present сообщает, что модель передала значение, а не пропустила поле или прислала null.
func present(raw json.RawMessage) bool {
	return raw != nil && strings.TrimSpace(string(raw)) != "null"
}

// accountID ищет счёт по названию из аргументов инструмента; nil — счёт не назван.
func (a *Agent) accountID(ctx context.Context, userID int64, name string) (*int64, error) {
	if strings.TrimSpace(name) == "" {
		return nil, nil
	}
	account, err := a.expenses.FindAccount(ctx, userID, name)
	if err != nil {
		return nil, err
	}
	return &account.ID, nil
}

type errCurrencyQuestion struct {
	currency   string
	currencies []string
	accounts   []domain.Account
	remember   bool
}

func (e *errCurrencyQuestion) Error() string {
	return "пользователь не указал валюту суммы"
}

func (a *Agent) currencyChoices(ctx context.Context, userID int64, includeDefaults bool) []string {
	currencies := []string{"RUB"}
	foreign, err := a.expenses.ForeignCurrencies(ctx, userID)
	if err == nil {
		for _, code := range foreign {
			if budget.ValidCurrency(code) && !slices.Contains(currencies, code) {
				currencies = append(currencies, code)
			}
		}
	}
	if includeDefaults {
		for _, code := range []string{"GEL", "USD", "EUR"} {
			if !slices.Contains(currencies, code) {
				currencies = append(currencies, code)
			}
		}
	}
	return currencies
}

func (a *Agent) operationCurrency(ctx context.Context, userID int64, given, account string) (string, error) {
	if stated := statedCurrency(ctx); stated != "" {
		return stated, nil
	}
	given = strings.ToUpper(strings.TrimSpace(given))
	if given == "USDT" {
		given = "USD"
	}
	text := userText(ctx)
	if currencyMentioned(text, currencyTokens(text), given) {
		return given, nil
	}
	if mixedCurrencies(ownWords(text)) {
		return "", &errCurrencyQuestion{currencies: a.currencyChoices(ctx, userID, true)}
	}
	if !strings.Contains(text, photoMarker) {
		if strings.TrimSpace(account) != "" {
			named, err := a.expenses.FindAccount(ctx, userID, account)
			return named.Currency, err
		}
		setting, err := a.expenses.InputCurrency(ctx, userID)
		if err != nil || setting.Code != "" {
			return setting.Code, err
		}
		if setting.Pending {
			return "", &errCurrencyQuestion{remember: true, currencies: a.currencyChoices(ctx, userID, true)}
		}
	}
	if given != "" && given != "RUB" || strings.TrimSpace(account) != "" {
		return given, nil
	}
	currencies, err := a.expenses.ForeignCurrencies(ctx, userID)
	if err != nil || len(currencies) == 0 {
		return given, err
	}
	return "", &errCurrencyQuestion{currencies: append([]string{"RUB"}, currencies...)}
}

func currencyError(err error) string {
	var question *errCurrencyQuestion
	if !errors.As(err, &question) {
		return toolError(err)
	}
	return encoded(map[string]any{
		"error":             err.Error(),
		"needs_currency":    true,
		"currency":          question.currency,
		"currencies":        question.currencies,
		"accounts":          question.accounts,
		"remember_currency": question.remember,
	})
}

func (a *Agent) operationPlacement(ctx context.Context, userID int64, given, account string) (string, *int64, error) {
	currency, err := a.operationCurrency(ctx, userID, given, account)
	if err != nil {
		return "", nil, err
	}
	id, err := a.accountID(ctx, userID, account)
	if err != nil || strings.Contains(userText(ctx), photoMarker) {
		return currency, id, err
	}
	if id == nil {
		if chosenID := currencyAccountFrom(ctx); chosenID != nil {
			v := *chosenID
			id = &v
		}
	}
	setting, err := a.expenses.InputCurrency(ctx, userID)
	if err != nil {
		return "", nil, err
	}
	if setting.Pending && currency != "" && !mixedCurrencies(userText(ctx)) {
		setting, err = a.expenses.SetInputCurrency(ctx, userID, currency, true)
		if err != nil {
			return "", nil, err
		}
	}
	if id != nil {
		return currency, id, nil
	}
	if currency != "" && currency != "RUB" && currencyChoiceFrom(ctx) != nil {
		candidates, err := a.expenses.DefaultAccountCandidates(ctx, userID, currency)
		if err != nil {
			return "", nil, err
		}
		var valid []domain.Account
		for _, candidate := range candidates {
			if budget.ValidCurrency(candidate.Currency) || candidate.Currency == "USDT" {
				valid = append(valid, candidate)
			}
		}
		if len(valid) > 1 && (setting.Code != currency || setting.AccountID == nil) {
			return "", nil, &errCurrencyQuestion{
				currency: currency,
				accounts: valid,
				remember: setting.Code == currency && setting.AccountID == nil,
			}
		}
	}
	if setting.Code == currency {
		return currency, setting.AccountID, nil
	}
	if setting.AccountID != nil && currency != "" && currency != "RUB" {
		matching, err := a.expenses.PickAccount(ctx, userID, nil, currency)
		if err != nil || matching != nil {
			return currency, matching, err
		}
		return currency, setting.AccountID, nil
	}
	return currency, nil, nil
}

func (a *Agent) listAccounts(ctx context.Context, userID int64, _ string) string {
	accounts, err := a.expenses.AccountBalances(ctx, &userID)
	if err != nil {
		return toolError(err)
	}
	if a.investments != nil {
		summary, err := a.expenses.Summary(ctx, domain.SummaryFilter{UserID: &userID})
		if err != nil {
			return toolError(err)
		}
		if accounts, err = a.investments.Accounts(ctx, userID, summary, accounts); err != nil {
			return toolError(err)
		}
	}
	transfers, err := a.expenses.ListTransfers(ctx, domain.TransferFilter{UserID: &userID, Limit: 10})
	if err != nil {
		return toolError(err)
	}
	return encoded(map[string]any{"accounts": accounts, "recent_transfers": transfers.Items})
}

type addAccountArgs struct {
	Name        string          `json:"name"`
	Currency    string          `json:"currency"`
	Balance     json.RawMessage `json:"balance"`
	BalanceDate *string         `json:"balance_date"`
	NewMoney    bool            `json:"new_money"`
}

func (a *Agent) addAccount(ctx context.Context, userID int64, raw string) string {
	var in addAccountArgs
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	balance := domain.Money(0)
	if present(in.Balance) {
		value, err := domain.ParseMoneyOrZeroJSON(in.Balance)
		if err != nil {
			return toolError(err)
		}
		balance = value
	}
	date, err := parseToolDate(in.BalanceDate, a.expenses)
	if err != nil {
		return toolError(err)
	}
	account, err := a.expenses.CreateAccount(ctx, domain.CreateAccount{UserID: userID, Name: in.Name, Currency: in.Currency, OpeningBalance: balance, OpenedAt: date, OpeningUntracked: in.NewMoney})
	if err != nil {
		return toolError(err)
	}
	return encoded(account)
}

type updateAccountArgs struct {
	Account     string          `json:"account"`
	NewName     *string         `json:"new_name"`
	Balance     json.RawMessage `json:"balance"`
	BalanceDate *string         `json:"balance_date"`
	Archived    *bool           `json:"archived"`
}

func (a *Agent) updateAccount(ctx context.Context, userID int64, raw string) string {
	var in updateAccountArgs
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	if present(in.Balance) && balanceChoiceFrom(ctx) != nil {
		stated := strings.ToLower(userText(ctx))
		if !strings.Contains(stated, "стартов") && !strings.Contains(stated, "начальн") && !strings.Contains(stated, "исходн") {
			return toolError(fmt.Errorf("%w: текущий баланс меняй через set_account_balance; update_account исправляет только явно названный стартовый остаток", domain.ErrValidation))
		}
	}
	id, err := a.accountID(ctx, userID, in.Account)
	if err != nil {
		return toolError(err)
	}
	if id == nil || *id == 0 {
		return toolError(errMainAccount)
	}
	update := domain.UpdateAccount{Name: in.NewName, Archived: in.Archived}
	if present(in.Balance) {
		value, err := domain.ParseMoneyOrZeroJSON(in.Balance)
		if err != nil {
			return toolError(err)
		}
		update.OpeningBalance = &value
	}
	if in.BalanceDate != nil {
		date, err := parseToolDate(in.BalanceDate, a.expenses)
		if err != nil {
			return toolError(err)
		}
		update.OpenedAt = &date
	}
	account, err := a.expenses.UpdateAccount(ctx, *id, &userID, update)
	if err != nil {
		return toolError(err)
	}
	return encoded(account)
}

type addTransferArgs struct {
	FromAccount  string          `json:"from_account"`
	ToAccount    string          `json:"to_account"`
	FromCurrency string          `json:"from_currency"`
	ToCurrency   string          `json:"to_currency"`
	Amount       json.RawMessage `json:"amount"`
	Received     json.RawMessage `json:"received"`
	Rate         json.RawMessage `json:"rate"`
	Fee          json.RawMessage `json:"fee"`
	MadeAt       *string         `json:"made_at"`
	Comment      string          `json:"comment"`
}

func (a *Agent) addTransfer(ctx context.Context, userID int64, raw string) string {
	var in addTransferArgs
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	transfer := domain.CreateTransfer{UserID: userID, Comment: in.Comment}
	var err error
	if transfer.Amount, err = domain.ParseMoneyJSON(in.Amount); err != nil {
		return toolError(err)
	}
	if present(in.Received) {
		if transfer.Received, err = domain.ParseMoneyOrZeroJSON(in.Received); err != nil {
			return toolError(err)
		}
	}
	if present(in.Rate) {
		rate, err := domain.ParseDecimal(strings.Trim(strings.TrimSpace(string(in.Rate)), "\""))
		if err != nil {
			return toolError(err)
		}
		transfer.Rate = domain.Price(rate)
	}
	if transfer.MadeAt, err = parseToolDate(in.MadeAt, a.expenses); err != nil {
		return toolError(err)
	}
	return a.recordTransfer(ctx, in, transfer)
}

func (a *Agent) deleteTransfer(ctx context.Context, userID int64, raw string) string {
	var in struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	transfer, err := a.expenses.DeleteTransfer(ctx, in.ID, &userID)
	if err != nil {
		return toolError(err)
	}
	return encoded(map[string]any{"deleted": true, "transfer": transfer})
}

type setAccountBalanceArgs struct {
	Account    string          `json:"account"`
	Balance    json.RawMessage `json:"balance"`
	FixOpening bool            `json:"fix_opening"`
}

type BalanceChoice struct {
	UserID    int64
	AccountID int64
	Name      string
	Currency  string
	Before    domain.Money
	After     domain.Money
	First     bool
}

type balanceChoiceKey struct{}

func WithBalanceChoice(ctx context.Context) (context.Context, *BalanceChoice) {
	choice := &BalanceChoice{}
	return context.WithValue(ctx, balanceChoiceKey{}, choice), choice
}

func balanceChoiceFrom(ctx context.Context) *BalanceChoice {
	choice, _ := ctx.Value(balanceChoiceKey{}).(*BalanceChoice)
	return choice
}

func (a *Agent) setAccountBalance(ctx context.Context, userID int64, raw string) string {
	var in setAccountBalanceArgs
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return toolError(err)
	}
	if a.investments == nil {
		return toolError(errors.New("сверка остатков недоступна"))
	}
	actual, err := domain.ParseSignedMoneyJSON(in.Balance)
	if err != nil {
		return toolError(err)
	}
	extras, err := a.expenses.AccountBalances(ctx, &userID)
	if err != nil {
		return toolError(err)
	}
	accountID := int64(0)
	if strings.TrimSpace(in.Account) != "" {
		account, err := a.expenses.FindAccount(ctx, userID, in.Account)
		if err != nil {
			return toolError(err)
		}
		accountID = account.ID
	} else {
		names := []string{domain.MainAccountName}
		for _, account := range extras.Items {
			if !account.Archived {
				names = append(names, fmt.Sprintf("%s (%s)", account.Name, account.Currency))
			}
		}
		if len(names) > 1 {
			return toolError(fmt.Errorf("спроси, на каком счёте этот остаток: %s", strings.Join(names, ", ")))
		}
	}
	summary, err := a.expenses.Summary(ctx, domain.SummaryFilter{UserID: &userID})
	if err != nil {
		return toolError(err)
	}
	account, err := a.investments.Account(ctx, userID, accountID, summary, extras)
	if err != nil {
		return toolError(err)
	}
	if actual == account.Balance {
		return encoded(domain.Reconciliation{AccountID: account.ID, Name: account.Name, Currency: account.Currency, Before: actual, After: actual})
	}
	first := false
	if account.Main() && balanceChoiceFrom(ctx) != nil {
		openings, err := a.investments.Openings(ctx, &userID)
		if err != nil {
			return toolError(err)
		}
		first = len(openings) == 0 || !openings[0].Set
	}
	if choice := balanceChoiceFrom(ctx); choice != nil {
		*choice = BalanceChoice{UserID: userID, AccountID: account.ID, Name: account.Name, Currency: account.Currency, Before: account.Balance, After: actual, First: first}
		return encoded(map[string]any{"needs_balance_choice": true})
	}
	result, err := a.reconcileAccountCurrent(ctx, userID, accountID, actual, in.FixOpening, nil)
	if err != nil {
		return toolError(err)
	}
	return encoded(result)
}

func (a *Agent) ApplyBalanceChoice(ctx context.Context, userID int64, choice BalanceChoice, fixOpening bool) (domain.Reconciliation, error) {
	if userID <= 0 || choice.UserID != userID {
		return domain.Reconciliation{}, fmt.Errorf("%w: счёт не найден", domain.ErrValidation)
	}
	release, _ := a.userLock(userID)
	defer release()
	return a.reconcileAccountCurrent(ctx, userID, choice.AccountID, choice.After, fixOpening, &choice)
}

func (a *Agent) reconcileAccountCurrent(ctx context.Context, userID, accountID int64, actual domain.Money, fixOpening bool, choice *BalanceChoice) (domain.Reconciliation, error) {
	return a.expenses.ReconcileCurrent(ctx, userID, accountID, actual, fixOpening,
		func(txCtx context.Context) (domain.AccountBalance, error) {
			extras, err := a.expenses.AccountBalances(txCtx, &userID)
			if err != nil {
				return domain.AccountBalance{}, err
			}
			summary, err := a.expenses.Summary(txCtx, domain.SummaryFilter{UserID: &userID})
			if err != nil {
				return domain.AccountBalance{}, err
			}
			account, err := a.investments.Account(txCtx, userID, accountID, summary, extras)
			if err != nil {
				return domain.AccountBalance{}, err
			}
			if choice != nil && (account.Name != choice.Name || account.Currency != choice.Currency || account.Balance != choice.Before) {
				return domain.AccountBalance{}, fmt.Errorf("%w: баланс счёта уже изменился; назови актуальную сумму ещё раз", domain.ErrValidation)
			}
			return account, nil
		},
		func(txCtx context.Context, in domain.ReconcileAccount) (domain.Reconciliation, error) {
			return a.investments.Reconcile(txCtx, in, a.expenses.Reconcile)
		})
}
