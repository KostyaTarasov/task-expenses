package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/adapters/llm"
	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

var (
	ErrStartingBalances    = errors.New("не удалось распознать стартовые остатки")
	startingBalancesPrompt = newPrompt("starting_balances.tmpl")
)

func (a *Agent) CanSetStartingBalances() bool {
	return a != nil && a.client != nil && a.investments != nil && a.expenses != nil && a.expenses.Transactional()
}

func (a *Agent) ReadStartingBalances(ctx context.Context, userID int64, text string) (domain.StartingBalances, error) {
	answer, err := a.client.Chat(ctx, []llm.Message{{Role: "system", Content: startingBalancesPrompt.For(a.userLanguage(ctx, userID))}, {Role: "user", Content: text}}, nil)
	if err != nil {
		return domain.StartingBalances{}, fmt.Errorf("распознать стартовые остатки: %w", err)
	}
	if len(answer.ToolCalls) != 0 || len(answer.Content) > 16<<10 {
		return domain.StartingBalances{}, ErrStartingBalances
	}
	input := strings.TrimSpace(thinking.ReplaceAllString(answer.Content, ""))
	if value, ok := strings.CutPrefix(input, "```json\n"); ok {
		input = strings.TrimSpace(strings.TrimSuffix(value, "```"))
	}
	if err := uniqueJSONKeys(input); err != nil {
		return domain.StartingBalances{}, ErrStartingBalances
	}
	var raw struct {
		MainBalance json.RawMessage `json:"main_balance"`
		Accounts    []struct {
			Name     string          `json:"name"`
			Amount   json.RawMessage `json:"amount"`
			Currency string          `json:"currency"`
			Date     *string         `json:"date"`
		} `json:"accounts"`
		Deposits []struct {
			Bank           string          `json:"bank"`
			Amount         json.RawMessage `json:"amount"`
			Currency       string          `json:"currency"`
			Rate           json.RawMessage `json:"rate"`
			Payout         domain.Payout   `json:"payout"`
			Capitalization bool            `json:"capitalization"`
			OpenedAt       *string         `json:"opened_at"`
			MaturityAt     *string         `json:"maturity_at"`
			TermMonths     *int            `json:"term_months"`
			TermDays       *int            `json:"term_days"`
		} `json:"deposits"`
	}
	decoder := json.NewDecoder(strings.NewReader(input))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&raw); err != nil {
		return domain.StartingBalances{}, ErrStartingBalances
	}
	if len(raw.Accounts)+len(raw.Deposits) == 0 && !present(raw.MainBalance) {
		return domain.StartingBalances{}, ErrStartingBalances
	}
	var in domain.StartingBalances
	if present(raw.MainBalance) {
		if strings.TrimSpace(strings.Trim(string(raw.MainBalance), `"`)) == "" {
			return in, ErrStartingBalances
		}
		amount, err := domain.ParseMoneyOrZeroJSON(raw.MainBalance)
		if err != nil {
			return in, fmt.Errorf("основной счёт: %w", err)
		}
		in.Opening = &domain.Opening{Cash: amount}
	}
	for _, account := range raw.Accounts {
		if !present(account.Amount) || strings.TrimSpace(strings.Trim(string(account.Amount), `"`)) == "" {
			return in, ErrStartingBalances
		}
		amount, err := domain.ParseMoneyOrZeroJSON(account.Amount)
		if err != nil {
			return in, fmt.Errorf("остаток счёта: %w", err)
		}
		date, err := parseToolDate(account.Date, a.expenses)
		if err != nil {
			return in, fmt.Errorf("дата остатка счёта: %w", err)
		}
		in.Accounts = append(in.Accounts, domain.CreateAccount{Name: account.Name, Currency: account.Currency, OpeningBalance: amount, OpenedAt: date})
	}
	for _, deposit := range raw.Deposits {
		amount, err := domain.ParseMoneyJSON(deposit.Amount)
		if err != nil {
			return in, fmt.Errorf("сумма вклада: %w", err)
		}
		rate, err := domain.ParseRateJSON(deposit.Rate)
		if err != nil {
			return in, fmt.Errorf("ставка вклада: %w", err)
		}
		openedAt, err := parseToolDate(deposit.OpenedAt, a.expenses)
		if err != nil {
			return in, fmt.Errorf("дата открытия вклада: %w", err)
		}
		var maturityAt *time.Time
		if deposit.MaturityAt != nil {
			date, err := a.expenses.ParseDate(*deposit.MaturityAt)
			if err != nil {
				return in, fmt.Errorf("дата окончания вклада: %w", err)
			}
			maturityAt = &date
		}
		in.Deposits = append(in.Deposits, domain.CreateDeposit{Bank: deposit.Bank, Currency: deposit.Currency, Principal: amount, RateBP: rate, Payout: deposit.Payout, Capitalization: deposit.Capitalization, OpenedAt: openedAt, OpenedUnknown: openedAt.IsZero(), MaturityAt: maturityAt, TermMonths: deposit.TermMonths, TermDays: deposit.TermDays})
	}
	return a.investments.PrepareStartingBalances(ctx, a.expenses, userID, in)
}

func (a *Agent) SaveStartingBalances(ctx context.Context, userID int64, in domain.StartingBalances) error {
	return a.investments.SaveStartingBalances(ctx, a.expenses, userID, in)
}
