package httpapi

import (
	"fmt"
	"net/http"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type InputCurrencyResponse struct {
	Currency string `json:"currency"`
}

func (a *API) inputCurrency(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		a.error(w, err)
		return
	}
	if self := a.scope(r); self != nil && *self != id {
		a.error(w, domain.ErrForbidden)
		return
	}
	if r.Method == http.MethodGet {
		code, err := a.service.InputCurrency(r.Context(), id)
		if err != nil {
			a.error(w, err)
			return
		}
		writeJSON(w, http.StatusOK, InputCurrencyResponse{Currency: code})
		return
	}
	var input struct {
		Currency *string `json:"currency"`
	}
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	if input.Currency == nil {
		a.error(w, fmt.Errorf("%w: укажи валюту ввода", domain.ErrValidation))
		return
	}
	if err := a.service.SetInputCurrency(r.Context(), id, *input.Currency); err != nil {
		a.error(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
