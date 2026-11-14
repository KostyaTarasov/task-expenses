package invest

import (
	"context"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type StartingAccounts interface {
	PrepareAccount(context.Context, domain.CreateAccount) (domain.CreateAccount, error)
	CreateAccount(context.Context, domain.CreateAccount) (domain.Account, error)
	AccountBalances(context.Context, *int64) (domain.AccountList, error)
	Atomic(context.Context, func(context.Context) error) error
	Transactional() bool
}

func (s *Service) PrepareStartingBalances(ctx context.Context, accounts StartingAccounts, userID int64, in domain.StartingBalances) (domain.StartingBalances, error) {
	count := len(in.Accounts) + len(in.Deposits)
	if in.Opening != nil {
		count++
	}
	if userID <= 0 || count == 0 || count > 10 {
		return domain.StartingBalances{}, fmt.Errorf("%w: укажи от одного до десяти счетов и вкладов", domain.ErrValidation)
	}
	var out domain.StartingBalances
	if in.Opening != nil {
		openings, err := s.Openings(ctx, &userID)
		if err != nil {
			return out, fmt.Errorf("проверить стартовые накопления: %w", err)
		}
		opening := domain.Opening{UserID: userID, Cash: in.Opening.Cash, StartedAt: domain.Date{Time: s.today()}}
		if len(openings) > 0 {
			if openings[0].Set {
				return out, fmt.Errorf("%w: стартовый остаток основного счёта уже задан", domain.ErrValidation)
			}
			if !openings[0].StartedAt.IsZero() {
				opening.StartedAt = openings[0].StartedAt
			}
		}
		if !in.Opening.StartedAt.IsZero() {
			if len(openings) > 0 && !openings[0].StartedAt.IsZero() && !in.Opening.StartedAt.Equal(opening.StartedAt.Time) {
				return out, fmt.Errorf("%w: дата начала учёта изменилась", domain.ErrValidation)
			}
			opening.StartedAt = in.Opening.StartedAt
		}
		if opening.Cash < 0 || (in.Opening.Currency != "" && in.Opening.Currency != "RUB") {
			return out, fmt.Errorf("%w: укажи неотрицательный остаток основного счёта в рублях", domain.ErrValidation)
		}
		out.Opening = &opening
	}
	if len(in.Accounts) > 0 {
		existing, err := accounts.AccountBalances(ctx, &userID)
		if err != nil {
			return out, fmt.Errorf("проверить существующие счета: %w", err)
		}
		names := make(map[string]bool, len(existing.Items)+len(in.Accounts))
		for _, account := range existing.Items {
			names[strings.ToLower(account.Name)] = true
		}
		for _, account := range in.Accounts {
			account.UserID, account.OpeningUntracked = userID, true
			prepared, err := accounts.PrepareAccount(ctx, account)
			if err != nil {
				return out, fmt.Errorf("подготовить счёт: %w", err)
			}
			name := strings.ToLower(prepared.Name)
			if names[name] || strings.ContainsFunc(prepared.Name, unicode.IsControl) {
				return out, fmt.Errorf("%w: название счёта повторяется или содержит недопустимые символы", domain.ErrValidation)
			}
			names[name] = true
			out.Accounts = append(out.Accounts, prepared)
		}
	}
	if len(in.Deposits) == 0 {
		return out, nil
	}
	existing, err := s.repo.ListDeposits(ctx, &userID)
	if err != nil {
		return out, fmt.Errorf("проверить существующие вклады: %w", err)
	}
	main := int64(0)
	for _, deposit := range in.Deposits {
		deposit.UserID, deposit.AccountID, deposit.PreStart, deposit.AllowDuplicate = userID, &main, true, false
		deposit.Bank = strings.Join(strings.Fields(deposit.Bank), " ")
		if deposit.Bank == "" || utf8.RuneCountInString(deposit.Bank) > 80 || strings.ContainsFunc(deposit.Bank, unicode.IsControl) || !deposit.Payout.Valid() {
			return out, fmt.Errorf("%w: укажи банк и периодичность выплаты процентов", domain.ErrValidation)
		}
		prepared, err := s.prepareDeposit(ctx, deposit)
		if err != nil {
			return out, fmt.Errorf("подготовить вклад: %w", err)
		}
		if prepared.OpenedAt.After(s.today()) {
			return out, fmt.Errorf("%w: дата открытия вклада не может быть в будущем", domain.ErrValidation)
		}
		for _, other := range existing {
			if other.ClosedAt == nil && strings.EqualFold(other.Bank, prepared.Bank) && other.Currency == prepared.Currency && other.Principal == prepared.Principal && other.RateBP == prepared.RateBP {
				return out, fmt.Errorf("%w: вклад с таким банком, суммой и ставкой уже есть", domain.ErrDuplicate)
			}
		}
		existing = append(existing, domain.Deposit{Bank: prepared.Bank, Currency: prepared.Currency, Principal: prepared.Principal, RateBP: prepared.RateBP})
		prepared.AccountID = &main
		prepared.OpenedUnknown = false
		out.Deposits = append(out.Deposits, prepared)
	}
	return out, nil
}

func (s *Service) SaveStartingBalances(ctx context.Context, accounts StartingAccounts, userID int64, in domain.StartingBalances) error {
	if !accounts.Transactional() {
		return fmt.Errorf("сохранение стартовых остатков требует транзакции")
	}
	return accounts.Atomic(ctx, func(txCtx context.Context) error {
		prepared, err := s.PrepareStartingBalances(txCtx, accounts, userID, in)
		if err != nil {
			return err
		}
		if prepared.Opening != nil {
			if _, err := s.SetOpening(txCtx, *prepared.Opening); err != nil {
				return fmt.Errorf("сохранить основной счёт: %w", err)
			}
		}
		for _, account := range prepared.Accounts {
			if _, err := accounts.CreateAccount(txCtx, account); err != nil {
				return fmt.Errorf("сохранить счёт: %w", err)
			}
		}
		for _, deposit := range prepared.Deposits {
			if _, err := s.repo.CreateDeposit(txCtx, deposit); err != nil {
				return fmt.Errorf("сохранить вклад: %w", err)
			}
		}
		return nil
	})
}
