package httpapi

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type holdingResponse struct {
	ID           int64            `json:"id"`
	UserID       int64            `json:"user_id"`
	AssetType    domain.AssetType `json:"asset_type"`
	Ticker       string           `json:"ticker"`
	Quantity     domain.Quantity  `json:"quantity"`
	Cost         domain.Money     `json:"cost"`
	CostCurrency domain.Currency  `json:"cost_currency"`
	BoughtAt     string           `json:"bought_at"`
	Comment      string           `json:"comment"`
}

type positionResponse struct {
	UserID         int64             `json:"user_id"`
	AssetType      domain.AssetType  `json:"asset_type"`
	Ticker         string            `json:"ticker"`
	Quantity       domain.Quantity   `json:"quantity"`
	Cost           domain.Money      `json:"cost"`
	CostCurrency   domain.Currency   `json:"cost_currency"`
	CostRUB        *domain.Money     `json:"cost_rub"`
	Price          *domain.Price     `json:"price"`
	Value          *domain.Money     `json:"value"`
	Profit         *domain.Money     `json:"profit"`
	ValueRUB       *domain.Money     `json:"value_rub"`
	PriceUpdatedAt *time.Time        `json:"price_updated_at"`
	Lots           []holdingResponse `json:"lots"`
}

type portfolioResponse struct {
	Positions     []positionResponse `json:"positions"`
	TotalValueRUB domain.Money       `json:"total_value_rub"`
	Warning       string             `json:"warning,omitempty"`
}

func portfolioDTO(portfolio domain.Portfolio) portfolioResponse {
	positions := make([]positionResponse, 0, len(portfolio.Positions))
	for _, p := range portfolio.Positions {
		lots := make([]holdingResponse, 0, len(p.Lots))
		for _, h := range p.Lots {
			lots = append(lots, holdingResponse{ID: h.ID, UserID: h.UserID, AssetType: h.AssetType, Ticker: h.Ticker, Quantity: h.Quantity, Cost: h.Cost, CostCurrency: h.CostCurrency, BoughtAt: h.BoughtAt.Format("2006-01-02"), Comment: h.Comment})
		}
		positions = append(positions, positionResponse{UserID: p.UserID, AssetType: p.AssetType, Ticker: p.Ticker, Quantity: p.Quantity, Cost: p.Cost, CostCurrency: p.CostCurrency, CostRUB: p.CostRUB, Price: p.Price, Value: p.Value, Profit: p.Profit, ValueRUB: p.ValueRUB, PriceUpdatedAt: p.PriceUpdatedAt, Lots: lots})
	}
	return portfolioResponse{Positions: positions, TotalValueRUB: portfolio.TotalValueRUB, Warning: portfolio.Warning}
}

type depositResponse struct {
	ID               int64         `json:"id"`
	UserID           int64         `json:"user_id"`
	Bank             string        `json:"bank"`
	Principal        domain.Money  `json:"principal"`
	Currency         string        `json:"currency"`
	ValueRUB         *domain.Money `json:"value_rub"`
	RateBP           int           `json:"rate_bp"`
	OpenedAt         string        `json:"opened_at"`
	TermMonths       *int          `json:"term_months"`
	Payout           domain.Payout `json:"payout"`
	Capitalization   bool          `json:"capitalization"`
	Comment          string        `json:"comment"`
	Balance          domain.Money  `json:"balance"`
	PaidInterest     domain.Money  `json:"paid_interest"`
	AccruedInterest  domain.Money  `json:"accrued_interest"`
	NextPayoutAt     *string       `json:"next_payout_at"`
	MaturityAt       *string       `json:"maturity_at"`
	ExpectedInterest *domain.Money `json:"expected_interest"`
	Matured          bool          `json:"matured"`
}

func optionalDate(t *time.Time) *string {
	if t == nil {
		return nil
	}
	value := t.Format("2006-01-02")
	return &value
}

func depositDTO(d domain.DepositView) depositResponse {
	return depositResponse{
		ID: d.ID, UserID: d.UserID, Bank: d.Bank, Principal: d.Principal, Currency: d.Currency, ValueRUB: d.ValueRUB, RateBP: d.RateBP,
		OpenedAt: d.OpenedAt.Format("2006-01-02"), TermMonths: d.TermMonths, Payout: d.Payout,
		Capitalization: d.Capitalization, Comment: d.Comment, Balance: d.State.Balance,
		PaidInterest: d.State.PaidInterest, AccruedInterest: d.State.AccruedInterest,
		NextPayoutAt: optionalDate(d.State.NextPayoutAt), MaturityAt: optionalDate(d.State.MaturityAt),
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
	writeJSON(w, http.StatusOK, portfolioDTO(result))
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
	items := make([]depositResponse, 0, len(result))
	for _, deposit := range result {
		items = append(items, depositDTO(deposit))
	}
	writeJSON(w, http.StatusOK, itemsResponse[[]depositResponse]{Items: items})
}

func (a *API) deleteDeposit(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		a.error(w, err)
		return
	}
	if _, err = a.investments.DeleteDeposit(r.Context(), id, a.scope(r)); err != nil {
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
	result, err := a.investments.NetWorth(r.Context(), input.UserID, summary)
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

type openingResponse struct {
	UserID    int64        `json:"user_id"`
	Cash      domain.Money `json:"cash"`
	StartedAt string       `json:"started_at"`
}

func openingDTO(o domain.Opening) openingResponse {
	return openingResponse{UserID: o.UserID, Cash: o.Cash, StartedAt: o.StartedAt.Format("2006-01-02")}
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
	items := make([]openingResponse, 0, len(result))
	for _, opening := range result {
		items = append(items, openingDTO(opening))
	}
	writeJSON(w, http.StatusOK, itemsResponse[[]openingResponse]{Items: items})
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
	result, err := a.investments.SetOpening(r.Context(), domain.Opening{UserID: id, Cash: cash, StartedAt: started})
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, openingDTO(result))
}
