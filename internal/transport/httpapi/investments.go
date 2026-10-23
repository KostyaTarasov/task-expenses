package httpapi

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type DepositResponse struct {
	ID               int64         `json:"id"`
	UserID           int64         `json:"user_id"`
	Bank             string        `json:"bank"`
	Principal        domain.Money  `json:"principal"`
	Currency         string        `json:"currency"`
	ValueRUB         *domain.Money `json:"value_rub"`
	RateBP           int           `json:"rate_bp"`
	OpenedAt         domain.Date   `json:"opened_at"`
	TermMonths       *int          `json:"term_months"`
	Payout           domain.Payout `json:"payout"`
	Capitalization   bool          `json:"capitalization"`
	ClosedAt         *domain.Date  `json:"closed_at"`
	Comment          string        `json:"comment"`
	AccountID        *int64        `json:"account_id"`
	Balance          domain.Money  `json:"balance"`
	PaidInterest     domain.Money  `json:"paid_interest"`
	AccruedInterest  domain.Money  `json:"accrued_interest"`
	NextPayoutAt     *domain.Date  `json:"next_payout_at"`
	MaturityAt       *domain.Date  `json:"maturity_at"`
	ExpectedInterest *domain.Money `json:"expected_interest"`
	Matured          bool          `json:"matured"`
}

func depositDTO(d domain.DepositView) DepositResponse {
	return DepositResponse{
		ID: d.ID, UserID: d.UserID, Bank: d.Bank, Principal: d.Principal, Currency: d.Currency, ValueRUB: d.ValueRUB, RateBP: d.RateBP,
		OpenedAt: d.OpenedAt, TermMonths: d.TermMonths, Payout: d.Payout,
		Capitalization: d.Capitalization, ClosedAt: d.ClosedAt, Comment: d.Comment, AccountID: d.AccountID, Balance: d.State.Balance,
		PaidInterest: d.State.PaidInterest, AccruedInterest: d.State.AccruedInterest,
		NextPayoutAt: d.State.NextPayoutAt, MaturityAt: d.State.MaturityAt,
		ExpectedInterest: d.State.ExpectedInterest, Matured: d.State.Matured,
	}
}

func (a *API) portfolio(w http.ResponseWriter, r *http.Request) {
	input, err := a.parseListParameters(r)
	if err != nil {
		a.error(w, err)
		return
	}
	result, err := a.investments.Portfolio(r.Context(), input.UserID)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *API) deleteHolding(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		a.error(w, err)
		return
	}
	if _, err = a.investments.DeleteHolding(r.Context(), id, a.scope(r)); err != nil {
		a.error(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) deposits(w http.ResponseWriter, r *http.Request) {
	input, err := a.parseListParameters(r)
	if err != nil {
		a.error(w, err)
		return
	}
	result, err := a.investments.ListDeposits(r.Context(), input.UserID)
	if err != nil {
		a.error(w, err)
		return
	}
	items := make([]DepositResponse, 0, len(result))
	for _, deposit := range result {
		items = append(items, depositDTO(deposit))
	}
	writeJSON(w, http.StatusOK, itemsResponse[[]DepositResponse]{Items: items})
}

func (a *API) closeDeposit(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		a.error(w, err)
		return
	}
	if _, err = a.investments.CloseDeposit(r.Context(), id, a.scope(r)); err != nil {
		a.error(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) netWorth(w http.ResponseWriter, r *http.Request) {
	input, err := a.parseListParameters(r)
	if err != nil {
		a.error(w, err)
		return
	}
	summary, err := a.service.Summary(r.Context(), domain.SummaryFilter{UserID: input.UserID})
	if err != nil {
		a.error(w, err)
		return
	}
	accounts, err := a.service.AccountBalances(r.Context(), input.UserID)
	if err != nil {
		a.error(w, err)
		return
	}
	result, err := a.investments.NetWorth(r.Context(), input.UserID, summary, accounts.Items)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *API) budget(w http.ResponseWriter, r *http.Request) {
	input, err := a.parseListParameters(r)
	if err != nil {
		a.error(w, err)
		return
	}
	summary, err := a.service.Summary(r.Context(), domain.SummaryFilter{UserID: input.UserID, From: input.From, To: input.To})
	if err != nil {
		a.error(w, err)
		return
	}
	result, err := a.investments.Budget(r.Context(), input.UserID, input.From, input.To, summary)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *API) openings(w http.ResponseWriter, r *http.Request) {
	input, err := a.parseListParameters(r)
	if err != nil {
		a.error(w, err)
		return
	}
	result, err := a.investments.Openings(r.Context(), input.UserID)
	if err != nil {
		a.error(w, err)
		return
	}
	if result == nil {
		result = []domain.Opening{}
	}
	writeJSON(w, http.StatusOK, itemsResponse[[]domain.Opening]{Items: result})
}

func (a *API) setOpening(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		a.error(w, err)
		return
	}
	var input struct {
		Cash      json.RawMessage `json:"cash"`
		StartedAt *string         `json:"started_at"`
	}
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	cash, err := domain.ParseMoneyOrZeroJSON(input.Cash)
	if err != nil {
		a.error(w, err)
		return
	}
	var started time.Time
	if input.StartedAt != nil {
		if started, err = a.service.ParseDate(*input.StartedAt); err != nil {
			a.error(w, err)
			return
		}
	}
	if self := a.scope(r); self != nil && *self != id {
		a.error(w, domain.ErrForbidden)
		return
	}
	result, err := a.investments.SetOpening(r.Context(), domain.Opening{UserID: id, Cash: cash, StartedAt: domain.Date{Time: started}})
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
