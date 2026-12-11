package invest

import (
	"context"
	"fmt"
	"github.com/KostyaTarasov/task-expenses/internal/app/budget"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func (s *Service) NetWorth(ctx context.Context, userID *int64, summary domain.Summary, accounts []domain.AccountBalance) (domain.NetWorth, error) {
	return s.netWorthWithQuotes(ctx, userID, summary, accounts, true)
}

func (s *Service) CachedNetWorth(ctx context.Context, userID *int64, summary domain.Summary, accounts []domain.AccountBalance) (domain.NetWorth, error) {
	return s.netWorthWithQuotes(ctx, userID, summary, accounts, false)
}

func (s *Service) netWorthWithQuotes(ctx context.Context, userID *int64, summary domain.Summary, accounts []domain.AccountBalance, refresh bool) (domain.NetWorth, error) {
	portfolio, err := s.portfolio(ctx, userID, refresh)
	if err != nil {
		return domain.NetWorth{}, err
	}
	worth, _, err := s.netWorth(ctx, userID, summary, accounts, portfolio)
	return worth, err
}

// netWorth возвращает капитал и дополнительные счета с учётом покупок, вкладов и долгов, прошедших через них.
func (s *Service) netWorth(ctx context.Context, userID *int64, summary domain.Summary, accounts []domain.AccountBalance, portfolio domain.Portfolio) (domain.NetWorth, []domain.AccountBalance, error) {
	deposits, err := s.ListDeposits(ctx, userID)
	if err != nil {
		return domain.NetWorth{}, nil, err
	}
	openings, err := s.openings(ctx, userID)
	if err != nil {
		return domain.NetWorth{}, nil, err
	}
	return s.netWorthPrepared(ctx, summary, accounts, portfolio, deposits, openings)
}

func (s *Service) netWorthPrepared(ctx context.Context, summary domain.Summary, accounts []domain.AccountBalance, portfolio domain.Portfolio, deposits []domain.DepositView, openings map[int64]domain.Opening) (domain.NetWorth, []domain.AccountBalance, error) {
	flows := s.newAccountFlows(accounts)
	worth := domain.NetWorth{IncomeAmount: summary.IncomeAmount, ExpenseAmount: summary.ExpenseAmount, Warning: portfolio.Warning, StalePrices: portfolio.StalePrices}
	for _, opening := range openings {
		worth.OpeningCash += opening.Cash
	}
	for _, position := range portfolio.Positions {
		if position.ValueRUB == nil {
			worth.Warning = "Для части активов нет котировок, они не учтены в итоге"
		} else {
			worth.AssetsValue += *position.ValueRUB
			if position.AssetType == domain.CryptoAsset {
				worth.CryptoValue += *position.ValueRUB
				worth.CoinMarketCap = portfolio.CoinMarketCap
			} else {
				worth.StocksValue += *position.ValueRUB
			}
		}
	}
	for _, position := range portfolio.All() {
		for _, lot := range position.Lots {
			if openings[lot.UserID].Owned(lot.PreStart, lot.BoughtAt.Time) {
				continue
			}
			if cost := s.lotCostRUB(ctx, position, lot); cost != nil {
				worth.InvestedInAssets += *cost
				flows.add(ctx, lot.AccountID, -lot.Cost, string(lot.CostCurrency), -*cost, lot.BoughtAt.Time)
			} else {
				worth.Warning = "Для части покупок не удалось определить стоимость в рублях; свободные деньги и итог неполные"
			}
		}
		for _, sale := range position.Sales {
			if openings[sale.UserID].Before(sale.SoldAt.Time) {
				continue
			}
			if proceeds := s.saleRUB(ctx, position, sale); proceeds != nil {
				worth.AssetsSold += *proceeds
				flows.add(ctx, sale.AccountID, sale.Proceeds, string(sale.Currency), *proceeds, sale.SoldAt.Time)
			} else {
				worth.Warning = "Для части продаж не удалось определить сумму в рублях; свободные деньги и итог неполные"
			}
		}
	}
	today := s.today()
	for _, deposit := range deposits {
		if deposit.ClosedAt == nil {
			if deposit.ValueRUB == nil {
				worth.Warning = "Для части вкладов нет курса валюты, они не учтены в итоге"
			} else {
				worth.DepositsValue += *deposit.ValueRUB
			}
		}
		cash := s.depositCash(ctx, deposit.Deposit, openings[deposit.UserID], deposit.OpenedAt.AddDate(0, 0, -1), today, flows)
		worth.InvestedInDeposits += cash.invested
		worth.DepositReturned += cash.returned
		worth.DepositPaidOut += cash.paidOut
		if cash.warning != "" {
			worth.Warning = cash.warning
		}
	}
	if s.debts != nil {
		for _, opening := range openings {
			balance, err := s.debts.Balance(ctx, opening.UserID, opening.StartedAt.Time)
			if err != nil {
				return domain.NetWorth{}, nil, err
			}
			worth.DebtsCashShift += balance.CashShift
			for _, flow := range balance.Flows {
				flows.add(ctx, flow.AccountID, flow.Amount, flow.Currency, flow.RUB, today)
			}
			worth.DebtsOwedToMe += balance.OwedToMe
			worth.DebtsIOwe += balance.IOwe
			if balance.Warning != "" {
				worth.Warning = balance.Warning
			}
		}
	}
	// Деньги на дополнительных счетах уже входят в свободные деньги по курсу на дни операций:
	// стартовый остаток — если это новые деньги, остальное — через доходы, расходы, курсовую разницу
	// переводов, покупки, вклады и долги. Сверху добавляется только переоценка валютных счетов
	// к сегодняшнему курсу.
	accounts = flows.apply(ctx, accounts, today)
	if flows.warning != "" {
		worth.Warning = flows.warning
	}
	for _, account := range accounts {
		if account.OpeningUntracked {
			worth.OpeningCash += account.OpeningRUB
		}
		if account.ValueRUB == nil {
			if worth.Warning == "" {
				worth.Warning = "Для части валютных счетов нет курса ЦБ на сегодня, они учтены по курсу на дни операций"
			}
			continue
		}
		worth.Revaluation += *account.ValueRUB - account.BookedRUB
	}
	worth.FreeCash = worth.OpeningCash + worth.IncomeAmount - worth.ExpenseAmount - worth.InvestedInAssets - worth.InvestedInDeposits + worth.DepositReturned + worth.DepositPaidOut + worth.AssetsSold + worth.DebtsCashShift + worth.Revaluation
	worth.Total = worth.FreeCash + worth.AssetsValue + worth.DepositsValue + worth.DebtsOwedToMe - worth.DebtsIOwe
	return worth, accounts, nil
}

// Accounts дополняет счета пользователя основным рублёвым. Его остаток — свободные деньги без переоценки
// минус остальные счета по курсу на дни операций: на нём оказывается всё, что не привязано к другим
// счетам, — операции без счёта, стартовые накопления, а также покупки, вклады и долги без счёта. Поэтому сумма
// всех счетов всегда равна свободным деньгам из «Всего денег».
func (s *Service) Accounts(ctx context.Context, userID int64, summary domain.Summary, extras domain.AccountList) (domain.AccountList, error) {
	portfolio, err := s.portfolio(ctx, &userID, false)
	if err != nil {
		return domain.AccountList{}, err
	}
	worth, accounts, err := s.netWorth(ctx, &userID, summary, extras.Items, portfolio)
	if err != nil {
		return domain.AccountList{}, err
	}
	return s.accountList(ctx, userID, worth, accounts, extras)
}

// Capital — капитал и счета за один расчёт для экрана «Капитал»: NetWorth и Accounts по отдельности
// дважды собирали бы портфель, вклады, стартовые накопления и долги. Цифры те же, запросов вдвое меньше.
func (s *Service) Capital(ctx context.Context, userID int64, summary domain.Summary, extras domain.AccountList) (domain.NetWorth, domain.AccountList, error) {
	return s.capital(ctx, userID, summary, extras, nil)
}

// accountList добавляет к посчитанным счетам основной рублёвый (как описано у Accounts).
func (s *Service) accountList(ctx context.Context, userID int64, worth domain.NetWorth, accounts []domain.AccountBalance, extras domain.AccountList) (domain.AccountList, error) {
	openings, err := s.openings(ctx, &userID)
	if err != nil {
		return domain.AccountList{}, err
	}
	return capitalAccountList(userID, worth, accounts, extras, openings[userID]), nil
}

func capitalAccountList(userID int64, worth domain.NetWorth, accounts []domain.AccountBalance, extras domain.AccountList, opening domain.Opening) domain.AccountList {
	main := domain.MainAccount(userID)
	main.OpeningBalance, main.OpenedAt = opening.Cash, opening.StartedAt
	balance := worth.FreeCash - worth.Revaluation
	for _, account := range accounts {
		balance -= account.BookedRUB
	}
	warning := extras.Warning
	for _, account := range accounts {
		if account.ValueRUB == nil {
			warning = "Для части валютных счетов нет курса ЦБ на сегодня, они учтены по курсу на дни операций"
		}
	}
	list := domain.AccountList{
		Items:    append([]domain.AccountBalance{{Account: main, Balance: balance, BookedRUB: balance, ValueRUB: &balance}}, accounts...),
		TotalRUB: worth.FreeCash,
		Warning:  warning,
	}
	return list
}

func (s *Service) Openings(ctx context.Context, userID *int64) ([]domain.Opening, error) {
	if userID != nil && *userID <= 0 {
		return nil, fmt.Errorf("%w: некорректный user_id", domain.ErrValidation)
	}
	return s.repo.ListOpenings(ctx, userID)
}

// SetOpening записывает деньги на руках к началу учёта; без даты началом учёта считается сегодня.
func (s *Service) SetOpening(ctx context.Context, in domain.Opening) (domain.Opening, error) {
	if in.UserID <= 0 {
		return domain.Opening{}, fmt.Errorf("%w: требуется user_id", domain.ErrValidation)
	}
	if in.Cash < 0 {
		return domain.Opening{}, fmt.Errorf("%w: стартовая сумма не может быть отрицательной", domain.ErrValidation)
	}
	if in.StartedAt.IsZero() {
		in.StartedAt = domain.Date{Time: s.today()}
		existing, err := s.repo.ListOpenings(ctx, &in.UserID)
		if err != nil {
			return domain.Opening{}, err
		}
		if len(existing) > 0 && !existing[0].StartedAt.IsZero() {
			in.StartedAt = existing[0].StartedAt
		}
	}
	if !budget.ValidDate(in.StartedAt.Time) {
		return domain.Opening{}, fmt.Errorf("%w: дата начала учёта должна быть в формате YYYY-MM-DD", domain.ErrValidation)
	}
	in.StartedAt = domain.Date{Time: budget.DateOnly(in.StartedAt.Time, s.location)}
	if in.StartedAt.After(s.today()) {
		return domain.Opening{}, fmt.Errorf("%w: дата начала учёта не может быть в будущем", domain.ErrValidation)
	}
	if currency := strings.ToUpper(strings.TrimSpace(in.Currency)); currency != "" && currency != "RUB" {
		if !budget.ValidCurrency(currency) {
			return domain.Opening{}, fmt.Errorf("%w: код валюты должен состоять из трёх латинских букв, например GEL", domain.ErrValidation)
		}
		if s.rates == nil {
			return domain.Opening{}, fmt.Errorf("%w: суммы в валюте не поддерживаются, укажи сумму в рублях", domain.ErrValidation)
		}
		rate, err := s.rates.Rate(ctx, currency, in.StartedAt.Time)
		if err != nil {
			return domain.Opening{}, fmt.Errorf("%w: не удалось получить курс %s, укажи сумму в рублях", domain.ErrValidation, currency)
		}
		in.Cash = domain.ConvertAt(in.Cash, rate)
	}
	return s.repo.SetOpening(ctx, in)
}

// Reconcile сверяет остаток счёта с фактическим. Если на основном счёте стартовые накопления ещё не
// указывали или просили поправить ошибку в них (FixOpening), разница меняет стартовые накопления: это
// деньги, которые были до учёта, и бюджет месяца они не трогают. Остальное записывает корректировкой
// reconcile; туда же возвращается случай, когда стартовая сумма вышла бы отрицательной.
func (s *Service) Reconcile(ctx context.Context, in domain.ReconcileAccount, reconcile func(context.Context, domain.ReconcileAccount) (domain.Reconciliation, error)) (domain.Reconciliation, error) {
	difference := in.Actual - in.Account.Balance
	if !in.Account.Main() || in.UserID <= 0 || in.Account.UserID != in.UserID || difference == 0 {
		return reconcile(ctx, in)
	}
	openings, err := s.repo.ListOpenings(ctx, &in.UserID)
	if err != nil {
		return domain.Reconciliation{}, err
	}
	var opening domain.Opening
	if len(openings) > 0 {
		opening = openings[0]
	}
	if opening.Set && !in.FixOpening {
		return reconcile(ctx, in)
	}
	cash := opening.Cash + difference
	if cash < 0 {
		if in.FixOpening {
			return domain.Reconciliation{}, fmt.Errorf("%w: стартовые накопления получились бы отрицательными — запиши разницу как корректировку", domain.ErrValidation)
		}
		return reconcile(ctx, in)
	}
	if _, err := s.SetOpening(ctx, domain.Opening{UserID: in.UserID, Cash: cash, StartedAt: opening.StartedAt}); err != nil {
		return domain.Reconciliation{}, err
	}
	account := in.Account
	return domain.Reconciliation{Name: account.Name, Currency: account.Currency, Before: account.Balance, After: in.Actual, Difference: difference, OpeningFixed: true}, nil
}

func (s *Service) openings(ctx context.Context, userID *int64) (map[int64]domain.Opening, error) {
	list, err := s.repo.ListOpenings(ctx, userID)
	if err != nil {
		return nil, err
	}
	openings := make(map[int64]domain.Opening, len(list))
	for _, opening := range list {
		openings[opening.UserID] = opening
	}
	return openings, nil
}

// Account возвращает один счёт пользователя с остатком; 0 — основной.
func (s *Service) Account(ctx context.Context, userID, accountID int64, summary domain.Summary, extras domain.AccountList) (domain.AccountBalance, error) {
	list, err := s.Accounts(ctx, userID, summary, extras)
	if err != nil {
		return domain.AccountBalance{}, err
	}
	for _, account := range list.Items {
		if account.ID == accountID {
			return account, nil
		}
	}
	return domain.AccountBalance{}, fmt.Errorf("%w: счёт не найден", domain.ErrValidation)
}
