package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

// listAccounts отдаёт счета вместе с основным; для всей семьи — по каждому члену семьи.
func (a *API) listAccounts(w http.ResponseWriter, r *http.Request) {
	input, err := a.parseListParameters(r)
	if err != nil {
		a.error(w, err)
		return
	}
	ids := []int64{}
	if input.UserID != nil {
		ids = append(ids, *input.UserID)
	} else {
		users, err := a.service.Users(r.Context())
		if err != nil {
			a.error(w, err)
			return
		}
		for _, user := range users {
			ids = append(ids, user.TelegramID)
		}
	}
	result := domain.AccountList{Items: []domain.AccountBalance{}}
	for _, id := range ids {
		summary, err := a.service.Summary(r.Context(), domain.SummaryFilter{UserID: &id})
		if err != nil {
			a.error(w, err)
			return
		}
		extras, err := a.service.AccountBalances(r.Context(), &id)
		if err != nil {
			a.error(w, err)
			return
		}
		list, err := a.investments.Accounts(r.Context(), id, summary, extras)
		if err != nil {
			a.error(w, err)
			return
		}
		result.Items = append(result.Items, list.Items...)
		result.TotalRUB += list.TotalRUB
		if list.Warning != "" {
			result.Warning = list.Warning
		}
	}
	writeJSON(w, http.StatusOK, result)
}

type accountInput struct {
	UserID           int64           `json:"user_id"`
	Name             *string         `json:"name"`
	Currency         string          `json:"currency"`
	OpeningBalance   json.RawMessage `json:"opening_balance"`
	OpeningUntracked *bool           `json:"opening_untracked"`
	OpenedAt         *string         `json:"opened_at"`
	Archived         *bool           `json:"archived"`
}

// optionalMoney: отсутствующее поле и null — ноль.
func optionalMoney(raw json.RawMessage) (domain.Money, error) {
	if raw == nil || strings.TrimSpace(string(raw)) == "null" {
		return 0, nil
	}
	return domain.ParseMoneyOrZeroJSON(raw)
}

func (a *API) optionalDate(value *string) (*time.Time, error) {
	if value == nil {
		return nil, nil
	}
	date, err := a.service.ParseDate(*value)
	if err != nil {
		return nil, err
	}
	return &date, nil
}

func (a *API) createAccount(w http.ResponseWriter, r *http.Request) {
	var input accountInput
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	in := domain.CreateAccount{UserID: input.UserID, Currency: input.Currency}
	if input.Name != nil {
		in.Name = *input.Name
	}
	balance, err := optionalMoney(input.OpeningBalance)
	if err != nil {
		a.error(w, err)
		return
	}
	in.OpeningBalance = balance
	if input.OpeningUntracked != nil {
		in.OpeningUntracked = *input.OpeningUntracked
	}
	opened, err := a.optionalDate(input.OpenedAt)
	if err != nil {
		a.error(w, err)
		return
	}
	if opened != nil {
		in.OpenedAt = *opened
	}
	if self := a.scope(r); self != nil {
		in.UserID = *self
	}
	account, err := a.service.CreateAccount(r.Context(), in)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, account)
}

func (a *API) updateAccount(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		a.error(w, err)
		return
	}
	var input accountInput
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	if input.Currency != "" {
		a.error(w, fmt.Errorf("%w: валюту счёта изменить нельзя — заведите новый счёт", domain.ErrValidation))
		return
	}
	update := domain.UpdateAccount{Name: input.Name, OpeningUntracked: input.OpeningUntracked, Archived: input.Archived}
	if input.OpeningBalance != nil && strings.TrimSpace(string(input.OpeningBalance)) != "null" {
		balance, err := domain.ParseMoneyOrZeroJSON(input.OpeningBalance)
		if err != nil {
			a.error(w, err)
			return
		}
		update.OpeningBalance = &balance
	}
	if update.OpenedAt, err = a.optionalDate(input.OpenedAt); err != nil {
		a.error(w, err)
		return
	}
	account, err := a.service.UpdateAccount(r.Context(), id, a.scope(r), update)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, account)
}

func (a *API) deleteAccount(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		a.error(w, err)
		return
	}
	if _, err = a.service.DeleteAccount(r.Context(), id, a.scope(r)); err != nil {
		a.error(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) listTransfers(w http.ResponseWriter, r *http.Request) {
	input, err := a.parseListParameters(r)
	if err != nil {
		a.error(w, err)
		return
	}
	result, err := a.service.ListTransfers(r.Context(), domain.TransferFilter{UserID: input.UserID, Limit: input.Limit, Offset: input.Offset})
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// transferInput: from_account_id и to_account_id 0 или null — основной счёт; received или rate нужны,
// только если валюты счетов разные.
type transferInput struct {
	IdempotencyKey string          `json:"idempotency_key"`
	UserID         int64           `json:"user_id"`
	FromAccountID  *int64          `json:"from_account_id"`
	ToAccountID    *int64          `json:"to_account_id"`
	Amount         json.RawMessage `json:"amount"`
	Fee            json.RawMessage `json:"fee"`
	Received       json.RawMessage `json:"received"`
	Rate           json.RawMessage `json:"rate"`
	MadeAt         *string         `json:"made_at"`
	Comment        string          `json:"comment"`
}

func (a *API) createTransfer(w http.ResponseWriter, r *http.Request) {
	var input transferInput
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	in, err := a.transfer(input)
	if err != nil {
		a.error(w, err)
		return
	}
	if self := a.scope(r); self != nil {
		in.UserID = *self
	}
	result, err := a.service.CreateTransfer(r.Context(), in)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (a *API) transfer(input transferInput) (domain.CreateTransfer, error) {
	in := domain.CreateTransfer{IdempotencyKey: input.IdempotencyKey, UserID: input.UserID, Comment: input.Comment}
	if input.FromAccountID != nil {
		in.FromAccountID = *input.FromAccountID
	}
	if input.ToAccountID != nil {
		in.ToAccountID = *input.ToAccountID
	}
	var err error
	if in.Amount, err = domain.ParseMoneyJSON(input.Amount); err != nil {
		return in, err
	}
	if in.Fee, err = optionalMoney(input.Fee); err != nil {
		return in, err
	}
	if in.Received, err = optionalMoney(input.Received); err != nil {
		return in, err
	}
	if raw := strings.Trim(strings.TrimSpace(string(input.Rate)), "\""); raw != "" && raw != "null" {
		rate, err := domain.ParseDecimal(raw)
		if err != nil {
			return in, fmt.Errorf("%w: некорректный курс обмена", domain.ErrValidation)
		}
		in.Rate = domain.Price(rate)
	}
	date, err := a.optionalDate(input.MadeAt)
	if err != nil {
		return in, err
	}
	if date != nil {
		in.MadeAt = *date
	}
	return in, nil
}

func (a *API) deleteTransfer(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		a.error(w, err)
		return
	}
	if _, err = a.service.DeleteTransfer(r.Context(), id, a.scope(r)); err != nil {
		a.error(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// accountMove переносит покупку, вклад или долг на другой счёт: account_id 0 — основной. У долга счёт
// свой у каждой стороны, поэтому для него указывается и user_id стороны.
type accountMove struct {
	UserID    int64  `json:"user_id"`
	AccountID *int64 `json:"account_id"`
}

func (a *API) decodeMove(w http.ResponseWriter, r *http.Request) (int64, accountMove, error) {
	id, err := pathID(r)
	if err != nil {
		return 0, accountMove{}, err
	}
	var input accountMove
	if err := decode(w, r, &input); err != nil {
		return 0, accountMove{}, err
	}
	if input.AccountID == nil || *input.AccountID < 0 {
		return 0, accountMove{}, fmt.Errorf("%w: укажите account_id, 0 — основной счёт", domain.ErrValidation)
	}
	if self := a.scope(r); self != nil {
		input.UserID = *self
	}
	return id, input, nil
}

func (a *API) moveHolding(w http.ResponseWriter, r *http.Request) {
	id, input, err := a.decodeMove(w, r)
	if err != nil {
		a.error(w, err)
		return
	}
	holding, err := a.investments.UpdateHolding(r.Context(), id, a.scope(r), domain.UpdateHolding{AccountID: input.AccountID})
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, holding)
}

func (a *API) moveDeposit(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		a.error(w, err)
		return
	}
	var input struct {
		AccountID  *int64         `json:"account_id"`
		Bank       *string        `json:"bank"`
		Payout     *domain.Payout `json:"payout"`
		MaturityAt *string        `json:"maturity_at"`
	}
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	if input.AccountID != nil && *input.AccountID < 0 {
		a.error(w, fmt.Errorf("%w: некорректный account_id", domain.ErrValidation))
		return
	}
	if input.AccountID == nil && input.Bank == nil && input.Payout == nil && input.MaturityAt == nil {
		a.error(w, fmt.Errorf("%w: укажите параметры для изменения вклада", domain.ErrValidation))
		return
	}
	maturityAt, err := a.optionalDate(input.MaturityAt)
	if err != nil {
		a.error(w, err)
		return
	}
	if _, err := a.investments.UpdateDeposit(r.Context(), id, a.scope(r), domain.UpdateDeposit{
		AccountID:  input.AccountID,
		Bank:       input.Bank,
		Payout:     input.Payout,
		MaturityAt: maturityAt,
	}); err != nil {
		a.error(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) moveDebt(w http.ResponseWriter, r *http.Request) {
	id, input, err := a.decodeMove(w, r)
	if err != nil {
		a.error(w, err)
		return
	}
	if input.UserID <= 0 {
		a.error(w, fmt.Errorf("%w: укажите user_id стороны долга", domain.ErrValidation))
		return
	}
	debt, err := a.debts.Update(r.Context(), id, input.UserID, domain.UpdateDebt{AccountID: input.AccountID})
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, DebtResponse{UserID: input.UserID, Debt: debt})
}

type reconcileInput struct {
	UserID     int64           `json:"user_id"`
	AccountID  int64           `json:"account_id"`
	Balance    json.RawMessage `json:"balance"`
	FixOpening bool            `json:"fix_opening"`
}

func (a *API) reconcileAccount(w http.ResponseWriter, r *http.Request) {
	var input reconcileInput
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	if self := a.scope(r); self != nil {
		input.UserID = *self
	}
	if input.UserID <= 0 {
		a.error(w, fmt.Errorf("%w: укажите user_id", domain.ErrValidation))
		return
	}
	actual, err := domain.ParseSignedMoneyJSON(input.Balance)
	if err != nil {
		a.error(w, err)
		return
	}
	result, err := a.service.ReconcileCurrent(r.Context(), input.UserID, input.AccountID, actual, input.FixOpening,
		func(txCtx context.Context) (domain.AccountBalance, error) {
			summary, err := a.service.Summary(txCtx, domain.SummaryFilter{UserID: &input.UserID})
			if err != nil {
				return domain.AccountBalance{}, err
			}
			extras, err := a.service.AccountBalances(txCtx, &input.UserID)
			if err != nil {
				return domain.AccountBalance{}, err
			}
			return a.investments.Account(txCtx, input.UserID, input.AccountID, summary, extras)
		},
		func(txCtx context.Context, in domain.ReconcileAccount) (domain.Reconciliation, error) {
			return a.investments.Reconcile(txCtx, in, a.service.Reconcile)
		})
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *API) moveHoldings(w http.ResponseWriter, r *http.Request) {
	var input struct {
		IDs       []int64 `json:"ids"`
		AccountID *int64  `json:"account_id"`
	}
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	if input.AccountID == nil {
		a.error(w, fmt.Errorf("%w: укажите счёт", domain.ErrValidation))
		return
	}
	if err := a.investments.MoveHoldings(r.Context(), input.IDs, a.scope(r), *input.AccountID); err != nil {
		a.error(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
