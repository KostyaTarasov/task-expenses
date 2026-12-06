package budget

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type AccountRepository interface {
	CreateAccount(context.Context, domain.CreateAccount) (domain.Account, error)
	GetAccount(context.Context, int64, *int64) (domain.Account, error)
	ListAccounts(context.Context, *int64) ([]domain.AccountTotals, error)
	UpdateAccount(context.Context, int64, *int64, domain.UpdateAccount) (domain.Account, error)
	DeleteAccount(context.Context, int64, *int64) (domain.Account, error)
	CreateTransfer(context.Context, domain.NewTransfer) (domain.TransferResult, error)
	ListTransfers(context.Context, domain.TransferFilter) (domain.TransferList, error)
	DeleteTransfer(context.Context, int64, *int64) (domain.Transfer, error)
}

// WithAccounts включает дополнительные счета и переводы между ними.
func (s *Service) WithAccounts(repo AccountRepository) *Service {
	s.accounts = repo
	return s
}

const maxAccountName = 40

var errTransferLinked = fmt.Errorf("%w: это курсовая разница перевода, она меняется вместе с ним — удали перевод во вкладке «Счета» и запиши заново", domain.ErrValidation)

func normalizeCurrency(code string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "" {
		return "RUB"
	}
	return code
}

func (s *Service) accountsEnabled() error {
	if s.accounts == nil {
		return fmt.Errorf("%w: счета не подключены", domain.ErrValidation)
	}
	return nil
}

func accountName(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		return "", fmt.Errorf("%w: укажи название счёта", domain.ErrValidation)
	}
	if utf8.RuneCountInString(name) > maxAccountName {
		return "", fmt.Errorf("%w: название счёта должно быть не длиннее %d символов", domain.ErrValidation, maxAccountName)
	}
	if strings.HasPrefix(strings.ToLower(name), "основн") {
		return "", fmt.Errorf("%w: «%s» — рублёвый счёт по умолчанию, выбери название, которое не начинается так же", domain.ErrValidation, domain.MainAccountName)
	}
	return name, nil
}

func (s *Service) rate(ctx context.Context, currency string, date time.Time) (domain.Price, error) {
	if s.rates == nil {
		return 0, fmt.Errorf("%w: курсы валют не подключены, доступны только рубли", domain.ErrValidation)
	}
	rate, err := s.rates.Rate(ctx, currency, date)
	if err != nil {
		return 0, fmt.Errorf("%w: не удалось получить курс ЦБ для %s на %s", domain.ErrValidation, currency, date.Format("2006-01-02"))
	}
	return rate, nil
}

func (s *Service) rubles(ctx context.Context, amount domain.Money, currency string, date time.Time) (domain.Money, error) {
	if currency == "RUB" {
		return amount, nil
	}
	rate, err := s.rate(ctx, currency, date)
	if err != nil {
		return 0, err
	}
	return domain.ConvertAt(amount, rate), nil
}

func (s *Service) accountDate(value time.Time, what string) (time.Time, error) {
	if value.IsZero() {
		return s.today(), nil
	}
	if !ValidDate(value) {
		return time.Time{}, fmt.Errorf("%w: %s должна быть в формате YYYY-MM-DD", domain.ErrValidation, what)
	}
	value = DateOnly(value, s.location)
	if value.After(s.today()) {
		return time.Time{}, fmt.Errorf("%w: %s не может быть в будущем", domain.ErrValidation, what)
	}
	return value, nil
}

func (s *Service) CreateAccount(ctx context.Context, in domain.CreateAccount) (domain.Account, error) {
	prepared, err := s.PrepareAccount(ctx, in)
	if err != nil {
		return domain.Account{}, err
	}
	return s.accounts.CreateAccount(ctx, prepared)
}

func (s *Service) PrepareAccount(ctx context.Context, in domain.CreateAccount) (domain.CreateAccount, error) {
	if err := s.accountsEnabled(); err != nil {
		return domain.CreateAccount{}, err
	}
	if in.UserID <= 0 {
		return domain.CreateAccount{}, fmt.Errorf("%w: требуется user_id", domain.ErrValidation)
	}
	name, err := accountName(in.Name)
	if err != nil {
		return domain.CreateAccount{}, err
	}
	in.Name = name
	in.Currency = normalizeCurrency(in.Currency)
	if !ValidCurrency(in.Currency) && in.Currency != "USDT" {
		return domain.CreateAccount{}, fmt.Errorf("%w: код валюты счёта — например GEL, USD или USDT", domain.ErrValidation)
	}
	if in.OpeningBalance < 0 {
		return domain.CreateAccount{}, fmt.Errorf("%w: стартовый остаток не может быть отрицательным", domain.ErrValidation)
	}
	if in.OpenedAt, err = s.accountDate(in.OpenedAt, "дата остатка"); err != nil {
		return domain.CreateAccount{}, err
	}
	if in.OpeningRUB, err = s.rubles(ctx, in.OpeningBalance, in.Currency, in.OpenedAt); err != nil {
		return domain.CreateAccount{}, err
	}
	return in, nil
}

func (s *Service) UpdateAccount(ctx context.Context, id int64, userID *int64, in domain.UpdateAccount) (domain.Account, error) {
	if err := s.accountsEnabled(); err != nil {
		return domain.Account{}, err
	}
	if id <= 0 {
		return domain.Account{}, fmt.Errorf("%w: некорректный ID счёта", domain.ErrValidation)
	}
	if in.Name == nil && in.OpeningBalance == nil && in.OpenedAt == nil && in.Archived == nil && in.OpeningUntracked == nil {
		return domain.Account{}, fmt.Errorf("%w: нужно указать хотя бы одно поле для изменения", domain.ErrValidation)
	}
	current, err := s.accounts.GetAccount(ctx, id, userID)
	if err != nil {
		return domain.Account{}, err
	}
	if in.Name != nil {
		name, err := accountName(*in.Name)
		if err != nil {
			return domain.Account{}, err
		}
		in.Name = &name
	}
	if in.OpeningBalance != nil && *in.OpeningBalance < 0 {
		return domain.Account{}, fmt.Errorf("%w: стартовый остаток не может быть отрицательным", domain.ErrValidation)
	}
	if in.OpenedAt != nil {
		if in.OpenedAt.IsZero() {
			return domain.Account{}, fmt.Errorf("%w: укажи дату остатка", domain.ErrValidation)
		}
		date, err := s.accountDate(*in.OpenedAt, "дата остатка")
		if err != nil {
			return domain.Account{}, err
		}
		in.OpenedAt = &date
	}
	if in.OpeningBalance != nil || in.OpenedAt != nil {
		balance, date := current.OpeningBalance, current.OpenedAt.Time
		if in.OpeningBalance != nil {
			balance = *in.OpeningBalance
		}
		if in.OpenedAt != nil {
			date = *in.OpenedAt
		}
		rub, err := s.rubles(ctx, balance, current.Currency, date)
		if err != nil {
			return domain.Account{}, err
		}
		in.OpeningRUB = &rub
	}
	return s.accounts.UpdateAccount(ctx, id, userID, in)
}

// DeleteAccount удаляет счёт без операций; счёт с операциями можно только убрать в архив.
func (s *Service) DeleteAccount(ctx context.Context, id int64, userID *int64) (domain.Account, error) {
	if err := s.accountsEnabled(); err != nil {
		return domain.Account{}, err
	}
	if id <= 0 {
		return domain.Account{}, fmt.Errorf("%w: некорректный ID счёта", domain.ErrValidation)
	}
	return s.accounts.DeleteAccount(ctx, id, userID)
}

// AccountBalances возвращает дополнительные счета (без основного) с остатками.
func (s *Service) Account(ctx context.Context, userID int64, accountID *int64) (domain.Account, error) {
	if userID <= 0 || accountID != nil && *accountID < 0 {
		return domain.Account{}, fmt.Errorf("%w: некорректный пользователь или счёт", domain.ErrValidation)
	}
	if accountID == nil || *accountID == 0 {
		return domain.MainAccount(userID), nil
	}
	if err := s.accountsEnabled(); err != nil {
		return domain.Account{}, err
	}
	account, err := s.accounts.GetAccount(ctx, *accountID, &userID)
	if err != nil {
		return domain.Account{}, fmt.Errorf("загрузить счёт: %w", err)
	}
	return account, nil
}

func (s *Service) AccountBalances(ctx context.Context, userID *int64) (domain.AccountList, error) {
	list := domain.AccountList{Items: []domain.AccountBalance{}}
	if s.accounts == nil {
		return list, nil
	}
	if userID != nil && *userID <= 0 {
		return list, fmt.Errorf("%w: некорректный user_id", domain.ErrValidation)
	}
	totals, err := s.accounts.ListAccounts(ctx, userID)
	if err != nil {
		return list, err
	}
	today := s.today()
	items := make([]domain.AccountBalance, len(totals))
	type rateResult struct {
		value domain.Money
		err   error
	}
	rates := make([]rateResult, len(totals))
	var wg sync.WaitGroup
	for i, t := range totals {
		item := domain.AccountBalance{Account: t.Account, Balance: t.Balance(), BookedRUB: t.BookedRUB()}
		items[i] = item
		if item.Balance == 0 {
			rates[i] = rateResult{}
			continue
		}
		wg.Add(1)
		go func(index int, currency string, balance domain.Money) {
			defer wg.Done()
			value, err := s.rubles(ctx, balance, currency, today)
			rates[index] = rateResult{value: value, err: err}
		}(i, t.Currency, item.Balance)
	}
	wg.Wait()
	for i := range totals {
		item := items[i]
		result := rates[i]
		if result.err == nil {
			value := result.value
			item.ValueRUB = &value
			list.TotalRUB += value
		} else {
			list.Warning = "Для части валютных счетов нет курса ЦБ на сегодня, они учтены по курсу на дни операций"
			list.TotalRUB += item.BookedRUB
		}
		list.Items = append(list.Items, item)
	}
	return list, nil
}

// FindAccount ищет активный счёт пользователя по названию или коду валюты; «основной» или пустое
// название — основной рублёвый счёт.
func (s *Service) FindAccount(ctx context.Context, userID int64, name string) (domain.Account, error) {
	query := strings.ToLower(strings.Join(strings.Fields(name), " "))
	if query == "" || strings.HasPrefix(query, "основн") {
		return domain.MainAccount(userID), nil
	}
	if s.accounts == nil {
		return domain.Account{}, fmt.Errorf("%w: кроме основного счетов нет", domain.ErrValidation)
	}
	totals, err := s.accounts.ListAccounts(ctx, &userID)
	if err != nil {
		return domain.Account{}, err
	}
	names := []string{domain.MainAccountName}
	var partial, byCurrency []domain.Account
	for _, t := range totals {
		if t.Archived {
			continue
		}
		names = append(names, fmt.Sprintf("%s (%s)", t.Name, t.Currency))
		lower := strings.ToLower(t.Name)
		switch {
		case lower == query:
			return t.Account, nil
		case strings.Contains(lower, query) || strings.Contains(query, lower):
			partial = append(partial, t.Account)
		case strings.EqualFold(t.Currency, query):
			byCurrency = append(byCurrency, t.Account)
		}
	}
	if len(partial) == 1 {
		return partial[0], nil
	}
	if len(partial) == 0 && len(byCurrency) == 1 {
		return byCurrency[0], nil
	}
	return domain.Account{}, fmt.Errorf("%w: не понял, какой это счёт: «%s». Счета: %s", domain.ErrValidation, strings.TrimSpace(name), strings.Join(names, ", "))
}

func effectiveInputCurrency(code string) string {
	code = normalizeCurrency(code)
	if code == "USDT" {
		return "USD"
	}
	return code
}

func (s *Service) ForeignCurrencies(ctx context.Context, userID int64) ([]string, error) {
	if s.accounts == nil {
		return nil, nil
	}
	totals, err := s.accounts.ListAccounts(ctx, &userID)
	if err != nil {
		return nil, err
	}
	var currencies []string
	seen := map[string]bool{"RUB": true}
	for _, t := range totals {
		code := effectiveInputCurrency(t.Currency)
		if !t.Archived && ValidCurrency(code) && !seen[code] {
			seen[code] = true
			currencies = append(currencies, code)
		}
	}
	return currencies, nil
}

func (s *Service) CurrencyChoices(ctx context.Context, userID int64, includeDefaults bool) []string {
	currencies := []string{"RUB"}
	foreign, err := s.ForeignCurrencies(ctx, userID)
	if err == nil {
		for _, code := range foreign {
			if ValidCurrency(code) && !slices.Contains(currencies, code) {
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

func (s *Service) DefaultAccountCandidates(ctx context.Context, userID int64, currency string) ([]domain.Account, error) {
	currency = effectiveInputCurrency(currency)
	if currency == "RUB" {
		accounts := []domain.Account{domain.MainAccount(userID)}
		if s.accounts == nil {
			return accounts, nil
		}
		totals, err := s.accounts.ListAccounts(ctx, &userID)
		if err != nil {
			return nil, err
		}
		for _, item := range totals {
			if !item.Archived && item.Currency == "RUB" && item.UserID == userID {
				accounts = append(accounts, item.Account)
			}
		}
		return accounts, nil
	}
	if s.accounts == nil {
		return nil, nil
	}
	totals, err := s.accounts.ListAccounts(ctx, &userID)
	if err != nil {
		return nil, err
	}
	var accounts []domain.Account
	for _, item := range totals {
		if !item.Archived && equivalentTransferCurrency(item.Currency, currency) {
			accounts = append(accounts, item.Account)
		}
	}
	return accounts, nil
}

func (s *Service) operationAccount(ctx context.Context, userID int64, requested *int64, currency string) (*domain.Account, error) {
	if requested != nil {
		if *requested == 0 {
			return nil, nil
		}
		if err := s.accountsEnabled(); err != nil {
			return nil, err
		}
		account, err := s.accounts.GetAccount(ctx, *requested, &userID)
		if errors.Is(err, domain.ErrAccountNotFound) {
			return nil, fmt.Errorf("%w: счёт не найден", domain.ErrValidation)
		}
		if err != nil {
			return nil, err
		}
		if account.Archived {
			return nil, fmt.Errorf("%w: счёт «%s» в архиве", domain.ErrValidation, account.Name)
		}
		return &account, nil
	}
	accounts, err := s.CurrencyAccounts(ctx, userID, currency)
	if err != nil || len(accounts) != 1 {
		return nil, err
	}
	return &accounts[0], nil
}

func (s *Service) PhotoAccountCandidates(ctx context.Context, userID int64, currency string) ([]domain.Account, error) {
	if normalizeCurrency(currency) != "RUB" {
		return s.CurrencyAccounts(ctx, userID, currency)
	}
	return s.DefaultAccountCandidates(ctx, userID, "RUB")
}

func (s *Service) CurrencyAccounts(ctx context.Context, userID int64, currency string) ([]domain.Account, error) {
	currency = normalizeCurrency(currency)
	if s.accounts == nil || currency == "RUB" {
		return nil, nil
	}
	totals, err := s.accounts.ListAccounts(ctx, &userID)
	if err != nil {
		return nil, err
	}
	var exact, equivalent []domain.Account
	for _, t := range totals {
		if t.Archived || !equivalentTransferCurrency(t.Currency, currency) {
			continue
		}
		if t.Currency == currency {
			exact = append(exact, t.Account)
		} else {
			equivalent = append(equivalent, t.Account)
		}
	}
	if len(exact) > 0 {
		return exact, nil
	}
	return equivalent, nil
}

func (s *Service) PickAccount(ctx context.Context, userID int64, requested *int64, currency string) (*int64, error) {
	account, err := s.operationAccount(ctx, userID, requested, currency)
	if err != nil || account == nil {
		return nil, err
	}
	return &account.ID, nil
}

func (s *Service) accountAmount(ctx context.Context, account domain.Account, original domain.Money, currency string, rubles domain.Money, date time.Time) (domain.Money, error) {
	switch {
	case equivalentTransferCurrency(account.Currency, normalizeCurrency(currency)):
		return original, nil
	case account.Currency == "RUB":
		return rubles, nil
	}
	rate, err := s.rate(ctx, account.Currency, date)
	if err != nil {
		return 0, err
	}
	value := domain.ConvertBack(rubles, rate)
	if !value.Valid() {
		return 0, fmt.Errorf("%w: сумма в валюте счёта получилась нулевой", domain.ErrValidation)
	}
	return value, nil
}

// placeOperation выбирает счёт новой операции и сумму в его валюте; nil — основной счёт.
func (s *Service) placeOperation(ctx context.Context, userID int64, requested *int64, original domain.Money, currency string, rubles domain.Money, date time.Time) (*int64, domain.Money, error) {
	account, err := s.operationAccount(ctx, userID, requested, currency)
	if err != nil || account == nil {
		return nil, 0, err
	}
	value, err := s.accountAmount(ctx, *account, original, currency, rubles, date)
	if err != nil {
		return nil, 0, err
	}
	return &account.ID, value, nil
}

// movedOperation пересчитывает счёт и сумму в его валюте, когда у операции меняется сумма или счёт.
// original — новая сумма в валюте currency (nil, если сумма прежняя), rubles — сумма в рублях после
// изменения. Возвращает 0 в качестве счёта, если операцию нужно перенести на основной.
func (s *Service) movedOperation(ctx context.Context, owner int64, current, requested *int64, original *domain.Money, currency string, rubles domain.Money, source *domain.OperationSource, date time.Time) (*int64, *domain.Money, error) {
	target := current
	if requested != nil {
		target = requested
	}
	if target == nil || *target == 0 {
		if requested != nil {
			main := int64(0)
			return &main, nil, nil
		}
		return nil, nil, nil
	}
	var account domain.Account
	if requested == nil || current != nil && *current == *requested {
		if err := s.accountsEnabled(); err != nil {
			return nil, nil, err
		}
		found, err := s.accounts.GetAccount(ctx, *target, &owner)
		if err != nil {
			return nil, nil, err
		}
		account = found
	} else {
		found, err := s.operationAccount(ctx, owner, target, "")
		if err != nil {
			return nil, nil, err
		}
		account = *found
	}
	amount := rubles
	if original != nil {
		amount = *original
	} else if source != nil {
		amount, currency = source.Amount, source.Currency
	} else {
		currency = "RUB"
	}
	value, err := s.accountAmount(ctx, account, amount, currency, rubles, date)
	if err != nil {
		return nil, nil, err
	}
	return &account.ID, &value, nil
}

// accountCurrency — валюта счёта операции: новая сумма без названной валюты считается в ней.
func (s *Service) accountCurrency(ctx context.Context, owner int64, accountID *int64) (string, error) {
	if accountID == nil || s.accounts == nil {
		return "", nil
	}
	account, err := s.accounts.GetAccount(ctx, *accountID, &owner)
	if err != nil {
		return "", err
	}
	return account.Currency, nil
}

func (s *Service) transferAccount(ctx context.Context, userID, id int64) (domain.Account, error) {
	if id == 0 {
		return domain.MainAccount(userID), nil
	}
	account, err := s.operationAccount(ctx, userID, &id, "")
	if err != nil {
		return domain.Account{}, err
	}
	return *account, nil
}

func (s *Service) CreateTransfer(ctx context.Context, in domain.CreateTransfer) (domain.TransferResult, error) {
	transfer, err := s.PrepareTransfer(ctx, in)
	if err != nil {
		return domain.TransferResult{}, err
	}
	return s.accounts.CreateTransfer(ctx, transfer)
}

func (s *Service) PrepareTransfer(ctx context.Context, in domain.CreateTransfer) (domain.NewTransfer, error) {
	if len(in.IdempotencyKey) > 80 || strings.ContainsAny(in.IdempotencyKey, " \t\n\r") {
		return domain.NewTransfer{}, fmt.Errorf("%w: некорректный ключ операции", domain.ErrValidation)
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return domain.NewTransfer{}, fmt.Errorf("подготовить ключ перевода: %w", err)
	}
	hash := sha256.Sum256(raw)
	requestHash := hex.EncodeToString(hash[:])
	if err := s.accountsEnabled(); err != nil {
		return domain.NewTransfer{}, err
	}
	if in.UserID <= 0 {
		return domain.NewTransfer{}, fmt.Errorf("%w: требуется user_id", domain.ErrValidation)
	}
	if !in.Amount.Valid() {
		return domain.NewTransfer{}, fmt.Errorf("%w: сумма перевода должна быть больше нуля", domain.ErrValidation)
	}
	if in.Fee < 0 || in.Received < 0 || in.Rate < 0 {
		return domain.NewTransfer{}, fmt.Errorf("%w: комиссия, полученная сумма и курс не могут быть отрицательными", domain.ErrValidation)
	}
	if in.Amount > math.MaxInt64-in.Fee {
		return domain.NewTransfer{}, fmt.Errorf("%w: сумма перевода с комиссией слишком велика", domain.ErrValidation)
	}
	if in.Destination == nil && in.FromAccountID == in.ToAccountID {
		return domain.NewTransfer{}, fmt.Errorf("%w: счёт списания и счёт зачисления совпадают", domain.ErrValidation)
	}
	if in.Destination != nil && in.ToAccountID != 0 {
		return domain.NewTransfer{}, fmt.Errorf("%w: выбери существующий или новый счёт зачисления", domain.ErrValidation)
	}
	if in.MadeAt, err = s.accountDate(in.MadeAt, "дата перевода"); err != nil {
		return domain.NewTransfer{}, err
	}
	from, err := s.transferAccount(ctx, in.UserID, in.FromAccountID)
	if err != nil {
		return domain.NewTransfer{}, err
	}
	var to domain.Account
	if in.Destination == nil {
		to, err = s.transferAccount(ctx, in.UserID, in.ToAccountID)
		if err != nil {
			return domain.NewTransfer{}, err
		}
	} else {
		account, err := s.PrepareAccount(ctx, domain.CreateAccount{UserID: in.UserID, Name: in.Destination.Name, Currency: in.Destination.Currency, OpenedAt: in.MadeAt})
		if err != nil {
			return domain.NewTransfer{}, err
		}
		in.Destination = &account
		to = domain.Account{Name: account.Name, Currency: account.Currency}
	}
	if in.Received == 0 {
		switch {
		case from.Currency == to.Currency:
			in.Received = in.Amount
		case in.Rate > 0:
			if in.Received, err = s.exchange(ctx, in.Amount, in.Rate, from.Currency, to.Currency, in.MadeAt); err != nil {
				return domain.NewTransfer{}, err
			}
		case equivalentTransferCurrency(from.Currency, to.Currency):
			in.Received = in.Amount
		default:
			return domain.NewTransfer{}, fmt.Errorf("%w: укажи, сколько пришло на счёт «%s» в %s, или курс обмена", domain.ErrValidation, to.Name, to.Currency)
		}
	}
	if from.Currency == to.Currency {
		in.Rate = 0
	}
	fromRUB, err := s.rubles(ctx, in.Amount+in.Fee, from.Currency, in.MadeAt)
	if err != nil {
		return domain.NewTransfer{}, err
	}
	toRUB, err := s.rubles(ctx, in.Received, to.Currency, in.MadeAt)
	if err != nil {
		return domain.NewTransfer{}, err
	}
	in.Comment = strings.TrimSpace(in.Comment)
	transfer := domain.NewTransfer{RequestHash: requestHash, CreateTransfer: in, FromRUB: fromRUB, ToRUB: toRUB}
	note := transferNote(from, to, in)
	switch diff := fromRUB - toRUB; {
	case diff > 0:
		transfer.Expense = &domain.CreateExpense{UserID: in.UserID, Amount: diff, Category: domain.TransferFees, SpentAt: in.MadeAt, Comment: note}
	case diff < 0:
		transfer.Income = &domain.CreateIncome{UserID: in.UserID, Amount: -diff, Category: domain.OtherIncome, ReceivedAt: in.MadeAt, Comment: "Выгода при обмене: " + note}
	}
	return transfer, nil
}

// exchange считает, сколько придёт по курсу обмена. Курс называют в обе стороны («29,5 рубля за лари»
// и «0,034 лари за рубль»), поэтому выбирается трактовка, при которой сумма ближе к пересчёту по курсу ЦБ.
func (s *Service) exchange(ctx context.Context, amount domain.Money, rate domain.Price, from, to string, date time.Time) (domain.Money, error) {
	expected, err := s.rubles(ctx, amount, from, date)
	if err != nil {
		return 0, err
	}
	if to != "RUB" {
		toRate, err := s.rate(ctx, to, date)
		if err != nil {
			return 0, err
		}
		expected = domain.ConvertBack(expected, toRate)
	}
	result := domain.ConvertBack(amount, rate)
	if multiplied := domain.ConvertAt(amount, rate); domain.Closer(multiplied, result, expected) {
		result = multiplied
	}
	if !result.Valid() {
		return 0, fmt.Errorf("%w: по такому курсу сумма зачисления получается нулевой", domain.ErrValidation)
	}
	return result, nil
}

func transferNote(from, to domain.Account, in domain.CreateTransfer) string {
	kind := "Перевод"
	if from.Currency != to.Currency {
		kind = "Обмен"
	}
	note := fmt.Sprintf("%s %s → %s: %s %s → %s %s", kind, from.Name, to.Name, in.Amount, from.Currency, in.Received, to.Currency)
	if in.Fee > 0 {
		note += fmt.Sprintf(", комиссия %s %s", in.Fee, from.Currency)
	}
	if in.Comment != "" {
		note += "; " + in.Comment
	}
	return note
}

func (s *Service) ListTransfers(ctx context.Context, f domain.TransferFilter) (domain.TransferList, error) {
	if s.accounts == nil {
		return domain.TransferList{Items: []domain.Transfer{}}, nil
	}
	if f.Limit < 0 || f.Offset < 0 {
		return domain.TransferList{}, fmt.Errorf("%w: limit и offset не могут быть отрицательными", domain.ErrValidation)
	}
	return s.accounts.ListTransfers(ctx, f)
}

// DeleteTransfer удаляет перевод вместе с записанной для него курсовой разницей.
func (s *Service) DeleteTransfer(ctx context.Context, id int64, userID *int64) (domain.Transfer, error) {
	if err := s.accountsEnabled(); err != nil {
		return domain.Transfer{}, err
	}
	if id <= 0 {
		return domain.Transfer{}, fmt.Errorf("%w: некорректный ID перевода", domain.ErrValidation)
	}
	return s.accounts.DeleteTransfer(ctx, id, userID)
}

// Reconcile сверяет остаток счёта с фактическим. Расчётный остаток не хранится, а складывается из операций,
// поэтому разница не «переписывается», а записывается: по умолчанию расходом или доходом «корректировка
// остатка» на этот счёт (деньги действительно ушли или пришли и попадают в бюджет месяца), а с FixOpening —
// исправлением стартового остатка без влияния на бюджет.
func (s *Service) Reconcile(ctx context.Context, in domain.ReconcileAccount) (domain.Reconciliation, error) {
	if in.UserID <= 0 || in.Account.UserID != in.UserID {
		return domain.Reconciliation{}, fmt.Errorf("%w: счёт не найден", domain.ErrValidation)
	}
	account := in.Account
	result := domain.Reconciliation{AccountID: account.ID, Name: account.Name, Currency: account.Currency, Before: account.Balance, After: in.Actual, Difference: in.Actual - account.Balance}
	if result.Difference == 0 {
		return result, nil
	}
	if in.FixOpening {
		if account.Main() {
			return domain.Reconciliation{}, fmt.Errorf("%w: стартовые деньги основного счёта — это стартовые накопления, исправь их там", domain.ErrValidation)
		}
		opening := account.OpeningBalance + result.Difference
		if opening < 0 {
			return domain.Reconciliation{}, fmt.Errorf("%w: стартовый остаток получился бы отрицательным — запиши разницу как корректировку", domain.ErrValidation)
		}
		if _, err := s.UpdateAccount(ctx, account.ID, &in.UserID, domain.UpdateAccount{OpeningBalance: &opening}); err != nil {
			return domain.Reconciliation{}, err
		}
		result.OpeningFixed = true
		return result, nil
	}
	accountID := account.ID
	comment := fmt.Sprintf("Сверка остатка «%s»: было %s, стало %s %s", account.Name, account.Balance, in.Actual, account.Currency)
	if result.Difference < 0 {
		expense, err := s.Create(ctx, domain.CreateExpense{UserID: in.UserID, Amount: -result.Difference, Currency: account.Currency, Category: domain.BalanceCorrection, Comment: comment, AccountID: &accountID, AllowDuplicate: true})
		if err != nil {
			return domain.Reconciliation{}, err
		}
		result.Expense = &expense
		return result, nil
	}
	income, err := s.CreateIncome(ctx, domain.CreateIncome{UserID: in.UserID, Amount: result.Difference, Currency: account.Currency, Category: domain.IncomeCorrection, Comment: comment, AccountID: &accountID, AllowDuplicate: true})
	if err != nil {
		return domain.Reconciliation{}, err
	}
	result.Income = &income
	return result, nil
}

func (s *Service) ReconcileCurrent(ctx context.Context, userID, accountID int64, actual domain.Money, fixOpening bool, load func(context.Context) (domain.AccountBalance, error), apply func(context.Context, domain.ReconcileAccount) (domain.Reconciliation, error)) (domain.Reconciliation, error) {
	if userID <= 0 || accountID < 0 {
		return domain.Reconciliation{}, fmt.Errorf("%w: счёт не найден", domain.ErrValidation)
	}
	var result domain.Reconciliation
	run := func(txCtx context.Context) error {
		account, err := load(txCtx)
		if err != nil {
			return err
		}
		result, err = apply(txCtx, domain.ReconcileAccount{UserID: userID, Account: account, Actual: actual, FixOpening: fixOpening})
		return err
	}
	var err error
	if locker, ok := s.repo.(interface {
		WithAccountLock(context.Context, int64, int64, func(context.Context) error) error
	}); ok {
		err = locker.WithAccountLock(ctx, userID, accountID, run)
	} else {
		err = run(ctx)
	}
	if err != nil {
		return domain.Reconciliation{}, err
	}
	return result, nil
}
