package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type investmentPhotoAccount struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Currency string `json:"currency"`
}

func (a *API) investmentPhotoDraft(w http.ResponseWriter, r *http.Request) {
	owner, ok := a.receiptOwner(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	draft, candidates, err := a.investments.InvestmentPhotoReview(ctx, r.PathValue("id"), owner)
	if err != nil {
		a.error(w, err)
		return
	}
	accounts := make([]investmentPhotoAccount, 0, len(candidates))
	for _, account := range candidates {
		accounts = append(accounts, investmentPhotoAccount{ID: account.ID, Name: account.Name, Currency: account.Currency})
	}
	writeJSON(w, http.StatusOK, struct {
		domain.InvestmentPhotoDraft
		Accounts []investmentPhotoAccount `json:"accounts"`
	}{draft, accounts})
}

func (a *API) saveInvestmentPhotoDraft(w http.ResponseWriter, r *http.Request) {
	owner, ok := a.receiptOwner(w, r)
	if !ok {
		return
	}
	var input domain.InvestmentPhotoFields
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if err := a.investments.ConfirmInvestmentPhoto(ctx, r.PathValue("id"), owner, input); err != nil {
		a.error(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) deleteInvestmentPhotoDraft(w http.ResponseWriter, r *http.Request) {
	owner, ok := a.receiptOwner(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	if err := a.investments.DeleteInvestmentPhoto(ctx, r.PathValue("id"), owner); err != nil {
		a.error(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
