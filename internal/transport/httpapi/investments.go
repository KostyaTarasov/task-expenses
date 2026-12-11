package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type DepositResponse struct {
	ID               int64                 `json:"id"`
	UserID           int64                 `json:"user_id"`
	Bank             string                `json:"bank"`
	Principal        domain.Money          `json:"principal"`
	Currency         string                `json:"currency"`
	ValueRUB         *domain.Money         `json:"value_rub"`
	RateBP           int                   `json:"rate_bp"`
	OpenedAt         domain.Date           `json:"opened_at"`
	TermMonths       *int                  `json:"term_months"`
	TermDays         *int                  `json:"term_days"`
	Payout           domain.Payout         `json:"payout"`
	Capitalization   bool                  `json:"capitalization"`
	ClosedAt         *domain.Date          `json:"closed_at"`
	Comment          string                `json:"comment"`
	AccountID        *int64                `json:"account_id"`
	Balance          domain.Money          `json:"balance"`
	PaidInterest     domain.Money          `json:"paid_interest"`
	AccruedInterest  domain.Money          `json:"accrued_interest"`
	NextPayoutAt     *domain.Date          `json:"next_payout_at"`
	MaturityAt       *domain.Date          `json:"maturity_at"`
	ExpectedInterest *domain.Money         `json:"expected_interest"`
	Payoff           *domain.Money         `json:"payoff"`
	Matured          bool                  `json:"matured"`
	Deposited        domain.Money          `json:"deposited"`
	CurrentRateBP    int                   `json:"current_rate_bp"`
	Events           []domain.DepositEvent `json:"events"`
}

func depositDTO(d domain.DepositView) DepositResponse {
	response := DepositResponse{
		ID: d.ID, UserID: d.UserID, Bank: d.Bank, Principal: d.Principal, Currency: d.Currency, ValueRUB: d.ValueRUB, RateBP: d.RateBP,
		OpenedAt: d.OpenedAt, TermMonths: d.TermMonths, TermDays: d.TermDays, Payout: d.Payout,
		Capitalization: d.Capitalization, ClosedAt: d.ClosedAt, Comment: d.Comment, AccountID: d.AccountID, Balance: d.State.Balance,
		PaidInterest: d.State.PaidInterest, AccruedInterest: d.State.AccruedInterest,
		NextPayoutAt: d.State.NextPayoutAt, MaturityAt: d.State.MaturityAt,
		ExpectedInterest: d.State.ExpectedInterest, Matured: d.State.Matured,
		Deposited: d.State.Deposited, CurrentRateBP: d.CurrentRateBP(), Events: d.Events,
	}
	if response.Events == nil {
		response.Events = []domain.DepositEvent{}
	}
	if maturity := d.MaturityAt(); maturity != nil && d.ClosedAt == nil {
		payoff := d.Payoff(*maturity)
		response.Payoff = &payoff
	}
	return response
}

func (a *API) portfolio(w http.ResponseWriter, r *http.Request) {
	input, err := a.parseListParameters(r)
	if err != nil {
		a.error(w, err)
		return
	}
	read := a.investments.Portfolio
	if r.URL.Query().Get("cached") == "1" {
		read = a.investments.CachedPortfolio
	}
	result, err := read(r.Context(), input.UserID)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *API) budgetHistory(w http.ResponseWriter, r *http.Request) {
	input, err := a.parseListParameters(r)
	if err != nil {
		a.error(w, err)
		return
	}
	result, err := a.service.DailyHistoryInCurrency(r.Context(), input.UserID, input.DisplayCurrency)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *API) portfolioHistory(w http.ResponseWriter, r *http.Request) {
	input, err := a.parseListParameters(r)
	if err != nil {
		a.error(w, err)
		return
	}
	query := r.URL.Query()
	filter := domain.Asset{Type: domain.AssetType(query.Get("type")), Ticker: strings.ToUpper(strings.TrimSpace(query.Get("ticker")))}
	currency := domain.Currency(query.Get("currency"))
	if currency == "" {
		currency = domain.RUB
	}
	result, err := a.investments.PortfolioHistory(r.Context(), input.UserID, filter, currency)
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

type holdingInput struct {
	UserID       int64            `json:"user_id"`
	AssetType    domain.AssetType `json:"asset_type"`
	Ticker       string           `json:"ticker"`
	Quantity     json.RawMessage  `json:"quantity"`
	Cost         json.RawMessage  `json:"cost"`
	CostCurrency domain.Currency  `json:"cost_currency"`
	BoughtAt     *string          `json:"bought_at"`
	AccountID    *int64           `json:"account_id"`
	Fee          string           `json:"fee_percent"`
}

func (a *API) createHolding(w http.ResponseWriter, r *http.Request) {
	var input holdingInput
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	in := domain.CreateHolding{UserID: input.UserID, AssetType: input.AssetType, Ticker: input.Ticker, CostCurrency: input.CostCurrency, AccountID: input.AccountID}
	if self := a.scope(r); self != nil {
		in.UserID = *self
	}
	var err error
	if raw := strings.TrimSpace(string(input.Quantity)); raw != "" && raw != "null" {
		if in.Quantity, err = domain.ParseQuantityJSON(input.Quantity); err != nil {
			a.error(w, err)
			return
		}
	}
	if in.Cost, err = optionalMoney(input.Cost); err != nil {
		a.error(w, err)
		return
	}
	if in.FeeRate, err = domain.ParseFeePercent(input.Fee); err != nil {
		a.error(w, err)
		return
	}
	date, err := a.optionalDate(input.BoughtAt)
	if err != nil {
		a.error(w, err)
		return
	}
	if date != nil {
		in.BoughtAt = *date
	}
	holding, err := a.investments.CreateHolding(r.Context(), in)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, holding)
}

type depositInput struct {
	UserID         int64           `json:"user_id"`
	Bank           string          `json:"bank"`
	Principal      json.RawMessage `json:"principal"`
	Currency       string          `json:"currency"`
	Rate           json.RawMessage `json:"rate"`
	OpenedAt       *string         `json:"opened_at"`
	TermMonths     *int            `json:"term_months"`
	TermDays       *int            `json:"term_days"`
	Payout         domain.Payout   `json:"payout"`
	Capitalization bool            `json:"capitalization"`
	AccountID      *int64          `json:"account_id"`
}

func (a *API) createDeposit(w http.ResponseWriter, r *http.Request) {
	var input depositInput
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	in := domain.CreateDeposit{UserID: input.UserID, Bank: strings.TrimSpace(input.Bank), Currency: input.Currency, TermMonths: input.TermMonths, TermDays: input.TermDays, Payout: input.Payout, Capitalization: input.Capitalization, AccountID: input.AccountID}
	if self := a.scope(r); self != nil {
		in.UserID = *self
	}
	var err error
	if in.Principal, err = domain.ParseMoneyJSON(input.Principal); err != nil {
		a.error(w, err)
		return
	}
	if in.RateBP, err = domain.ParseRateJSON(input.Rate); err != nil {
		a.error(w, err)
		return
	}
	date, err := a.optionalDate(input.OpenedAt)
	if err != nil {
		a.error(w, err)
		return
	}
	if date != nil {
		in.OpenedAt = *date
	}
	deposit, err := a.investments.CreateDeposit(r.Context(), in)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, depositDTO(deposit))
}

type holdingSaleInput struct {
	UserID    int64            `json:"user_id"`
	AssetType domain.AssetType `json:"asset_type"`
	Ticker    string           `json:"ticker"`
	Currency  domain.Currency  `json:"currency"`
	Quantity  json.RawMessage  `json:"quantity"`
	Proceeds  json.RawMessage  `json:"proceeds"`
	SoldAt    *string          `json:"sold_at"`
	AccountID *int64           `json:"account_id"`
	Comment   string           `json:"comment"`
	Fee       string           `json:"fee_percent"`
}

func (a *API) sellHolding(w http.ResponseWriter, r *http.Request) {
	var input holdingSaleInput
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	in := domain.CreateHoldingSale{UserID: input.UserID, AssetType: input.AssetType, Ticker: input.Ticker, Currency: input.Currency, AccountID: input.AccountID, Comment: input.Comment}
	if self := a.scope(r); self != nil {
		in.UserID = *self
	}
	var err error
	if raw := strings.TrimSpace(string(input.Quantity)); raw != "" && raw != "null" {
		if in.Quantity, err = domain.ParseQuantityJSON(input.Quantity); err != nil {
			a.error(w, err)
			return
		}
	}
	if in.Proceeds, err = optionalMoney(input.Proceeds); err != nil {
		a.error(w, err)
		return
	}
	if in.FeeRate, err = domain.ParseFeePercent(input.Fee); err != nil {
		a.error(w, err)
		return
	}
	date, err := a.optionalDate(input.SoldAt)
	if err != nil {
		a.error(w, err)
		return
	}
	if date != nil {
		in.SoldAt = *date
	}
	sale, err := a.investments.SellHolding(r.Context(), in)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, sale)
}

func (a *API) deleteHoldingSale(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		a.error(w, err)
		return
	}
	if _, err = a.investments.DeleteHoldingSale(r.Context(), id, a.scope(r)); err != nil {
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

type prolongDepositInput struct {
	Rate           json.RawMessage `json:"rate"`
	TermMonths     *int            `json:"term_months"`
	TermDays       *int            `json:"term_days"`
	Payout         *domain.Payout  `json:"payout"`
	Capitalization *bool           `json:"capitalization"`
}

func (a *API) prolongDeposit(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		a.error(w, err)
		return
	}
	var input prolongDepositInput
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	in := domain.ProlongDeposit{TermMonths: input.TermMonths, TermDays: input.TermDays, Payout: input.Payout, Capitalization: input.Capitalization}
	if in.RateBP, err = domain.ParseRateJSON(input.Rate); err != nil {
		a.error(w, err)
		return
	}
	deposit, err := a.investments.ProlongDeposit(r.Context(), id, a.scope(r), in)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, depositDTO(deposit))
}

type depositOperationInput struct {
	UserID     int64                   `json:"user_id"`
	RequestKey string                  `json:"request_key"`
	Kind       domain.DepositEventKind `json:"kind"`
	Amount     json.RawMessage         `json:"amount"`
	Rate       json.RawMessage         `json:"rate"`
	HappenedAt *string                 `json:"happened_at"`
}

func (a *API) addDepositOperation(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		a.error(w, err)
		return
	}
	var input depositOperationInput
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	if input.Kind == domain.DepositCorrection {
		a.error(w, fmt.Errorf("%w: чтобы поправить остаток вклада, укажи его в POST /api/deposits/{id}/balance", domain.ErrValidation))
		return
	}
	in := domain.CreateDepositEvent{UserID: input.UserID, DepositID: id, RequestKey: input.RequestKey, Kind: input.Kind}
	if self := a.scope(r); self != nil {
		in.UserID = *self
	}
	if in.Amount, err = optionalMoney(input.Amount); err != nil {
		a.error(w, err)
		return
	}
	if raw := strings.TrimSpace(string(input.Rate)); raw != "" && raw != "null" {
		if in.RateBP, err = domain.ParseRateJSON(input.Rate); err != nil {
			a.error(w, err)
			return
		}
	}
	date, err := a.optionalDate(input.HappenedAt)
	if err != nil {
		a.error(w, err)
		return
	}
	if date != nil {
		in.HappenedAt = *date
	}
	deposit, err := a.investments.AddDepositEvent(r.Context(), in)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, depositDTO(deposit))
}

func (a *API) deleteDepositOperation(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		a.error(w, err)
		return
	}
	if _, err = a.investments.DeleteDepositEvent(r.Context(), id, a.scope(r)); err != nil {
		a.error(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// depositBalanceInput: balance — сколько на вкладе по данным банка, без начисленных и ещё не выплаченных процентов.
type depositBalanceInput struct {
	UserID  int64           `json:"user_id"`
	Balance json.RawMessage `json:"balance"`
}

func (a *API) reconcileDeposit(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		a.error(w, err)
		return
	}
	var input depositBalanceInput
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	if self := a.scope(r); self != nil {
		input.UserID = *self
	}
	actual, err := domain.ParseMoneyOrZeroJSON(input.Balance)
	if err != nil {
		a.error(w, err)
		return
	}
	result, err := a.investments.ReconcileDeposit(r.Context(), input.UserID, id, actual)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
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
	read := a.investments.NetWorth
	if r.URL.Query().Get("cached") == "1" {
		read = a.investments.CachedNetWorth
	}
	result, err := read(r.Context(), input.UserID, summary, accounts.Items)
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
