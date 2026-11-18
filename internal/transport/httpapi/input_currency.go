package httpapi

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type InputCurrencyResponse struct {
	Currency  string `json:"currency"`
	AccountID *int64 `json:"account_id"`
	Pending   bool   `json:"pending"`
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
		setting, err := a.service.InputCurrency(r.Context(), id)
		if err != nil {
			a.error(w, err)
			return
		}
		writeJSON(w, http.StatusOK, InputCurrencyResponse{Currency: setting.Code, AccountID: setting.AccountID, Pending: setting.Pending})
		return
	}
	var input struct {
		Currency  *string `json:"currency"`
		AccountID *int64  `json:"account_id"`
	}
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	if input.AccountID != nil {
		if input.Currency != nil {
			account, err := a.service.Account(r.Context(), id, input.AccountID)
			if err != nil {
				a.error(w, err)
				return
			}
			cur := strings.ToUpper(strings.TrimSpace(*input.Currency))
			accCur := strings.ToUpper(strings.TrimSpace(account.Currency))
			match := cur == accCur || cur == "USD" && accCur == "USDT" || cur == "USDT" && accCur == "USD"
			if !match {
				a.error(w, fmt.Errorf("%w: валюта не совпадает со счётом", domain.ErrValidation))
				return
			}
		}
		if _, err := a.service.SetDefaultAccount(r.Context(), id, *input.AccountID); err != nil {
			a.error(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if input.Currency == nil {
		a.error(w, fmt.Errorf("%w: укажи валюту ввода или счёт по умолчанию", domain.ErrValidation))
		return
	}
	if _, err := a.service.SetInputCurrency(r.Context(), id, *input.Currency, false); err != nil {
		a.error(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
